package nas

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

var otpRequired = errors.New("otp required")
var unsupported = openlist.ErrNotFound

type dsmAPIError struct {
	Code int
}

func (e dsmAPIError) Error() string { return "dsm error " + strconv.Itoa(e.Code) }

func (a *Session) discoverCapabilities(ctx context.Context) {
	if a.Kind != "dsm" {
		return
	}
	b, _, err := a.request(ctx, "/webapi/query.cgi?api=SYNO.API.Info&version=1&method=query&query=all", nil)
	if err != nil {
		return
	}
	var resp struct {
		Success bool              `json:"success"`
		Data    map[string]dsmCap `json:"data"`
	}
	if json.Unmarshal(b, &resp) == nil && resp.Success && len(resp.Data) > 0 {
		a.caps = resp.Data
	}
}

func (a *Session) hasCap(api string) bool {
	if len(a.caps) == 0 {
		return true
	}
	_, ok := a.caps[api]
	return ok
}

func (a *Session) encodeParam(api, val string) string {
	if cap, ok := a.caps[api]; ok && strings.EqualFold(cap.RequestFormat, "JSON") {
		b, err := json.Marshal(val)
		if err == nil {
			return string(b)
		}
	}
	return val
}

func (a *Session) dsmCall(ctx context.Context, api, method string, version int, form url.Values, out any) error {
	if a.Kind != "dsm" {
		return os.ErrInvalid
	}
	if form == nil {
		form = url.Values{}
	}
	endpoint := "/webapi/entry.cgi"
	if cap, ok := a.caps[api]; ok {
		if cap.Path != "" {
			if strings.HasPrefix(cap.Path, "/") {
				endpoint = cap.Path
			} else {
				endpoint = "/webapi/" + cap.Path
			}
		}
		if cap.MinVersion > 0 && version < cap.MinVersion {
			version = cap.MinVersion
		}
		if cap.MaxVersion > 0 && version > cap.MaxVersion {
			version = cap.MaxVersion
		}
	}
	if version <= 0 {
		version = 1
	}
	form.Set("api", api)
	form.Set("method", method)
	form.Set("version", strconv.Itoa(version))
	if a.token != "" {
		form.Set("_sid", a.token)
	}
	b, _, err := a.request(ctx, endpoint, form)
	if err != nil {
		return err
	}
	var v struct {
		Success bool
		Error   struct{ Code int }
		Data    json.RawMessage
	}
	if json.Unmarshal(b, &v) != nil {
		return openlist.ErrUpstream
	}
	if !v.Success {
		switch v.Error.Code {
		case 403, 404, 406:
			if method == "login" {
				return otpRequired
			}
		case 102, 103, 104:
			return unsupported
		case 105, 106, 107, 119, 400, 401, 402:
			return openlist.ErrAuth
		}
		if v.Error.Code == 801 {
			return dsmAPIError{Code: 801}
		}
		return openlist.ErrUpstream
	}
	if out != nil {
		if len(v.Data) == 0 || string(v.Data) == "null" {
			return openlist.ErrUpstream
		}
		if json.Unmarshal(v.Data, out) != nil {
			return openlist.ErrUpstream
		}
	}
	return nil
}

func (a *Session) dsm(ctx context.Context, api, method string, form url.Values, out any) error {
	version := 1
	if api == "SYNO.API.Auth" {
		version = 6
	}
	return a.dsmCall(ctx, api, method, version, form, out)
}

type Health struct {
	Volumes []Volume `json:"volumes"`
	Disks   []Disk   `json:"disks"`
}
type Volume struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Total  string `json:"total"`
	Free   string `json:"free"`
	Status string `json:"status"`
}
type Disk struct {
	ID          string   `json:"id"`
	Model       string   `json:"model"`
	Status      string   `json:"status"`
	Temperature *float64 `json:"temperatureC,omitempty"`
}

