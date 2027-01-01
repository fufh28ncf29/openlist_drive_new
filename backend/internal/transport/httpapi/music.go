package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	b "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	m "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/music"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

func (s *server) musicRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	q := r.URL.Query()
	switch p[1] {
	case "queue":
		s.queueRequest(w, r, p, key)
	case "playlists":
		s.playlists(w, r, p, key)
	case "tracks":
		if len(p) == 4 {
			s.lyrics(w, r, p[2])
			return
		}
		if !queryOK(q, "limit, cursor, libraryId, q, artist, album, folderId, group, groupKey") || q.Has("group") && !allowed("folders, artists, albums", q.Get("group")) || q.Has("groupKey") && !q.Has("group") {
			w.fail(400, "invalid_request")
			return
		}
		l, e := s.library(ctx, q.Get("libraryId"))
		if e != nil {
			workError(w, e)
			return
		}
		if l.Kind != "music" {
			workError(w, os.ErrInvalid)
			return
		}
		items, e := store.All[collectionItem](ctx, s.Store, collectionBucket(l))
		if e != nil {
			workError(w, e)
			return
		}
		songs := []m.Song{}
		for _, v := range items {
			t := v.Track
			if t == nil || q.Has("folderId") && t.Folder != q.Get("folderId") || q.Has("artist") && !strings.EqualFold(t.Artist, q.Get("artist")) || q.Has("album") && !strings.EqualFold(t.Album, q.Get("album")) {
				continue
			}
			if strings.Contains(strings.ToLower(t.Title+" "+t.Artist+" "+t.Album), strings.ToLower(q.Get("q"))) {
				songs = append(songs, t.Song)
			}
		}
		sort.SliceStable(songs, func(i, j int) bool { return songs[i].Title < songs[j].Title })
		if by := q.Get("group"); by != "" {
			type group struct {
				Key   string `json:"id"`
				Name  string `json:"name"`
				Count int    `json:"count"`
				Cover m.Song `json:"cover"`
			}
			index := map[string]*group{}
			groups := []*group{}
			selected := []m.Song{}
			for _, song := range songs {
				id, name := "d:"+song.Dir, song.Dir
				if by == "artists" {
					name = strings.TrimSpace(song.Artist)
					id = "a:" + strings.ToLower(name)
				} else if by == "albums" {
					if album := strings.TrimSpace(song.Album); album != "" {
						id, name = "l:"+strings.ToLower(album), album
					} else if name != "" {
						name = path.Base(name)
					}
				}
				if q.Has("groupKey") {
					if id == q.Get("groupKey") {
						selected = append(selected, song)
					}
					continue
				}
				g := index[id]
				if g == nil {
					g = &group{Key: id, Name: name, Cover: song}
					index[id] = g
					groups = append(groups, g)
				}
				if g.Cover.Cover == nil && song.Cover != nil {
					g.Cover = song
				}
				g.Count++
			}
			if q.Has("groupKey") {
				pageOf(w, r, selected)
			} else {
				sort.SliceStable(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
				pageOf(w, r, groups)
			}
			return
		}
		pageOf(w, r, songs)
	}
}
func (s *server) lyrics(w response, r *http.Request, id string) {
	ctx := r.Context()
	item, f, e := s.item(ctx, id, "music")
	if e != nil {
		workError(w, e)
		return
	}
	t := item.Track
	bucket := mediaBucket(f.Site, "lyrics")
	q := r.URL.Query()
	source := q.Get("source")
	if source == "" {
		source = "auto"
	}
	if !queryOK(q, "source") || !allowed("auto, sibling, embedded, lrclib, netease, qq, online", source) {
		w.fail(400, "invalid_request")
		return
	}
	var in m.Correction
	if r.Method == "PUT" {
		if _, ok := decodeBody(w, r, &in); !ok {
			return
		}
		if in.Offset == nil || *in.Offset < -86400000 || *in.Offset > 86400000 {
			workError(w, os.ErrInvalid)
			return
		}
		s.work.mu.Lock()
		defer s.work.mu.Unlock()
	}
	v := m.Lyrics{Rev: "0"}
	e = s.Store.Load(ctx, bucket, id, &v)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		workError(w, e)
		return
	}
	if r.Method == "PUT" {
		if !precondition(w, r, v.Rev) {
			return
		}
		v = m.Parse(in.Text, "manual", photos.Next(v.Rev))
		v.Offset = *in.Offset
		if e = s.Store.Batch(ctx, save(bucket, id, v)); e != nil {
			workError(w, e)
			return
		}
		_ = s.Bus.Publish("media.changed", w.id, map[string]any{"siteId": f.Site, "fileIds": []string{id}})
	} else if source != "auto" || v.Rev == "0" {
		var text, trans string
		if (source == "auto" || source == "sibling") && t.Sibling != "" {
			side, err := s.Store.File(ctx, t.Sibling)
			if err == nil && side.Site == f.Site && path.Dir(side.Path) == path.Dir(f.Path) && strings.EqualFold(path.Ext(side.Path), ".lrc") {
				raw, err := s.fileBytes(ctx, side, 1<<20, false)
				if err == nil {
					text = b.Decode(raw)
					if text != "" {
						source = "sibling"
					}
				}
			}
		}
		if source == "auto" || source == "embedded" {
			source = "embedded"
			text = t.Embedded
		}
		if allowed("lrclib, netease, qq, online", source) {
			var resolved string
			text, trans, resolved, e = m.LookupSource(ctx, source, t.Song)
			if e != nil && !errors.Is(e, os.ErrNotExist) {
				w.fail(502, "upstream_failed")
				return
			}
			source = resolved
		}
		if text == "" {
			source = "none"
		}
		v = m.ParseBilingual(text, trans, source, v.Rev)
	}
	w.Header().Set("ETag", strconv.Quote(v.Rev))
	w.send(200, "data", v)
}
func (s *server) validTracks(ctx context.Context, ids []string, site string) error {
	if ids == nil || len(ids) > 10000 {
		return os.ErrInvalid
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		item, f, e := s.item(ctx, id, "music")
		if e != nil {
			return e
		}
		if item.Track == nil || site != "" && site != f.Site {
			return os.ErrPermission
		}
	}
	return nil
}
func (s *server) playlists(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	site := r.URL.Query().Get("siteId")
	var id string
	if len(p) == 3 {
		id = p[2]
		site, _, _ = strings.Cut(id, "~")
	}
	var in m.PlaylistInput
	var raw []byte
	if r.Method == "POST" || r.Method == "PUT" {
		var ok bool
		raw, ok = decodeBody(w, r, &in)
		if !ok {
			return
		}
		if r.Method == "POST" {
			site = in.Site
		}
		if in.Site != site || strings.TrimSpace(in.Name) == "" || len(in.Name) > 256 {
			workError(w, os.ErrInvalid)
			return
		}
		if e := s.validTracks(ctx, in.Tracks, site); e != nil {
			workError(w, e)
			return
		}
	}
	owners, e := s.owners(ctx, []string{site})
	if e != nil {
		workError(w, e)
		return
	}
	bucket := mediaBucket(site, "playlists")
	if r.Method == "POST" {
		var v m.Playlist
		if s.memoMutation(w, r, key+owners[site], raw, func() (any, []store.Change, error) {
			v = m.Playlist{ID: site + "~" + events.ID(), Rev: "1", PlaylistInput: in}
			return v, []store.Change{save(bucket, v.ID, v)}, nil
		}, 201) {
			s.publishChange("music.playlist.changed", w.id, site, v.ID, v.Rev, "upsert")
		}
		return
	}
	if len(p) == 2 {
		list, e := store.All[m.Playlist](ctx, s.Store, bucket)
		if e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, list)
		return
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	var v m.Playlist
	if e = s.Store.Load(ctx, bucket, id, &v); e != nil {
		workError(w, e)
		return
	}
	if r.Method != "GET" {
		if !precondition(w, r, v.Rev) {
			return
		}
		v.Rev = photos.Next(v.Rev)
		v.PlaylistInput = in
		op := "upsert"
		var value any = v
		if r.Method == "DELETE" {
			value = nil
			op = "delete"
		}
		if e = s.Store.Batch(ctx, save(bucket, id, value)); e != nil {
			workError(w, e)
			return
		}
		s.publishChange("music.playlist.changed", w.id, site, id, v.Rev, op)
		if value == nil {
			w.send(200, "data", map[string]bool{"ok": true})
			return
		}
	}
	w.Header().Set("ETag", strconv.Quote(v.Rev))
	w.send(200, "data", v)
}
func (s *server) queue(ctx context.Context) (m.State, error) {
	v := m.Empty()
	e := s.Store.Load(ctx, "music", "queue", &v)
	if errors.Is(e, sql.ErrNoRows) {
		return v, nil
	}
	for site, owner := range v.Owners {
		current, err := s.owners(ctx, []string{site})
		if err != nil || current[site] != owner {
			return m.Empty(), nil
		}
	}
	return v, e
}
func (s *server) queueRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	if r.Method == "GET" {
		v, e := s.queue(ctx)
		if e != nil {
			workError(w, e)
			return
		}
		w.send(200, "data", v.Queue)
		return
	}
	raw, ok := read(w, r)
	if !ok {
		return
	}
	var changed *m.Queue
	fresh := s.memoMutation(w, r, key, raw, func() (any, []store.Change, error) {
		v, e := s.queue(ctx)
		if e != nil {
			return nil, nil, e
		}
		if p[2] == "events" {
			var event m.Event
			if wire.Object(raw, &event) != nil {
				return nil, nil, os.ErrInvalid
			}
			applied, e := v.Consume(event, events.ID)
			if e != nil {
				return nil, nil, e
			}
			if !applied {
				return v.Queue, nil, nil
			}
		} else {
			var a m.Action
			if wire.Object(raw, &a) != nil {
				return nil, nil, os.ErrInvalid
			}
			if v.Rev != a.Rev {
				return nil, nil, store.ErrRevision
			}
			if a.Action == "appendFolder" {
				folder, e := s.Store.File(ctx, a.Folder)
				if e != nil || folder.Kind != "folder" || a.Tracks != nil {
					return nil, nil, os.ErrInvalid
				}
				peers, e := s.members(ctx, folder.Site, folder.Path)
				if e != nil {
					return nil, nil, e
				}
				for _, f := range peers {
					if f.Kind == "audio" {
						a.Tracks = append(a.Tracks, f.ID)
					}
				}
			}
			if a.Tracks != nil {
				if e = s.validTracks(ctx, a.Tracks, ""); e != nil {
					return nil, nil, e
				}
			}
			if e = v.Apply(a, events.ID); e != nil {
				return nil, nil, e
			}
			sites := map[string]bool{}
			ids := []string{}
			for _, entry := range v.Entries {
				f, e := s.Store.File(ctx, entry.Track)
				if e != nil {
					return nil, nil, e
				}
				if !sites[f.Site] {
					sites[f.Site] = true
					ids = append(ids, f.Site)
				}
			}
			v.Owners, e = s.owners(ctx, ids)
			if e != nil {
				return nil, nil, e
			}
		}
		v.Rev = photos.Next(v.Rev)
		changed = &v.Queue
		return v.Queue, []store.Change{save("music", "queue", v)}, nil
	}, 200)
	if fresh && changed != nil {
		_ = s.Bus.Publish("music.queue.changed", w.id, *changed)
	}
}
