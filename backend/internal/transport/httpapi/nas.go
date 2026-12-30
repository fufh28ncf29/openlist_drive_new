package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/nas"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

func nasMethods(p []string) string {
	for _, s := range p {
		if s == "" {
			return ""
		}
	}
	switch strings.Join(p, "/") {
	case "nas/devices", "downloads":
		return "GET, POST"
	case "nas/quickconnect/resolve":
		return "POST"
	case "cache", "diagnostics/logs", "diagnostics/audit":
		return "GET"
	case "cache/clear", "diagnostics/export":
		return "POST"
	}
	if p[0] == "downloads" {
		if len(p) == 2 {
			return "GET"
		}
		if len(p) == 3 && p[2] == "actions" {
			return "POST"
		}
	}
	if p[0] != "nas" || len(p) < 3 {
		return ""
	}
	if p[1] == "devices" && len(p) == 3 {
		return "GET, PUT, DELETE"
	}
	if p[1] == "services" {
		if len(p) == 4 {
			switch p[3] {
			case "login", "logout", "probe":
				return "POST"
			case "containers", "storage", "peers", "images", "networks", "projects", "files":
				return "GET"
			}
		}
		if len(p) == 5 {
			if p[3] == "containers" && p[4] == "logs" {
				return "GET"
			}
			if p[3] == "photos" && allowed("capabilities, items, albums, people, places, themes, thumbnail", p[4]) {
				return "GET"
			}
		}
		if len(p) == 6 && p[3] == "containers" && p[5] == "actions" {
			return "POST"
		}
	}
	return ""
}
func (s *server) service(ctx context.Context, id string) (nas.Device, nas.Service, error) {
	list, err := store.All[nas.Device](ctx, s.Store, "devices")
	if err == nil {
		for _, d := range list {
			for _, v := range d.Services {
				if v.ID == id {
					return d, v, nil
				}
			}
		}
		err = sql.ErrNoRows
	}
	return nas.Device{}, nas.Service{}, err
}
func (s *server) routes(ctx context.Context, d *nas.Device) {
	d.Routes = []nas.Route{}
	for _, v := range d.Services {
		r := s.work.nas.Route(v)
		if saved, user := s.savedNasInfo(ctx, v); saved {
			r.HasSavedCreds = true
			if r.Username == "" {
				r.Username = user
			}
		}
		d.Routes = append(d.Routes, r)
	}
}
func (s *server) useNas(ctx context.Context, svc nas.Service) (*nas.Session, error) {
	if a, err := s.work.nas.Use(svc); err == nil {
		return a, nil
	}
	if s.tryRestoreNasService(ctx, svc) {
		return s.work.nas.Use(svc)
	}
	return nil, openlist.ErrAuth
}
func (s *server) devices(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	list, err := store.All[nas.Device](ctx, s.Store, "devices")
	if err != nil {
		workError(w, err)
		return
	}
	var d nas.Device
	for i := range list {
		s.routes(ctx, &list[i])
		if len(p) == 3 && p[2] == list[i].ID {
			d = list[i]
		}
	}
	if len(p) == 3 && d.ID == "" {
		workError(w, sql.ErrNoRows)
		return
	}
	if r.Method == "GET" {
		if len(p) == 2 {
			w.send(200, "data", list)
		} else {
			w.send(200, "data", d)
		}
		return
	}
	if r.Method != "POST" && !precondition(w, r, d.Rev) {
		return
	}
	op := "upsert"
	old := d.Services
	var raw []byte
	if r.Method == "DELETE" {
		op = "delete"
		if r.ContentLength != 0 {
			workError(w, os.ErrInvalid)
			return
		}
	} else {
		var in nas.Input
		var ok bool
		raw, ok = decodeBody(w, r, &in)
		if !ok {
			return
		}
		if r.Method != "POST" && !in.Valid(list, d.ID) {
			workError(w, os.ErrInvalid)
			return
		}
		for _, m := range in.Mappings {
			if _, _, err = s.lookup(ctx, m.Remote.Site); err != nil {
				workError(w, err)
				return
			}
		}
		d.Input = in
	}
	d.Rev = photos.Next(d.Rev)
	d.Routes = []nas.Route{}
	for _, v := range d.Services {
		d.Routes = append(d.Routes, nas.Route{Service: v.ID})
	}
	if r.Method == "POST" {
		d.ID = events.ID()
		if !s.memoMutation(w, r, key, raw, func() (any, []store.Change, error) {
			if !d.Input.Valid(list, d.ID) {
				return nil, nil, os.ErrInvalid
			}
			return d, []store.Change{save("devices", d.ID, d), audit(w.id, "device.create", "ok")}, nil
		}, 201) {
			return
		}
	} else {
		var value any = d
		var reply any = d
		changes := []store.Change{save("devices", d.ID, nil), audit(w.id, "device."+op, "ok")}
		if op == "delete" {
			value = nil
			reply = map[string]bool{"ok": true}
			for _, v := range old {
				changes = append(changes, s.deleteNasCreds(v.ID))
			}
		} else {
			kept := map[string]string{}
			for _, v := range d.Services {
				kept[v.ID] = nas.ServiceFingerprint(v)
			}
			for _, v := range old {
				if kept[v.ID] != nas.ServiceFingerprint(v) {
					changes = append(changes, s.deleteNasCreds(v.ID))
				}
			}
		}
		changes[0] = save("devices", d.ID, value)
		if err = s.Store.Batch(ctx, changes...); err != nil {
			workError(w, err)
			return
		}
		for _, v := range old {
			s.work.nas.Forget(v.ID)
		}
		if op != "delete" {
			s.routes(ctx, &d)
			reply = d
		}
		w.send(200, "data", reply)
	}
	s.publishChange("nas.device.changed", w.id, "", d.ID, d.Rev, op)
}

