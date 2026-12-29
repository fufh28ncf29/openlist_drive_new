package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type position struct {
	Position  *int64 `json:"positionMs,omitempty"`
	Duration  *int64 `json:"durationMs,omitempty"`
	Chapter   string `json:"chapterId,omitempty"`
	Page      *int   `json:"page,omitempty"`
	Offset    *int   `json:"offset,omitempty"`
	CFI       string `json:"cfi,omitempty"`
	Completed *bool  `json:"completed"`
}
type skip struct {
	Intro   *int64 `json:"introEndMs"`
	Credits *int64 `json:"creditsStartMs,omitempty"`
}

func validTags(tags []string) bool {
	if tags == nil || len(tags) > 128 {
		return false
	}
	for _, t := range tags {
		if strings.TrimSpace(t) == "" || len(t) > 256 {
			return false
		}
	}
	return true
}
func (s *server) mediaState(w response, r *http.Request, f store.File, kind string) {
	ctx := r.Context()
	var raw []byte
	if r.Method == "PUT" {
		var ok bool
		raw, ok = read(w, r)
		if !ok {
			return
		}
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	bucket := "media:" + kind
	type state struct {
		Rev string `json:"rev"`
	}
	var old json.RawMessage
	err := s.Store.Load(ctx, bucket, f.ID, &old)
	v := state{"0"}
	if err == nil {
		if err = json.Unmarshal(old, &v); err != nil {
			workError(w, err)
			return
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		workError(w, err)
		return
	}
	if r.Method == "GET" {
		if old == nil {
			if kind == "progress" {
				old = json.RawMessage(`{"rev":"0","completed":false}`)
			} else {
				old = json.RawMessage(`{"rev":"0","introEndMs":0}`)
			}
		}
		w.Header().Set("ETag", strconv.Quote(v.Rev))
		w.send(200, "data", old)
		return
	}
	if !precondition(w, r, v.Rev) {
		return
	}
	n, _ := strconv.Atoi(v.Rev)
	v.Rev = strconv.Itoa(n + 1)
	var value any
	switch kind {
	case "tags":
		var in media.Tags
		if wire.Object(raw, &in) != nil || !validTags(in.Values) || in.Rev != "" && in.Rev != strconv.Itoa(n) {
			workError(w, os.ErrInvalid)
			return
		}
		in.Rev = v.Rev
		value = in
	case "progress":
		var in position
		if wire.Object(raw, &in) != nil || in.Completed == nil || in.Position != nil && *in.Position < 0 || in.Duration != nil && (*in.Duration < 0 || in.Position != nil && *in.Position > *in.Duration) || in.Page != nil && (*in.Page < 0 || in.Chapter != "") || in.Offset != nil && *in.Offset < 0 || in.CFI != "" && (in.Chapter == "" || in.Page != nil || books.ValidateCFI(in.CFI) != nil) {
			workError(w, os.ErrInvalid)
			return
		}
		value = struct {
			position
			state
			Updated time.Time `json:"updatedAt"`
		}{in, v, time.Now().UTC()}
	case "skip":
		var in skip
		if wire.Object(raw, &in) != nil || in.Intro == nil || *in.Intro < 0 || in.Credits != nil && *in.Credits < *in.Intro {
			workError(w, os.ErrInvalid)
			return
		}
		value = struct {
			skip
			state
		}{in, v}
	}
	if err = s.Store.Batch(ctx, store.Change{Bucket: bucket, ID: f.ID, Value: value}); err != nil {
		workError(w, err)
		return
	}
	if kind == "progress" {
		s.publishChange("progress.changed", w.id, f.Site, f.ID, v.Rev, "upsert")
	}
	_ = s.Bus.Publish("media.changed", w.id, map[string]any{"siteId": f.Site, "fileIds": []string{f.ID}})
	w.Header().Set("ETag", strconv.Quote(v.Rev))
	w.send(200, "data", value)
}
