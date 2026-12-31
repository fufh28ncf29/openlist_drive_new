package httpapi

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type patchPhoto struct {
	Favorite *bool      `json:"favorite"`
	Hidden   *bool      `json:"hidden"`
	Taken    *time.Time `json:"takenAt"`
}
type metadataRequest struct {
	Mode    string              `json:"mode"`
	IDs     []string            `json:"photoIds"`
	Entries map[string][]string `json:"entries"`
}

func (m metadataRequest) ids() []string {
	if m.Mode == "exif" && m.Entries == nil {
		return m.IDs
	}
	if m.Mode != "tags" || m.IDs != nil {
		return nil
	}
	ids := []string{}
	for id, tags := range m.Entries {
		if !validTags(tags) {
			return nil
		}
		ids = append(ids, id)
	}
	return ids
}
func (s *server) photoRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	if len(p) == 1 || p[1] == "timeline" {
		s.photoList(w, r, len(p) > 1)
		return
	}
	if p[1] == "metadata" {
		raw, ok := read(w, r)
		if !ok {
			return
		}
		var in metadataRequest
		if wire.Object(raw, &in) != nil {
			workError(w, os.ErrInvalid)
			return
		}
		ids := in.ids()
		if len(ids) == 0 || len(ids) > 1000 {
			workError(w, os.ErrInvalid)
			return
		}
		lib, _, _ := strings.Cut(ids[0], ".")
		l, err := s.library(ctx, lib)
		if err != nil {
			workError(w, err)
			return
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if !strings.HasPrefix(id, lib+".") || seen[id] {
				workError(w, os.ErrInvalid)
				return
			}
			seen[id] = true
			var a photos.Asset
			if err = s.Store.Load(ctx, assets(l), id, &a); err != nil {
				workError(w, err)
				return
			}
		}
		s.libraryJob(w, r, key, raw, "photos.metadata", l, in)
		return
	}
	var patch patchPhoto
	if r.Method == "PATCH" {
		raw, ok := read(w, r)
		if !ok {
			return
		}
		if wire.Object(raw, &patch) != nil || patch.Favorite == nil && patch.Hidden == nil && patch.Taken == nil || patch.Taken != nil && patch.Taken.IsZero() {
			workError(w, os.ErrInvalid)
			return
		}
		s.work.mu.Lock()
		defer s.work.mu.Unlock()
	}
	lib, _, _ := strings.Cut(p[1], ".")
	l, err := s.library(ctx, lib)
	if err != nil {
		workError(w, err)
		return
	}
	var a photos.Asset
	if err = s.Store.Load(ctx, assets(l), p[1], &a); err != nil {
		workError(w, err)
		return
	}
	if r.Method == "PATCH" {
		if !precondition(w, r, a.Rev) {
			return
		}
		if patch.Favorite != nil {
			a.Favorite = *patch.Favorite
		}
		if patch.Hidden != nil {
			a.Hidden = *patch.Hidden
		}
		if patch.Taken != nil {
			a.Taken = *patch.Taken
			a.Corrected = true
		}
		a.Rev = photos.Next(a.Rev)
		if err = s.Store.Batch(ctx, store.Change{Bucket: assets(l), ID: a.ID, Value: a}); err != nil {
			workError(w, err)
			return
		}
		s.photosChanged(w.id, l)
	}
	w.Header().Set("ETag", strconv.Quote(a.Rev))
	w.send(200, "data", a.Photo)
}
func (s *server) photoList(w response, r *http.Request, timeline bool) {
	ctx := r.Context()
	q := r.URL.Query()
	keys := "libraryId, cursor, limit, from, to, kind, favorite, hidden, q, folder, located, folders, anniversary, zone"
	if timeline {
		keys += ", group, timezone"
	}
	filter := photos.Filter{Folder: q.Get("folder"), Located: q.Get("located") == "true", Kind: q.Get("kind"), Query: q.Get("q"), Tags: q["tags"]}
	q.Del("tags")
	invalid := func() { w.fail(400, "invalid_request") }
	if !queryOK(q, keys) || q.Get("libraryId") == "" || q.Has("located") && !allowed("true, false", q.Get("located")) || q.Has("folders") && (timeline || !allowed("true, false", q.Get("folders"))) || filter.Kind != "" && !allowed("still, live, video", filter.Kind) {
		invalid()
		return
	}
	for k, dst := range map[string]*time.Time{"from": &filter.From, "to": &filter.To} {
		if q.Has(k) {
			v, err := time.Parse(time.RFC3339Nano, q.Get(k))
			if err != nil {
				invalid()
				return
			}
			*dst = v
		}
	}
	if !filter.To.IsZero() && !filter.From.Before(filter.To) {
		invalid()
		return
	}
	for _, k := range []string{"hidden", "favorite"} {
		if q.Has(k) {
			v := q.Get(k) == "true"
			if !v && q.Get(k) != "false" {
				invalid()
				return
			}
			if k == "hidden" {
				filter.Hidden = v
			} else {
				filter.Favorite = &v
			}
		}
	}
	l, err := s.library(ctx, q.Get("libraryId"))
	if err != nil {
		workError(w, err)
		return
	}
	if l.Kind != "photos" {
		invalid()
		return
	}
	list, snapshot, err := s.photoWindow(ctx, l, filter)
	if err != nil {
		workError(w, err)
		return
	}
	if q.Has("anniversary") {
		today, e := time.Parse("2006-01-02", q.Get("anniversary"))
		zone, z := time.LoadLocation(q.Get("zone"))
		if e != nil || z != nil || q.Get("zone") == "" || q.Get("zone") == "Local" {
			invalid()
			return
		}
		matches := []photos.Photo{}
		for _, photo := range list {
			y, m, d := photo.Taken.In(zone).Date()
			if y > 1970 && y < today.Year() && m == today.Month() && d == today.Day() {
				matches = append(matches, photo)
			}
		}
		list = matches
	}
	if !timeline {
		if q.Get("folders") == "true" {
			photoFolders(w, r, list)
			return
		}
		photoPage(w, r, list, snapshot)
		return
	}
	group, zone := q.Get("group"), q.Get("timezone")
	if !allowed("day, month, year", group) || zone == "" || zone == "Local" {
		invalid()
		return
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		invalid()
		return
	}
	pageOf(w, r, photos.Timeline(list, group, loc))
}
