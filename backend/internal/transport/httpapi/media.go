package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

func mediaMethods(p []string) string {
	switch strings.Join(p, "/") {
	case "tools":
		return "GET"
	case "tools/media", "tools/rclone/plan":
		return "POST"
	}
	if len(p) < 2 || p[1] == "" {
		return ""
	}
	switch p[0] {
	case "artifacts":
		if len(p) == 2 {
			return "GET, DELETE"
		}
	case "files":
		if len(p) == 3 && p[2] == "thumbnail" {
			return "GET"
		}
	case "media":
		if len(p) == 2 {
			return "GET"
		}
		if len(p) == 3 {
			switch p[2] {
			case "tags":
				return "PUT"
			case "progress", "skip":
				return "GET, PUT"
			}
		}
	}
	return ""
}
func (s *server) members(ctx context.Context, site, dir string) ([]store.File, error) {
	// Read a single snapshot even when another center publishes this directory.
	list, _, err := s.Store.Query(ctx, store.Query{Site: site, Dir: dir, Limit: 100000})
	return list, err
}
func (s *server) mediaRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	q := r.URL.Query()
	if p[0] == "tools" {
		if len(p) == 1 {
			w.send(200, "data", tools.List())
			return
		}
		raw, ok := read(w, r)
		if !ok {
			return
		}
		if p[1] == "rclone" {
			var tune tools.Tune
			if wire.Object(raw, &tune) != nil {
				workError(w, os.ErrInvalid)
				return
			}
			plan, err := tune.Plan()
			if err != nil {
				workError(w, err)
				return
			}
			s.memoMedia(w, r, key, raw, func() (any, []store.Change, error) { return plan, nil, nil }, 200)
			return
		}
		var in media.Request
		if wire.Object(raw, &in) != nil || !in.Valid() {
			workError(w, os.ErrInvalid)
			return
		}
		if in.Edge == 0 && in.Action != "probe" && in.Action != "compatible" {
			in.Edge = 512
		}
		f, err := s.Store.File(ctx, in.File)
		if err != nil {
			workError(w, err)
			return
		}
		if in.Action == "compatible" && f.Kind != "video" || f.Kind != "photo" && f.Kind != "audio" && f.Kind != "video" || f.Kind == "audio" && in.Action != "probe" {
			w.fail(415, "unsupported_media")
			return
		}
		if f.Kind != "photo" || in.Action == "frame" {
			if in.Action == "probe" && !tools.Has("ffprobe") || in.Action != "probe" && !tools.Has("ffmpeg") {
				workError(w, tools.ErrUnavailable)
				return
			}
		}
		owners, err := s.owners(ctx, []string{f.Site})
		if err != nil {
			workError(w, err)
			return
		}
		j, err := s.work.engine.Apply(key+"\x00"+owners[f.Site], raw, func() (jobs.Task, string, error) {
			return jobs.Create("tools.media", f.Site, mediaTask{in, f.Rev}, owners)
		})
		if err != nil {
			workError(w, err)
			return
		}
		w.send(202, "data", j)
		return
	}
	if p[0] == "artifacts" {
		s.artifact(w, r, p[1])
		return
	}
	f, err := s.Store.File(ctx, p[1])
	if err != nil {
		workError(w, err)
		return
	}
	if _, err = s.owners(ctx, []string{f.Site}); err != nil {
		workError(w, err)
		return
	}
	if p[0] == "files" {
		edge, err := strconv.Atoi(q.Get("edge"))
		if err != nil || edge < 64 || edge > 2048 || !queryOK(q, "edge, format, load") {
			w.fail(400, "invalid_request")
			return
		}
		if q.Has("format") && q.Get("format") != "jpeg" {
			workError(w, tools.ErrUnavailable)
			return
		}
		if q.Has("load") && !allowed("visible, lite", q.Get("load")) {
			w.fail(400, "invalid_request")
			return
		}
		if q.Get("load") == "visible" && (f.Kind == "photo" || f.Kind == "audio") || q.Get("load") == "lite" && f.Kind == "photo" {
			s.visiblePreview(w, r, f, edge)
			return
		}
		var id string
		if err = s.Store.Load(ctx, "thumbs", thumbKey(f, edge), &id); err != nil {
			workError(w, err)
			return
		}
		s.artifact(w, r, id)
		return
	}
	if len(p) == 3 {
		s.mediaState(w, r, f, p[2])
		return
	}
	if !queryOK(q, "audioLang, subtitleLang") {
		w.fail(400, "invalid_request")
		return
	}
	peers, err := s.members(ctx, f.Site, path.Dir(f.Path))
	if err != nil {
		workError(w, err)
		return
	}
	var m media.Metadata
	if err = s.Store.Load(ctx, "probe", f.ID+":"+f.Rev, &m); err != nil && !errors.Is(err, sql.ErrNoRows) {
		workError(w, err)
		return
	}
	d := media.Describe(f, m, peers, q.Get("audioLang"), q.Get("subtitleLang"))
	if err = s.Store.Load(ctx, "media:tags", f.ID, &d.Tags); err != nil && !errors.Is(err, sql.ErrNoRows) {
		workError(w, err)
		return
	}
	w.send(200, "data", d)
}
func (s *server) memoMedia(w response, r *http.Request, key string, raw []byte, apply func() (any, []store.Change, error), status int) {
	s.memoMutation(w, r, key, raw, apply, status)
}
func (s *server) memoMutation(w response, r *http.Request, key string, raw []byte, apply func() (any, []store.Change, error), status int) bool {
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	return s.memoLocked(w, r, key, raw, apply, status)
}

