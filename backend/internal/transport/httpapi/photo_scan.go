package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

type libraryScan struct {
	Mode    string `json:"mode"`
	Refresh bool   `json:"refreshMetadata"`
}

func (s *server) executePhotos(ctx context.Context, env transfer.Env, t jobs.Task, report jobs.Report) error {
	var in struct {
		Library, Rev string
		Payload      json.RawMessage
	}
	if err := json.Unmarshal(t.Input, &in); err != nil {
		return err
	}
	l, err := s.library(ctx, in.Library)
	if err != nil {
		return err
	}
	if l.Root.Site != t.Job.Site || l.Rev != in.Rev {
		return jobs.Conflict
	}
	if t.Job.Kind == "photos.metadata" {
		var req metadataRequest
		if err = json.Unmarshal(in.Payload, &req); err != nil {
			return err
		}
		return s.updatePhotos(ctx, env, l, req, t.Job.ID, report)
	}
	var scan libraryScan
	if err = json.Unmarshal(in.Payload, &scan); err != nil {
		return err
	}
	site := l.Root.Site
	c := env.Clients[site]
	var items []photos.Source
	err = s.walkLibrary(ctx, env, l, t.Job.ID, report, func(f store.File) {
		if f.Kind == "photo" || f.Kind == "video" {
			items = append(items, photos.Source{File: f})
		}
	})
	if err != nil {
		return err
	}
	// Metadata reads occur outside SQLite transactions. Reuse only the same
	// content revision. Any upstream error leaves the last album view intact.
	pending := []store.Change{}
	for i := range items {
		a := &items[i]
		f := a.File
		k := f.ID + ":" + f.Rev
		e := s.Store.Load(ctx, "probe", k, &a.Metadata)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e != nil || scan.Refresh || scan.Mode == "full" {
			m, e := photos.Read(ctx, c, f)
			if e != nil {
				return e
			}
			mergeProbe(&m, a.Metadata)
			a.Metadata = m
			pending = append(pending, store.Change{Bucket: "probe", ID: k, Value: m})
			if len(pending) == 64 {
				if e = s.Store.Batch(ctx, pending...); e != nil {
					return e
				}
				pending = nil
			}
		}
		if err = report("metadata", int64(i+1), int64(len(items)), "items", nil); err != nil {
			return err
		}
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	current, err := s.library(ctx, l.ID)
	if err != nil {
		return err
	}
	if current.Rev != l.Rev {
		return jobs.Conflict
	}
	existing, err := store.All[photos.Asset](ctx, s.Store, assets(l))
	if err != nil {
		return err
	}
	old := make(map[string]photos.Asset, len(existing))
	for _, a := range existing {
		old[a.ID] = a
	}
	out := photos.Pair(l.ID, items, old)
	for _, a := range out {
		delete(old, a.ID)
		pending = append(pending, store.Change{Bucket: assets(l), ID: a.ID, Value: a})
	}
	for id := range old {
		pending = append(pending, store.Change{Bucket: assets(l), ID: id})
	}
	now := time.Now().UTC()
	l.Last = &now
	l.Count = strconv.Itoa(len(out))
	l.Rev = photos.Next(l.Rev)
	pending = append(pending, store.Change{Bucket: libBucket(site), ID: l.ID, Value: l})
	if err = s.Store.Batch(ctx, pending...); err != nil {
		return err
	}
	s.libraryChanged(t.Job.ID, l, "upsert")
	s.photosChanged(t.Job.ID, l)
	return nil
}
func (s *server) updatePhotos(ctx context.Context, env transfer.Env, l photos.Library, req metadataRequest, job string, report jobs.Report) error {
	ids := req.ids()
	if len(ids) == 0 {
		return os.ErrInvalid
	}
	fresh := map[string]media.Metadata{}
	var changes []store.Change
	if req.Mode == "exif" {
		for i, id := range ids {
			var a photos.Asset
			if err := s.Store.Load(ctx, assets(l), id, &a); err != nil {
				return err
			}
			f, err := s.Store.File(ctx, a.File)
			if err != nil {
				return err
			}
			if f.Site != l.Root.Site {
				return os.ErrPermission
			}
			m, err := photos.Read(ctx, env.Clients[f.Site], f)
			if err != nil {
				return err
			}
			var prev media.Metadata
			k := f.ID + ":" + f.Rev
			if e := s.Store.Load(ctx, "probe", k, &prev); e == nil {
				mergeProbe(&m, prev)
			}
			fresh[id] = m
			changes = append(changes, store.Change{Bucket: "probe", ID: k, Value: m})
			if err = report("metadata", int64(i+1), int64(len(ids)), "items", nil); err != nil {
				return err
			}
		}
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	current, err := s.library(ctx, l.ID)
	if err != nil {
		return err
	}
	if current.Rev != l.Rev {
		return jobs.Conflict
	}
	for _, id := range ids {
		var a photos.Asset
		if err = s.Store.Load(ctx, assets(l), id, &a); err != nil {
			return err
		}
		if req.Mode == "tags" {
			a.Tags = req.Entries[id]
		} else {
			m := fresh[id]
			a.Exif = &m.Exif
			if m.Width > 0 {
				a.Width, a.Height = m.Width, m.Height
			}
			if m.Duration > 0 {
				a.Duration = m.Duration
			}
			if v, e := time.Parse(time.RFC3339Nano, m.Taken); e == nil && !a.Corrected {
				a.Taken = v
			}
		}
		a.Rev = photos.Next(a.Rev)
		changes = append(changes, store.Change{Bucket: assets(l), ID: a.ID, Value: a})
	}
	if err = s.Store.Batch(ctx, changes...); err != nil {
		return err
	}
	s.photosChanged(job, l)
	return nil
}

func mergeProbe(m *media.Metadata, prev media.Metadata) {
	if prev.Tracks != nil {
		m.Tracks = prev.Tracks
	}
	if m.Width == 0 {
		m.Width, m.Height = prev.Width, prev.Height
	}
	if m.Duration == 0 {
		m.Duration = prev.Duration
	}
	if m.Identifier == "" {
		m.Identifier = prev.Identifier
	}
	if m.Taken == "" {
		m.Taken = prev.Taken
	}
}

func (s *server) walkLibrary(ctx context.Context, env transfer.Env, l photos.Library, id string, report jobs.Report, visit func(store.File)) error {
	site := l.Root.Site
	c := env.Clients[site]
	dirs := []string{l.Root.Path}
	seen := map[string]bool{l.Root.Path: true}

	for i := 0; i < len(dirs); i++ {
		if len(dirs) > 100000 {
			return os.ErrInvalid
		}
		dir := dirs[i]
		if err := s.refresh(ctx, c, site, dir, id); err != nil {
			if errors.Is(err, store.ErrRevision) {
				// Another center may have refreshed the same directory concurrently.
				err = s.refresh(ctx, c, site, dir, id)
			}
			if err != nil {
				_ = report("enumerate", int64(i), int64(len(dirs)), "items", &jobs.Result{ID: id, Label: dir, Outcome: "failed"})
				return err
			}
		}
		files, err := s.members(ctx, site, dir)
		if err != nil {
			return err
		}
		for _, f := range files {
			if l.Skip(f) {
				continue
			}
			if f.Kind == "folder" && l.Recursive {
				if seen[f.Path] {
					continue
				}
				seen[f.Path] = true
				dirs = append(dirs, f.Path)
			}
			visit(f)
		}
		if err = report("enumerate", int64(i+1), int64(len(dirs)), "items", nil); err != nil {
			return err
		}
	}
	return nil
}