func (a *Session) Storage(ctx context.Context) (Health, error) {
	var data struct {
		Volumes []struct {
			ID, Name, Status string
			Size             struct{ Total, Used, Free json.Number }
			Total, Free      json.Number
		}
		Disks []struct {
			ID, Model, Status string
			Temp              json.Number
			Temperature       json.Number
		}
	}
	h := Health{[]Volume{}, []Disk{}}
	if err := a.dsm(ctx, "SYNO.Storage.CGI.Storage", "load_info", nil, &data); err != nil {
		return h, err
	}
	if data.Volumes == nil && data.Disks == nil {
		return h, openlist.ErrUpstream
	}
	for _, v := range data.Volumes {
		total, free := v.Size.Total, v.Size.Free
		if total == "" {
			total = v.Total
		}
		if free == "" {
			free = v.Free
		}
		t, err := strconv.ParseUint(total.String(), 10, 64)
		if err != nil {
			return h, openlist.ErrUpstream
		}
		f, err := strconv.ParseUint(free.String(), 10, 64)
		if err != nil {
			used, e := strconv.ParseUint(v.Size.Used.String(), 10, 64)
			if e != nil || used > t {
				return h, openlist.ErrUpstream
			}
			f = t - used
		}
		if f > t {
			return h, openlist.ErrUpstream
		}
		if v.Name == "" {
			v.Name = v.ID
		}
		h.Volumes = append(h.Volumes, Volume{v.ID, v.Name, total.String(), strconv.FormatUint(f, 10), v.Status})
	}
	for _, d := range data.Disks {
		disk := Disk{ID: d.ID, Model: d.Model, Status: d.Status}
		if d.Temp == "" {
			d.Temp = d.Temperature
		}
		if n, err := d.Temp.Float64(); err == nil {
			disk.Temperature = &n
		}
		h.Disks = append(h.Disks, disk)
	}
	return h, nil
}

type Container struct {
	ID    string `json:"id"`
	Rev   string `json:"rev"`
	Name  string `json:"name"`
	Image string `json:"image"`
	State string `json:"state"`
}
type ContainerAction struct {
	Action  string `json:"action"`
	Rev     string `json:"rev"`
	Confirm bool   `json:"confirmImpact"`
}

func (v ContainerAction) Valid() bool {
	return v.Rev != "" && (v.Action == "start" || v.Confirm && (v.Action == "stop" || v.Action == "restart"))
}
func (a *Session) containers(ctx context.Context) ([]Container, string, error) {
	var data struct {
		Containers []struct {
			ID, Name, Image, State, Status string
			Running                        *bool
			Started                        string `json:"started_at"`
		}
	}
	api := "SYNO.Docker.Container"
	err := a.dsm(ctx, api, "list", nil, &data)
	if err == unsupported {
		api = "SYNO.ContainerManager.Container"
		err = a.dsm(ctx, api, "list", nil, &data)
	}
	if err != nil {
		return nil, "", err
	}
	if data.Containers == nil {
		return nil, "", openlist.ErrUpstream
	}
	out := []Container{}
	for _, v := range data.Containers {
		if v.ID == "" {
			v.ID = v.Name
		}
		if v.State == "" {
			v.State = v.Status
		}
		if v.Running != nil {
			v.State = "stopped"
			if *v.Running {
				v.State = "running"
			}
		}
		out = append(out, Container{v.ID, fingerprint([]string{v.ID, v.Name, v.State, v.Image, v.Started}), v.Name, v.Image, v.State})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, api, nil
}
func (a *Session) Containers(ctx context.Context) ([]Container, error) {
	c, _, err := a.containers(ctx)
	return c, err
}
func (a *Session) Act(ctx context.Context, id string, v ContainerAction) error {
	if !v.Valid() {
		return os.ErrInvalid
	}
	list, api, err := a.containers(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.ID == id {
			if v.Rev != c.Rev {
				return store.ErrRevision
			}
			return a.dsm(ctx, api, v.Action, url.Values{"name": {c.Name}}, nil)
		}
	}
	return openlist.ErrNotFound
}

type Node struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Online    bool       `json:"online"`
	Addresses []string   `json:"addresses"`
	Seen      *time.Time `json:"lastSeenAt,omitempty"`
}

func (a *Session) Peers(ctx context.Context) ([]Node, error) {
	if a.Kind != "tailscale" {
		return nil, os.ErrInvalid
	}
	data, _, err := a.request(ctx, "/localapi/v0/status", nil)
	if err != nil {
		return nil, err
	}
	var status struct {
		Self struct{ ID string }
		Peer map[string]struct {
			ID, HostName string
			Online       bool
			TailscaleIPs []string
			LastSeen     *time.Time
		}
	}
	if json.Unmarshal(data, &status) != nil || status.Self.ID == "" {
		return nil, openlist.ErrUpstream
	}
	if len(a.proof) > 5 && a.proof[:5] == "node:" && a.proof != "node:"+status.Self.ID {
		return nil, openlist.ErrAuth
	}
	out := []Node{}
	for _, p := range status.Peer {
		if p.LastSeen != nil && p.LastSeen.IsZero() {
			p.LastSeen = nil
		}
		out = append(out, Node{p.ID, p.HostName, p.Online, p.TailscaleIPs, p.LastSeen})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
