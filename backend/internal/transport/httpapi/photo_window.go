package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

// One immutable sorted view per runtime. Consecutive pages and the month
// rail share it. Never hash or encode the entire album just to serve 100 rows.
type albumWindow struct {
	sync.Mutex
	id, key, generation string
	rows                []photos.Photo
}

func (a *albumWindow) invalidate(id string) {
	a.Lock()
	defer a.Unlock()
	if a.id == id {
		a.rows = nil
		a.generation = ""
	}
}

func (s *server) photoWindow(ctx context.Context, l photos.Library, filter photos.Filter) ([]photos.Photo, string, error) {
	a := &s.work.album
	raw, _ := json.Marshal(filter)
	key := string(raw)
	a.Lock()
	defer a.Unlock()
	if a.id != l.ID || a.generation == "" {
		a.generation = events.ID()
		a.id = l.ID
		a.rows = nil
	}
	if a.rows == nil || a.key != key {
		values, err := store.All[photos.Asset](ctx, s.Store, assets(l))
		if err != nil {
			return nil, "", err
		}
		a.rows = filter.Select(values)
		a.key = key
	}
	return a.rows, a.generation, nil
}

func photoPage(w response, r *http.Request, rows []photos.Photo, generation string) {
	v := r.URL.Query()
	limit := 60
	if v.Has("limit") {
		limit, _ = strconv.Atoi(v.Get("limit"))
	}
	if limit < 1 || limit > 200 {
		w.fail(400, "invalid_request")
		return
	}
	cur := v.Get("cursor")
	v.Del("cursor")
	snapshot := fmt.Sprintf("%x", sha256.Sum256([]byte(generation+"?"+v.Encode())))
	start := 0
	if cur != "" {
		key, n, _ := strings.Cut(cur, ".")
		offset, err := strconv.Atoi(n)
		if err != nil || key != snapshot || offset < 0 || offset >= len(rows) {
			w.fail(410, "cursor_expired")
			return
		}
		start = offset
	}
	end := min(start+limit, len(rows))
	var next *string
	if end < len(rows) {
		token := snapshot + "." + strconv.Itoa(end)
		next = &token
	}
	w.send(200, "data", map[string]any{"items": rows[start:end], "snapshot": snapshot, "next": next, "total": len(rows)})
}

func photoFolders(w response, r *http.Request, rows []photos.Photo) {
	type group struct {
		Path  string `json:"path"`
		Count int    `json:"count"`
		Cover string `json:"coverId"`
	}
	byPath := map[string]*group{}
	list := []*group{}
	for _, item := range rows {
		if item.Folder == "" {
			continue
		}
		if byPath[item.Folder] == nil {
			v := &group{Path: item.Folder, Cover: item.File}
			byPath[item.Folder] = v
			list = append(list, v)
		}
		byPath[item.Folder].Count++
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
	pageOf(w, r, list)
}
