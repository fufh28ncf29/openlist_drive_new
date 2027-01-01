package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

func albumMethods(p []string) string {
	if len(p) == 1 {
		switch p[0] {
		case "libraries":
			return "GET, POST"
		case "photos":
			return "GET"
		}
	}
	if len(p) < 2 || p[1] == "" {
		return ""
	}
	if p[0] == "libraries" {
		if len(p) == 2 {
			return "PUT, DELETE"
		}
		if len(p) == 3 && p[2] == "scans" {
			return "POST"
		}
	}
	if p[0] == "photos" && len(p) == 2 {
		switch p[1] {
		case "timeline":
			return "GET"
		case "metadata":
			return "POST"
		}
		return "GET, PATCH"
	}
	return ""
}
func libBucket(site string) string     { return "data:" + site + ":libraries" }
func assets(lib photos.Library) string { return "data:" + lib.Root.Site + ":photos:" + lib.ID }
func (s *server) library(ctx context.Context, id string) (photos.Library, error) {
	var l photos.Library
	site, _, ok := strings.Cut(id, "~")
	if !ok || site == "" {
		return l, sql.ErrNoRows
	}
	if err := s.Store.Load(ctx, libBucket(site), id, &l); err != nil {
		return l, err
	}
	if l.Root.Site != site {
		return l, os.ErrPermission
	}
	_, err := s.owners(ctx, []string{site})
	return l, err
}
func (s *server) libraryChanged(req string, l photos.Library, op string) {
	_ = s.Bus.Publish("library.changed", req, map[string]string{"siteId": l.Root.Site, "id": l.ID, "rev": l.Rev, "op": op})
}
func (s *server) photosChanged(req string, l photos.Library) {
	s.work.album.invalidate(l.ID)
	s.notifyPhotos(req, l)
}
func (s *server) notifyPhotos(req string, l photos.Library) {
	_ = s.Bus.Publish("photos.changed", req, map[string]string{"siteId": l.Root.Site, "libraryId": l.ID})
}
func (s *server) albumRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	if p[0] == "photos" {
		s.photoRequest(w, r, p, key)
		return
	}
	if r.Method == "GET" {
		site := r.URL.Query().Get("siteId")
		if site == "" || !queryOK(r.URL.Query(), "siteId") {
			w.fail(400, "invalid_request")
			return
		}
		if _, err := s.owners(ctx, []string{site}); err != nil {
			workError(w, err)
			return
		}
		list, err := store.All[photos.Library](ctx, s.Store, libBucket(site))
		if err != nil {
			workError(w, err)
			return
		}
		w.send(200, "data", list)
		return
	}
	raw, ok := read(w, r)
	if !ok {
		return
	}
	if len(p) == 3 {
		l, err := s.library(ctx, p[1])
		if err != nil {
			workError(w, err)
			return
		}
		var scan libraryScan
		if wire.Object(raw, &scan) != nil || scan.Mode != "full" && scan.Mode != "incremental" {
			workError(w, os.ErrInvalid)
			return
		}
		if l.Kind == "books" || l.Kind == "music" {
			s.libraryJob(w, r, key, raw, "collection.scan", l, scan)
			return
		}
		if cinemaLibrary(l) {
			s.libraryJob(w, r, key, raw, "cinema.scan", l, scan)
			return
		}
		if l.Kind != "photos" {
			w.fail(422, "capability_unavailable")
			return
		}
		s.libraryJob(w, r, key, raw, "library.scan", l, scan)
		return
	}
	var input photos.Input
	if r.Method != "DELETE" && (wire.Object(raw, &input) != nil || !input.Valid()) {
		workError(w, os.ErrInvalid)
		return
	}
	if len(p) == 1 {
		site := input.Root.Site
		owners, err := s.owners(ctx, []string{site})
		if err != nil {
			workError(w, err)
			return
		}
		var created photos.Library
		s.memoMedia(w, r, key+"\x00"+site+owners[site], raw, func() (any, []store.Change, error) {
			created = photos.Library{ID: site + "~" + events.ID(), Rev: "1", Input: input, Count: "0"}
			return created, []store.Change{{Bucket: libBucket(site), ID: created.ID, Value: created}}, nil
		}, 201)
		if created.ID != "" {
			s.libraryChanged(w.id, created, "upsert")
		}
		return
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	l, err := s.library(ctx, p[1])
	if err != nil {
		workError(w, err)
		return
	}
	if !precondition(w, r, l.Rev) {
		return
	}
	if r.Method == "PUT" && input.Root.Site != l.Root.Site {
		workError(w, os.ErrInvalid)
		return
	}
	changes := []store.Change{}
	if l.Kind == "books" || l.Kind == "music" {
		old, err := store.All[collectionItem](ctx, s.Store, collectionBucket(l))
		if err != nil {
			workError(w, err)
			return
		}
		for _, v := range old {
			changes = append(changes, save(collectionBucket(l), v.File, nil))
		}
		if r.Method == "DELETE" || input.Kind != "books" {
			subs, err := store.All[struct{ ID string }](ctx, s.Store, subscriptionBucket(l))
			if err != nil {
				workError(w, err)
				return
			}
			for _, v := range subs {
				changes = append(changes, save(subscriptionBucket(l), v.ID, nil))
			}
		}
		l.Count = "0"
		l.Last = nil
	}
	// Drop derived rows when detaching the scope. No calls to any remote mutator.
	if r.Method == "DELETE" || l.Root != input.Root || l.Kind != input.Kind || cinemaLibrary(l) {
		if cinemaLibrary(l) {
			records, err := store.All[struct{ ID string }](ctx, s.Store, titles(l))
			if err != nil {
				workError(w, err)
				return
			}
			for _, v := range records {
				changes = append(changes, store.Change{Bucket: titles(l), ID: v.ID})
			}
		}
		list, err := store.All[photos.Asset](ctx, s.Store, assets(l))
		if err != nil {
			workError(w, err)
			return
		}
		for _, a := range list {
			changes = append(changes, store.Change{Bucket: assets(l), ID: a.ID})
		}
		l.Count = "0"
		l.Last = nil
	}
	op := "upsert"
	c := store.Change{Bucket: libBucket(l.Root.Site), ID: l.ID}
	l.Rev = photos.Next(l.Rev)
	if r.Method == "DELETE" {
		op = "delete"
	} else {
		l.Input = input
		c.Value = l
	}
	if err = s.Store.Batch(ctx, append(changes, c)...); err != nil {
		workError(w, err)
		return
	}
	s.libraryChanged(w.id, l, op)
	s.photosChanged(w.id, l)
	if op == "delete" {
		w.send(200, "data", map[string]bool{"ok": true})
		return
	}
	w.Header().Set("ETag", strconv.Quote(l.Rev))
	w.send(200, "data", l)
}
func (s *server) libraryJob(w response, r *http.Request, key string, raw []byte, kind string, l photos.Library, payload any) {
	site := l.Root.Site
	owners, err := s.owners(r.Context(), []string{site})
	if err != nil {
		workError(w, err)
		return
	}
	j, err := s.work.engine.Apply(key+"\x00"+site+owners[site], raw, func() (jobs.Task, string, error) {
		task, state, err := jobs.Create(kind, site, struct {
			Library, Rev, Center string
			Payload              any
		}{l.ID, l.Rev, l.Kind, payload}, owners)
		task.Job.Library = l.ID
		return task, state, err
	})
	if err != nil {
		workError(w, err)
		return
	}
	w.send(202, "data", j)
}
