package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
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
			case "containers", "storage", "peers":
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
func (s *server) routes(d *nas.Device) {
	d.Routes = []nas.Route{}
	for _, v := range d.Services {
		d.Routes = append(d.Routes, s.work.nas.Route(v))
	}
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
		s.routes(&list[i])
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
		if op == "delete" {
			value = nil
			reply = map[string]bool{"ok": true}
		}
		if err = s.Store.Batch(ctx, save("devices", d.ID, value), audit(w.id, "device."+op, "ok")); err != nil {
			workError(w, err)
			return
		}
		for _, v := range old {
			s.work.nas.Forget(v.ID)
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
	a, err := s.work.nas.Use(svc)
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
	if len(p) == 4 && (p[3] == "containers" || p[3] == "peers") {
		allowedQ = "limit, cursor"
	}
	if !queryOK(r.URL.Query(), allowedQ) {
		w.fail(400, "invalid_request")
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
		var login openlist.Login
		if p[3] == "login" {
			if wire.Object(raw, &login) != nil {
				workError(w, os.ErrInvalid)
				return
			}
		} else if len(raw) > 0 && wire.Object(raw, &struct{}{}) != nil {
			workError(w, os.ErrInvalid)
			return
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
			switch p[3] {
			case "probe":
				body = m.Probe(ctx, svc)
			case "login":
				body, err = m.Login(ctx, svc, login)
			case "logout":
				err = m.Logout(ctx, svc)
				body = map[string]bool{"ok": true}
			}
			if err != nil {
				_ = s.Store.Batch(ctx, audit(w.id, "nas."+p[3], "failed"))
				return nil, nil, err
			}
			return body, []store.Change{audit(w.id, "nas."+p[3], "ok")}, nil
		}, 200)
		if changed {
			_ = s.Bus.Publish("nas.route.changed", w.id, m.Route(svc))
			s.work.engine.Wake()
		}
		return
	}
	a, err := m.Use(svc)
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
	case "peers":
		v, e := a.Peers(ctx)
		if e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, v)
	}
}
