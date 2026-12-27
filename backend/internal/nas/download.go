package nas

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

type DownloadInput struct {
	Engine      string        `json:"engine"`
	Service     string        `json:"serviceId"`
	Site        string        `json:"siteId"`
	URLs        []string      `json:"urls"`
	Destination transfer.Path `json:"destination"`
	Policy      string        `json:"deletePolicy"`
}

func (v DownloadInput) Valid() bool {
	if (v.Service == "") == (v.Site == "") || !transfer.ValidPath(v.Destination) || v.Site != "" && v.Destination.Site != v.Site || len(v.URLs) < 1 || len(v.URLs) > 64 {
		return false
	}
	switch v.Engine {
	case "qbittorrent":
		if v.Site != "" || v.Policy != "" {
			return false
		}
	case "openlist_aria2":
		if !slices.Contains([]string{"", "delete_never", "delete_on_upload_succeed", "delete_on_upload_failed", "delete_always"}, v.Policy) {
			return false
		}
	default:
		return false
	}
	for _, raw := range v.URLs {
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || strings.ContainsAny(raw, " \r\n\t\x00") || len(raw) > 8192 {
			return false
		}
		if u.Scheme == "magnet" && u.Query().Get("xt") != "" {
			continue
		}
		if u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" {
			return false
		}
	}
	return true
}

type Download struct {
	ID          string        `json:"id"`
	Rev         string        `json:"rev"`
	Job         string        `json:"jobId"`
	Remote      *string       `json:"remoteId"`
	Engine      string        `json:"engine"`
	State       string        `json:"state"`
	Progress    jobs.Progress `json:"progress"`
	Destination transfer.Path `json:"destination"`
}
type Record struct {
	Public                                          Download
	Service, Site, Owner, Device, Directory, Policy string
	IDs                                             []string
	Count                                           int
}
type DownloadAction struct {
	Rev     string `json:"rev"`
	Action  string `json:"action"`
	Delete  bool   `json:"deleteData"`
	Confirm bool   `json:"confirmPermanent"`
}

func (v DownloadAction) Valid(engine string) bool {
	if v.Rev == "" || v.Delete && (!v.Confirm || v.Action != "remove") {
		return false
	}
	if engine == "openlist_aria2" {
		return v.Action == "remove" && !v.Delete
	}
	return slices.Contains([]string{"pause", "resume", "remove", "recheck"}, v.Action)
}
func (d *Record) Submit(ctx context.Context, a *Session, urls []string) error {
	d.Public.State = "unknown"
	if d.Public.Engine == "openlist_aria2" {
		tasks, err := a.OpenList.AddOffline(ctx, urls, d.Directory, d.Policy)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if !identifier.MatchString(t.ID) {
				return openlist.ErrUpstream
			}
			d.IDs = append(d.IDs, t.ID)
		}
		d.bind()
		if len(d.IDs) != d.Count {
			return openlist.ErrUpstream
		}
	} else {
		b, _, err := a.request(ctx, "/api/v2/torrents/add", url.Values{"urls": {strings.Join(urls, "\n")}, "savepath": {d.Directory}, "tags": {"drive-" + d.Public.ID}})
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(b)) != "Ok." {
			return openlist.ErrUpstream
		}
	}
	d.Public.State = "submitted"
	return nil
}
func (d *Record) bind() {
	slices.Sort(d.IDs)
	if len(d.IDs) > 0 {
		id := d.IDs[0]
		d.Public.Remote = &id
	}
}

type part struct {
	state       string
	done, total int64
}