// Caller serializes this key namespace (media or NAS). Slow NAS probes
// must not stall unrelated queue and library writes.
func (s *server) memoLocked(w response, r *http.Request, key string, raw []byte, apply func() (any, []store.Change, error), status int) bool {
	ctx := r.Context()
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	var old memo
	err := s.Store.Load(ctx, "media-writes", id, &old)
	if err == nil && time.Since(old.At) < 24*time.Hour {
		if hash != old.Hash {
			workError(w, jobs.Conflict)
			return false
		}
		w.send(status, "data", old.Value)
		return false
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		workError(w, err)
		return false
	}
	body, changes, err := apply()
	if err != nil {
		workError(w, err)
		return false
	}
	data, err := json.Marshal(body)
	if err != nil {
		workError(w, err)
		return false
	}
	changes = append(changes, store.Change{Bucket: "media-writes", ID: id, Value: memo{hash, data, time.Now()}})
	if err = s.Store.Batch(ctx, changes...); err != nil {
		workError(w, err)
		return false
	}
	w.send(status, "data", body)
	return true
}

type mediaTask struct {
	Request media.Request
	Rev     string
}

func thumbKey(f store.File, edge int) string { return f.ID + ":" + f.Rev + ":" + strconv.Itoa(edge) }
func (s *server) executeMedia(ctx context.Context, env transfer.Env, t jobs.Task) error {
	var in mediaTask
	if err := json.Unmarshal(t.Input, &in); err != nil {
		return err
	}
	req := in.Request
	f, err := s.Store.File(ctx, req.File)
	if err != nil {
		return err
	}
	if f.Rev != in.Rev || f.Site != t.Job.Site {
		return jobs.Conflict
	}
	name := filepath.Join(env.Temp, "artifact-"+t.Job.ID)
	a := jobs.Artifact{ID: t.Job.ID, Name: req.Action + ".jpg", Mime: "image/jpeg", Expires: time.Now().UTC().Add(24 * time.Hour)}
	var m media.Metadata
	if req.Action == "compatible" {
		if err := media.Compatible(ctx, env.Clients[f.Site], env.Temp, f, name); err != nil {
			return err
		}
		st, err := os.Stat(name)
		if err != nil {
			os.Remove(name)
			return err
		}
		a.Name, a.Mime, a.Size = "compatible.mp4", "video/mp4", strconv.FormatInt(st.Size(), 10)
	} else {
		var data []byte
		m, data, err = media.Process(ctx, env.Clients[f.Site], env.Temp, f, req)
		if err != nil {
			return err
		}
		a.Size = strconv.Itoa(len(data))
		if req.Action == "probe" {
			a.Mime, a.Name = "application/json", "probe.json"
		}
		if err = os.WriteFile(name, data, 0600); err != nil {
			os.Remove(name)
			return err
		}
	}
	changes := []store.Change{{Bucket: "artifacts", ID: a.ID, Value: a}}
	if m.Tracks != nil {
		changes = append(changes, store.Change{Bucket: "probe", ID: f.ID + ":" + f.Rev, Value: m})
	}
	if req.Action == "thumbnail" {
		changes = append(changes, store.Change{Bucket: "thumbs", ID: thumbKey(f, req.Edge), Value: a.ID})
	}
	if err = s.Store.Batch(ctx, changes...); err != nil {
		os.Remove(name)
		return err
	}
	_ = s.Bus.Publish("media.changed", t.Job.ID, map[string]any{"siteId": f.Site, "fileIds": []string{f.ID}})
	return nil
}
func (s *server) artifact(w response, r *http.Request, id string) {
	ctx := r.Context()
	var a jobs.Artifact
	if err := s.Store.Load(ctx, "artifacts", id, &a); err != nil {
		workError(w, err)
		return
	}
	t, err := s.work.engine.Get(id)
	if err != nil {
		workError(w, err)
		return
	}
	if t.Job.State != "succeeded" {
		workError(w, jobs.Conflict)
		return
	}
	if t.Job.Kind != "diagnostics.export" {
		owners, err := s.owners(ctx, []string{t.Job.Site})
		if err != nil {
			workError(w, err)
			return
		}
		if owners[t.Job.Site] != t.Owners[t.Job.Site] {
			workError(w, os.ErrPermission)
			return
		}
	}
	name := filepath.Join(s.work.temp, "artifact-"+a.ID)
	if r.Method == "DELETE" || time.Now().After(a.Expires) {
		if err = os.Remove(name); err != nil && !os.IsNotExist(err) {
			workError(w, err)
			return
		}
		if r.Method == "DELETE" {
			if err = s.Store.Batch(ctx, store.Change{Bucket: "artifacts", ID: id}); err != nil {
				workError(w, err)
				return
			}
			w.send(200, "data", map[string]bool{"ok": true})
			return
		}
		w.fail(410, "expired")
		return
	}
	file, err := os.Open(name)
	if err != nil {
		w.fail(410, "expired")
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", a.Mime)
	w.Header().Set("ETag", strconv.Quote(a.ID))
	http.ServeContent(w, r, a.Name, time.Time{}, file)
}

// Preserve tombstones for 410 responses after removing the bytes.
func (s *server) expireArtifacts(now time.Time) {
	list, err := store.All[jobs.Artifact](context.Background(), s.Store, "artifacts")
	if err != nil {
		return
	}
	for _, a := range list {
		if now.After(a.Expires) && filepath.Base(a.ID) == a.ID {
			_ = os.Remove(filepath.Join(s.work.temp, "artifact-"+a.ID))
		}
	}
}