type containerTask struct {
	Service, Device, Owner, ID string
	Action                     nas.ContainerAction
}

func (s *server) runContainer(ctx context.Context, t jobs.Task) error {
	var v containerTask
	if json.Unmarshal(t.Input, &v) != nil {
		return os.ErrInvalid
	}
	d, svc, err := s.service(ctx, v.Service)
	if err != nil {
		return err
	}
	a, err := s.useNas(ctx, svc)
	if err != nil {
		return err
	}
	if d.ID != v.Device || a.Owner != v.Owner {
		return os.ErrPermission
	}
	if err = a.Act(ctx, v.ID, v.Action); err == nil {
		s.publishChange("nas.device.changed", t.Job.ID, "", d.ID, d.Rev, "upsert")
	}
	return err
}

type nasLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	OTP      string `json:"otp"`
	Token    string `json:"token"`
	Remember bool   `json:"remember"`
}

func (s *server) nasRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	if r.Method != "GET" && r.URL.RawQuery != "" {
		w.fail(400, "invalid_request")
		return
	}
	switch p[0] {
	case "downloads":
		s.downloads(w, r, p, key)
		return
	case "cache", "diagnostics":
		s.diagnostics(w, r, p, key)
		return
	}
	allowedQ := ""
	if len(p) == 4 {
		switch p[3] {
		case "containers", "peers", "images", "networks", "projects":
			allowedQ = "limit, cursor"
		case "files":
			allowedQ = "path, offset, limit"
		}
	} else if len(p) == 5 {
		switch {
		case p[3] == "containers" && p[4] == "logs":
			allowedQ = "name, limit"
		case p[3] == "photos" && p[4] == "items":
			allowedQ = "space, albumId, personId, placeId, themeId, folderId, q, offset, limit"
		case p[3] == "photos" && p[4] == "albums":
			allowedQ = "offset, limit"
		case p[3] == "photos" && allowed("people, places, themes", p[4]):
			allowedQ = "space"
		case p[3] == "photos" && p[4] == "thumbnail":
			allowedQ = "space, unitId, cacheKey, size"
		}
	}
	if !queryOK(r.URL.Query(), allowedQ) {
		w.fail(400, "invalid_request")
		return
	}
	if p[1] == "quickconnect" && len(p) == 3 && p[2] == "resolve" {
		var in struct {
			ID         string `json:"quickConnectId"`
			AllowRelay bool   `json:"allowRelay"`
		}
		if _, ok := decodeBody(w, r, &in); !ok {
			return
		}
		if !nas.IsQuickConnectID(in.ID) {
			w.fail(422, "validation_failed")
			return
		}
		res, err := nas.NewQuickConnectResolver().Resolve(ctx, in.ID, in.AllowRelay)
		if err != nil {
			workError(w, err)
			return
		}
		w.send(200, "data", res)
		return
	}
	if r.Method != "GET" {
		s.work.nasMu.Lock()
		defer s.work.nasMu.Unlock()
	}
	if p[1] == "devices" {
		s.devices(w, r, p, key)
		return
	}
	d, svc, err := s.service(ctx, p[2])
	if err != nil {
		workError(w, err)
		return
	}
	m := &s.work.nas
	if r.Method == "POST" && len(p) == 4 {
		raw, ok := read(w, r)
		if !ok {
			return
		}
		var req nasLoginRequest
		if p[3] == "login" {
			if wire.Object(raw, &req) != nil {
				workError(w, os.ErrInvalid)
				return
			}
		} else if len(raw) > 0 && wire.Object(raw, &struct{}{}) != nil {
			workError(w, os.ErrInvalid)
			return
		}
		login := openlist.Login{
			Username: req.Username,
			Password: req.Password,
			OTP:      req.OTP,
			Token:    req.Token,
		}
		// Avoid storing a password-verification oracle in SQLite.
		if p[3] == "login" {
			mac := hmac.New(sha256.New, []byte(s.Token))
			mac.Write(raw)
			clear(raw)
			raw = mac.Sum(nil)
		}
		// Session receipts are valid only for this process and device revision.
		changed := s.memoLocked(w, r, key+"\x00"+s.Instance+d.ID+d.Rev, raw, func() (any, []store.Change, error) {
			var body any
			extra := []store.Change{}
			switch p[3] {
			case "probe":
				body = m.Probe(ctx, svc)
			case "login":
				var auth nas.Auth
				auth, err = m.Login(ctx, svc, login)
				body = auth
				if err == nil && auth.State == "authenticated" {
					if req.Remember {
						if ch, ok := s.sealNasCreds(svc, login); ok {
							extra = append(extra, ch)
						}
					} else {
						extra = append(extra, s.deleteNasCreds(svc.ID))
					}
				}
			case "logout":
				err = m.Logout(ctx, svc)
				body = map[string]bool{"ok": true}
				if err == nil {
					extra = append(extra, s.deleteNasCreds(svc.ID))
				}
			}
			if err != nil {
				_ = s.Store.Batch(ctx, audit(w.id, "nas."+p[3], "failed"))
				return nil, nil, err
			}
			extra = append(extra, audit(w.id, "nas."+p[3], "ok"))
			return body, extra, nil
		}, 200)
		if changed {
			route := m.Route(svc)
			if saved, user := s.savedNasInfo(ctx, svc); saved {
				route.HasSavedCreds = true
				if route.Username == "" {
					route.Username = user
				}
			}
			_ = s.Bus.Publish("nas.route.changed", w.id, route)
			s.work.engine.Wake()
		}
		return
	}
	a, err := s.useNas(ctx, svc)
	if err != nil {
		workError(w, err)
		return
	}
	if len(p) == 6 {
		var in nas.ContainerAction
		raw, ok := decodeBody(w, r, &in)
		if !ok {
			return
		}
		if svc.Kind != "dsm" || !in.Valid() {
			workError(w, os.ErrInvalid)
			return
		}
		j, err := s.work.engine.Apply(key, raw, func() (jobs.Task, string, error) {
			list, err := a.Containers(ctx)
			if err != nil {
				return jobs.Task{}, "", err
			}
			for _, c := range list {
				if c.ID == p[4] {
					if c.Rev != in.Rev {
						return jobs.Task{}, "", store.ErrRevision
					}
					return jobs.Create("nas.container", "", containerTask{svc.ID, d.ID, a.Owner, c.ID, in}, nil)
				}
			}
			return jobs.Task{}, "", sql.ErrNoRows
		})
		if err != nil {
			workError(w, err)
			return
		}
		w.send(202, "data", j)
		return
	}
	q := r.URL.Query()
	parseInt := func(name string, def int) int {
		if raw := q.Get(name); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil {
				return n
			}
		}
		return def
	}
	if len(p) == 5 {
		if svc.Kind != "dsm" {
			w.fail(422, "capability_unavailable")
			return
		}
		if p[3] == "containers" && p[4] == "logs" {
			v, e := a.ContainerLogs(ctx, q.Get("name"), parseInt("limit", 120))
			if e != nil {
				workError(w, e)
				return
			}
			w.send(200, "data", v)
			return
		}
		if p[3] == "photos" {
			switch p[4] {
			case "capabilities":
				v, e := a.PhotosCapabilities(ctx)
				if e != nil {
					workError(w, e)
					return
				}
				w.send(200, "data", v)
			case "items":
				v, e := a.PhotosItems(ctx, nas.PhotoQuery{
					Space:    q.Get("space"),
					Offset:   parseInt("offset", 0),
					Limit:    parseInt("limit", 100),
					AlbumID:  parseInt("albumId", 0),
					PersonID: parseInt("personId", 0),
					PlaceID:  parseInt("placeId", 0),
					ThemeID:  parseInt("themeId", 0),
					FolderID: parseInt("folderId", 0),
					Keyword:  q.Get("q"),
				})
				if e != nil {
					workError(w, e)
					return
				}
				w.send(200, "data", v)
			case "albums":
				v, e := a.PhotosAlbums(ctx, parseInt("offset", 0), parseInt("limit", 200))
				if e != nil {
					workError(w, e)
					return
				}
				w.send(200, "data", v)
			case "people":
				v, e := a.PhotosPeople(ctx, q.Get("space"))
				if e != nil {
					workError(w, e)
					return
				}
				w.send(200, "data", v)
			case "places":
				v, e := a.PhotosPlaces(ctx, q.Get("space"))
				if e != nil {
					workError(w, e)
					return
				}
				w.send(200, "data", v)
			case "themes":
				v, e := a.PhotosThemes(ctx, q.Get("space"))
				if e != nil {
					workError(w, e)
					return
				}
				w.send(200, "data", v)
			case "thumbnail":
				data, ct, e := a.PhotosThumbnail(ctx, q.Get("space"), parseInt("unitId", 0), q.Get("cacheKey"), q.Get("size"))
				if e != nil {
					workError(w, e)
					return
				}
				w.Header().Set("Content-Type", ct)
				w.WriteHeader(200)
				_, _ = w.Write(data)
			}
		}
		return
	}
	switch p[3] {
	case "storage":
		h, e := a.Storage(ctx)
		if e != nil {
			workError(w, e)
			return
		}
		w.send(200, "data", h)
	case "containers":
		v, e := a.Containers(ctx)
		if e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, v)
	case "images":
		v, e := a.DockerImages(ctx)
		if e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, v)
	case "networks":
		v, e := a.DockerNetworks(ctx)
		if e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, v)
	case "projects":
		v, e := a.DockerProjects(ctx)
		if e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, v)
	case "files":
		v, e := a.FileStationList(ctx, q.Get("path"), parseInt("offset", 0), parseInt("limit", 200))
		if e != nil {
			workError(w, e)
			return
		}
		w.send(200, "data", v)
	case "peers":
		v, e := a.Peers(ctx)
		if e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, v)
	}
}
