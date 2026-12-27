package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/nas"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

type downloadTask struct {
	ID     string
	URLs   []byte
	Action nas.DownloadAction
}

func (s *server) prepareDownload(ctx context.Context, v nas.DownloadInput) (jobs.Task, string, error) {
	bad := func(e error) (jobs.Task, string, error) { return jobs.Task{}, "", e }
	if !v.Valid() {
		return bad(os.ErrInvalid)
	}
	if _, _, err := s.lookup(ctx, v.Destination.Site); err != nil {
		return bad(err)
	}
	if v.Policy == "" {
		v.Policy = "delete_never"
	}
	d := nas.Record{Service: v.Service, Site: v.Site, Policy: v.Policy, Directory: v.Destination.Path, Count: len(v.URLs)}
	var owners map[string]string
	if v.Site != "" {
		var err error
		owners, err = s.owners(ctx, []string{v.Site})
		if err != nil {
			return bad(err)
		}
		d.Owner = owners[v.Site]
	} else {
		device, svc, err := s.service(ctx, v.Service)
		if err != nil {
			return bad(err)
		}
		if v.Engine == "qbittorrent" && svc.Kind != "qbittorrent" || v.Engine == "openlist_aria2" && svc.Kind != "openlist" {
			return bad(os.ErrInvalid)
		}
		a, err := s.work.nas.Use(svc)
		if err != nil {
			return bad(err)
		}
		d.Owner = a.Owner
		d.Device = device.ID
		if svc.Kind == "qbittorrent" {
			d.Directory, err = device.Destination(v.Destination)
			if err != nil {
				return bad(err)
			}
		}
	}
	id := events.ID()
	urls, err := json.Marshal(v.URLs)
	if err != nil {
		return bad(err)
	}
	defer clear(urls)
	enc, err := s.work.downloadVault.Seal("download:"+id, urls)
	if err != nil {
		return bad(err)
	}
	t, state, err := jobs.Create("download.add", v.Site, downloadTask{ID: id, URLs: enc}, owners)
	if err != nil {
		return bad(err)
	}
	d.Public = nas.Download{ID: id, Rev: "1", Job: t.Job.ID, Engine: v.Engine, State: "queued", Destination: v.Destination, Progress: jobs.Progress{Done: "0", Unit: "bytes"}}
	t.CommitWith(save("downloads", id, d))
	return t, state, nil
}
func (s *server) downloadSession(ctx context.Context, d nas.Record) (*nas.Session, error) {
	if d.Site != "" {
		site, a, err := s.lookup(ctx, d.Site)
		if err != nil {
			return nil, err
		}
		if site.Base+"\x00"+site.Account != d.Owner {
			return nil, os.ErrPermission
		}
		if a == nil {
			return nil, jobs.Offline
		}
		return &nas.Session{Kind: "openlist", OpenList: a.client}, nil
	}
	device, svc, err := s.service(ctx, d.Service)
	if err != nil {
		return nil, err
	}
	a, err := s.work.nas.Use(svc)
	if err != nil {
		return nil, err
	}
	if device.ID != d.Device || a.Owner != d.Owner {
		return nil, os.ErrPermission
	}
	return a, nil
}
func (s *server) saveDownload(ctx context.Context, d *nas.Record, request string) error {
	d.Public.Rev = photos.Next(d.Public.Rev)
	if err := s.Store.Batch(ctx, save("downloads", d.Public.ID, *d)); err != nil {
		return err
	}
	_ = s.Bus.Publish("download.changed", request, d.Public)
	return nil
}
func (s *server) runDownload(ctx context.Context, env transfer.Env, t jobs.Task) error {
	s.work.reconcile.Lock()
	defer s.work.reconcile.Unlock()
	var v downloadTask
	if json.Unmarshal(t.Input, &v) != nil {
		return os.ErrInvalid
	}
	var d nas.Record
	if err := s.Store.Load(ctx, "downloads", v.ID, &d); err != nil {
		return err
	}
	a, err := s.downloadSession(ctx, d)
	if err != nil {
		return err
	}
	if d.Site != "" {
		a.OpenList = env.Clients[d.Site]
	}
	if t.Job.Kind == "download.add" {
		if d.Public.State != "queued" || d.Public.Job != t.Job.ID {
			return jobs.Conflict
		}
		cleartext, e := s.work.downloadVault.Open("download:"+v.ID, v.URLs)
		if e != nil {
			return e
		}
		defer clear(cleartext)
		var urls []string
		if json.Unmarshal(cleartext, &urls) != nil {
			return os.ErrInvalid
		}
		err = d.Submit(ctx, a, urls)
	} else {
		if d.Public.Rev != v.Action.Rev {
			return store.ErrRevision
		}
		if e := d.Reconcile(ctx, a); e != nil {
			return e
		}
		err = d.Control(ctx, a, v.Action)
		if err != nil {
			d.Public.State = "unknown"
		}
	}
	// Persist even if the caller timed out after upstream accepted the write.
	if e := s.saveDownload(context.Background(), &d, t.Job.ID); e != nil {
		return e
	}
	return err
}
func (s *server) downloads(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	if r.Method == "POST" {
		var in nas.DownloadInput
		var action nas.DownloadAction
		var target any = &in
		if len(p) > 1 {
			target = &action
		}
		raw, ok := decodeBody(w, r, target)
		if !ok {
			return
		}
		j, err := s.work.engine.Apply(key, raw, func() (jobs.Task, string, error) {
			if len(p) == 1 {
				return s.prepareDownload(ctx, in)
			}
			var d nas.Record
			if err := s.Store.Load(ctx, "downloads", p[1], &d); err != nil {
				return jobs.Task{}, "", err
			}
			if !action.Valid(d.Public.Engine) {
				return jobs.Task{}, "", os.ErrInvalid
			}
			if d.Public.Rev != action.Rev {
				return jobs.Task{}, "", store.ErrRevision
			}
			if _, err := s.downloadSession(ctx, d); err != nil {
				return jobs.Task{}, "", err
			}
			if d.Public.State == "removed" || d.Public.State == "unknown" || len(d.IDs) == 0 {
				return jobs.Task{}, "", jobs.Conflict
			}
			var owners map[string]string
			if d.Site != "" {
				owners = map[string]string{d.Site: d.Owner}
			}
			return jobs.Create("download.action", d.Site, downloadTask{ID: d.Public.ID, Action: action}, owners)
		})
		if err != nil {
			workError(w, err)
			return
		}
		w.send(202, "data", j)
		return
	}
	q := r.URL.Query()
	if len(p) == 1 && !queryOK(q, "limit, cursor, serviceId, siteId, state") || len(p) > 1 && len(q) > 0 {
		w.fail(400, "invalid_request")
		return
	}
	s.work.reconcile.Lock()
	defer s.work.reconcile.Unlock()
	var list []nas.Record
	if len(p) == 2 {
		var d nas.Record
		if err := s.Store.Load(ctx, "downloads", p[1], &d); err != nil {
			workError(w, err)
			return
		}
		list = []nas.Record{d}
	} else {
		var err error
		list, err = store.All[nas.Record](ctx, s.Store, "downloads")
		if err != nil {
			workError(w, err)
			return
		}
	}
	out := []nas.Download{}
	budget, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for _, d := range list {
		if q.Has("serviceId") && q.Get("serviceId") != d.Service || q.Has("siteId") && q.Get("siteId") != d.Site {
			continue
		}
		a, err := s.downloadSession(ctx, d)
		if err != nil {
			if len(p) == 2 {
				workError(w, err)
				return
			}
			continue
		}
		before := d.Public
		switch d.Public.State {
		case "queued":
			if t, e := s.work.engine.Get(d.Public.Job); e == nil && t.Job.State == "failed" {
				d.Public.State = "unknown"
			}
		case "removed":
		default:
			if budget.Err() == nil {
				_ = d.Reconcile(budget, a)
			}
		}
		if !reflect.DeepEqual(before, d.Public) {
			if err = s.saveDownload(ctx, &d, w.id); err != nil {
				workError(w, err)
				return
			}
		}
		if len(p) == 2 {
			w.send(200, "data", d.Public)
			return
		}
		if !q.Has("state") || q.Get("state") == d.Public.State {
			out = append(out, d.Public)
		}
	}
	if len(p) == 2 {
		workError(w, sql.ErrNoRows)
		return
	}
	pageOf(w, r, out)
}