func (d *Record) parts(ctx context.Context, a *Session) ([]part, error) {
	out := []part{}
	if d.Public.Engine == "openlist_aria2" {
		// OpenList v4 uses tache v0.2.2 numeric task states.
		states := []string{"queued", "running", "succeeded", "cancelling", "cancelled", "retrying", "failing", "failed"}
		for _, id := range d.IDs {
			t, err := a.OpenList.Offline(ctx, id)
			if err != nil {
				return nil, err
			}
			if t.State < 0 || t.State >= len(states) {
				return nil, openlist.ErrUpstream
			}
			out = append(out, part{states[t.State], int64(float64(t.Total) * min(max(t.Progress, 0), 100) / 100), t.Total})
		}
		return out, nil
	}
	filter := "tag=" + url.QueryEscape("drive-"+d.Public.ID)
	if len(d.IDs) > 0 {
		filter = "hashes=" + url.QueryEscape(strings.Join(d.IDs, "|"))
	}
	data, _, err := a.request(ctx, "/api/v2/torrents/info?"+filter, nil)
	if err != nil {
		return nil, err
	}
	var torrents []struct {
		Hash, State, Tags string
		Size, Completed   int64
	}
	if json.Unmarshal(data, &torrents) != nil {
		return nil, openlist.ErrUpstream
	}
	ids := []string{}
	for _, t := range torrents {
		if !identifier.MatchString(t.Hash) || strings.EqualFold(t.Hash, "all") || slices.Contains(ids, t.Hash) {
			return nil, openlist.ErrUpstream
		}
		if len(d.IDs) > 0 && !slices.Contains(d.IDs, t.Hash) {
			return nil, openlist.ErrUpstream
		}
		tagged := false
		for tag := range strings.SplitSeq(t.Tags, ",") {
			if strings.TrimSpace(tag) == "drive-"+d.Public.ID {
				tagged = true
			}
		}
		if !tagged {
			return nil, openlist.ErrUpstream
		}
		ids = append(ids, t.Hash)
		state := "running"
		switch {
		case t.State == "error" || t.State == "missingFiles":
			state = "failed"
		case strings.HasPrefix(t.State, "paused") || strings.HasPrefix(t.State, "stopped"):
			state = "paused"
		case strings.HasPrefix(t.State, "checking"):
			state = "checking"
		case t.Completed >= t.Size && t.Size > 0:
			state = "succeeded"
		case t.State == "unknown" || t.State == "":
			state = "unknown"
		}
		out = append(out, part{state, t.Completed, t.Size})
	}
	if len(ids) == d.Count && len(d.IDs) == 0 {
		d.IDs = ids
		d.bind()
	}
	return out, nil
}

// A remote disappearance, partial batch or stale tag is never completion.
func (d *Record) Reconcile(ctx context.Context, a *Session) error {
	parts, err := d.parts(ctx, a)
	if err != nil || len(parts) != d.Count || len(parts) == 0 {
		d.Public.State = "unknown"
		return err
	}
	state := parts[0].state
	var done, total int64
	for _, p := range parts {
		if p.done < 0 || p.total < 0 || p.done > 1<<62-done || p.total > 1<<62-total {
			d.Public.State = "unknown"
			return openlist.ErrUpstream
		}
		done += p.done
		total += p.total
		if p.state == "failed" || state == "failed" {
			state = "failed"
		} else if p.state == "unknown" || state == "unknown" {
			state = "unknown"
		} else if p.state != state {
			state = "running"
		}
	}
	d.Public.State = state
	d.Public.Progress = jobs.Progress{Done: strconv.FormatInt(done, 10), Unit: "bytes"}
	if total > 0 {
		n := strconv.FormatInt(total, 10)
		d.Public.Progress.Total = &n
	}
	return nil
}
func (d *Record) Control(ctx context.Context, a *Session, v DownloadAction) error {
	if !v.Valid(d.Public.Engine) || len(d.IDs) == 0 || len(d.IDs) != d.Count || d.Public.State == "removed" || d.Public.State == "unknown" {
		return os.ErrInvalid
	}
	if d.Public.Engine == "openlist_aria2" {
		for _, id := range d.IDs {
			if err := a.OpenList.RemoveOffline(ctx, id); err != nil {
				return err
			}
		}
	} else {
		method := map[string]string{"pause": "stop", "resume": "start", "remove": "delete", "recheck": "recheck"}[v.Action]
		f := url.Values{"hashes": {strings.Join(d.IDs, "|")}}
		if v.Action == "remove" {
			f.Set("deleteFiles", strconv.FormatBool(v.Delete))
		}
		_, _, err := a.request(ctx, "/api/v2/torrents/"+method, f)
		if err == openlist.ErrNotFound && (v.Action == "pause" || v.Action == "resume") {
			_, _, err = a.request(ctx, "/api/v2/torrents/"+v.Action, f)
		}
		if err != nil {
			return err
		}
	}
	d.Public.State = "submitted"
	if v.Action == "remove" {
		d.Public.State = "removed"
	}
	return nil
}
