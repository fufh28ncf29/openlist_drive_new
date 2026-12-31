package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/nas"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/secrets"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	syncer "github.com/fufh28ncf29/openlist_drive_new/backend/internal/sync"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type workState struct {
	cloud           cloudRegistry
	album           albumWindow
	previews        previewPool
	watchCancel     context.CancelFunc
	watchDone       chan struct{}
	nas             nas.Manager
	nasMu           sync.Mutex
	mounts          *tools.MountManager
	syncWatcher     *syncer.Watcher
	reconcile       sync.Mutex
	downloadVault   secrets.Provider
	engine          *jobs.Engine
	roots           map[string]transfer.Root
	temp            string
	verifiedUploads map[string]bool
	mu              sync.Mutex
}

func (s *server) startWorkers() error {
	w := &s.work
	w.previews.slots = make(chan struct{}, 2)
	w.mounts = tools.NewMountManager()
	w.downloadVault = secrets.DownloadVault(s.DataDir)
	w.verifiedUploads = map[string]bool{}
	w.roots = map[string]transfer.Root{}
	for _, r := range s.Roots {
		if p, ok := s.RootPaths[r.ID]; ok {
			if !filepath.IsAbs(p) {
				return os.ErrInvalid
			}
			w.roots[r.ID] = transfer.Root{Path: p, Writable: r.Writable}
		}
	}
	w.temp = filepath.Join(s.DataDir, "staging")
	if err := os.MkdirAll(w.temp, 0700); err != nil {
		return err
	}
	e, err := jobs.New(s.Store, s.Bus, s.dispatch)
	w.engine = e
	if err == nil {
		e.OnCancel(s.cleanupCancelledTask)
		if watcher, wErr := syncer.NewWatcher(1500*time.Millisecond, s.triggerWatchedRule); wErr == nil {
			w.syncWatcher = watcher
			s.refreshWatcher()
		}
		s.clock.stop = make(chan struct{})
		s.clock.done = make(chan struct{})
		go s.schedule()
		ctx, cancel := context.WithCancel(context.Background())
		w.watchCancel = cancel
		w.watchDone = make(chan struct{})
		go s.watchDownloads(ctx)
	}
	return err
}
func (s *server) Close() {
	s.player.replace(nil)
	if s.work.syncWatcher != nil {
		s.work.syncWatcher.Close()
	}
	if s.work.mounts != nil {
		s.work.mounts.Close()
	}
	s.work.watchCancel()
	<-s.work.watchDone
	s.vault.stop()
	<-s.vault.done
	close(s.clock.stop)
	<-s.clock.done
	s.work.engine.Close()
	s.work.cloud.close("")
}

func workMethods(p string) string {
	parts := strings.Split(strings.TrimPrefix(p, "/v1/"), "/")
	if !strings.HasPrefix(p, "/v1/") {
		return ""
	}
	if m := desktopMountMethods(parts); m != "" {
		return m
	}
	if m := nasMethods(parts); m != "" {
		return m
	}
	if m := collectionMethods(parts); m != "" {
		return m
	}
	if m := cinemaMethods(parts); m != "" {
		return m
	}
	if m := albumMethods(parts); m != "" {
		return m
	}
	if m := mediaMethods(parts); m != "" {
		return m
	}
	if methods := syncMethods(parts); methods != "" {
		return methods
	}
	switch p {
	case "/v1/cloud-files":
		return "GET, POST"
	case "/v1/jobs":
		return "GET"
	case "/v1/uploads", "/v1/folder-downloads", "/v1/index/scans", "/v1/files/operations", "/v1/directories", "/v1/transfers":
		return "POST"
	}
	if len(parts) < 2 || parts[1] == "" {
		return ""
	}
	switch parts[0] {
	case "jobs":
		if len(parts) == 2 || len(parts) == 3 && parts[2] == "results" {
			return "GET"
		}
		if len(parts) == 3 && parts[2] == "actions" {
			return "POST"
		}
	case "uploads":
		if len(parts) == 2 {
			return "GET, DELETE"
		}
		if len(parts) == 3 && parts[2] == "complete" {
			return "POST"
		}
		if len(parts) == 4 && parts[2] == "chunks" {
			return "PUT"
		}
	}
	return ""
}
func workError(w response, err error) {
	switch {
	case errors.Is(err, tools.ErrUnavailable):
		w.fail(422, "capability_unavailable")
	case errors.Is(err, jobs.Conflict):
		w.fail(409, "conflict")
	case errors.Is(err, os.ErrInvalid):
		w.fail(422, "validation_failed")
	case errors.Is(err, os.ErrPermission):
		w.fail(403, "forbidden")
	case errors.Is(err, jobs.Offline):
		w.fail(503, "offline")
	default:
		remoteError(w, err)
	}
}

func pageOf[T any](w response, r *http.Request, values []T) {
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
	body, _ := json.Marshal(values)
	snap := fmt.Sprintf("%x", sha256.Sum256(append([]byte(r.URL.Path+"?"+v.Encode()), body...)))
	start := 0
	if cur != "" {
		key, n, _ := strings.Cut(cur, ".")
		offset, err := strconv.Atoi(n)
		if err != nil || key != snap || offset < 0 || offset >= len(values) {
			w.fail(410, "cursor_expired")
			return
		}
		start = offset
	}
	end := min(start+limit, len(values))
	var next *string
	if end < len(values) {
		n := snap + "." + strconv.Itoa(end)
		next = &n
	}
	if values == nil {
		values = []T{}
	}
	w.send(200, "data", map[string]any{"items": values[start:end], "next": next, "snapshot": snap})
}

func (s *server) workRequest(w response, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/"), "/")
	e := s.work.engine
	key := r.Header.Get("Idempotency-Key")
	if r.Method == "POST" && (key == "" || len(key) > 256 || len(r.Header.Values("Idempotency-Key")) != 1) {
		w.fail(400, "invalid_request")
		return
	}
	key = r.URL.Path + "\x00" + key
	if parts[0] == "cloud-files" && r.Method == "GET" {
		s.cloudStatus(w, r)
		return
	}
	if desktopMountMethods(parts) != "" {
		s.desktopMountRequest(w, r, parts)
		return
	}
	if nasMethods(parts) != "" {
		s.nasRequest(w, r, parts, key)
		return
	}
	if collectionMethods(parts) != "" {
		s.collectionRequest(w, r, parts, key)
		return
	}
	if cinemaMethods(parts) != "" {
		s.cinemaRequest(w, r, parts, key)
		return
	}
	if albumMethods(parts) != "" {
		s.albumRequest(w, r, parts, key)
		return
	}
	if mediaMethods(parts) != "" {
		s.mediaRequest(w, r, parts, key)
		return
	}
	if parts[0] == "sync" || parts[0] == "favorites" {
		s.syncRequest(w, r, parts, key)
		return
	}
	if parts[0] == "jobs" && r.Method == "GET" {
		if len(parts) == 1 {
			list, err := e.List()
			if err != nil {
				workError(w, err)
				return
			}
			out := []jobs.Job{}
			q := r.URL.Query()
			for i := len(list) - 1; i >= 0; i-- {
				j := list[i].Job
				if q.Has("kind") && q.Get("kind") != j.Kind || q.Has("siteId") && q.Get("siteId") != j.Site || q.Has("state") && q.Get("state") != j.State || q.Has("parentId") && q.Get("parentId") != j.Parent {
					continue
				}
				out = append(out, j)
			}
			pageOf(w, r, out)
			return
		}
		t, err := e.Get(parts[1])
		if err != nil {
			workError(w, err)
			return
		}
		if len(parts) == 3 {
			pageOf(w, r, t.Results)
			return
		}
		w.send(200, "data", t.Job)
		return
	}
	if parts[0] == "uploads" && r.Method != "POST" {
		s.chunk(w, r, parts)
		return
	}
	raw, ok := read(w, r)
	if !ok {
		return
	}
	if r.URL.Path == "/v1/directories" || r.URL.Path == "/v1/uploads" {
		s.onceWrite(w, r, key, raw)
		return
	}
	if parts[0] == "uploads" {
		s.work.mu.Lock()
		defer s.work.mu.Unlock()
	}
	status := 202
	j, err := e.Apply(key, raw, func() (jobs.Task, string, error) {
		if parts[0] == "jobs" {
			status = 200
			var v struct {
				Action string `json:"action"`
				Rev    string `json:"rev"`
			}
			if wire.Object(raw, &v) != nil {
				return jobs.Task{}, "", os.ErrInvalid
			}
			return e.Action(parts[1], v.Rev, v.Action)
		}
		return s.prepare(r.Context(), parts, raw)
	})
	if err != nil {
		workError(w, err)
		return
	}
	if parts[0] == "jobs" {
		status = 200
	}
	w.send(status, "data", j)
}

type memo struct {
	Hash  string
	Value json.RawMessage
	At    time.Time
}

func (s *server) onceWrite(w response, r *http.Request, key string, raw []byte) {
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	ctx := r.Context()
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	var cached memo
	err := s.Store.Load(ctx, "writes", key, &cached)
	if err == nil && time.Since(cached.At) < 24*time.Hour {
		if hash != cached.Hash {
			w.fail(409, "conflict")
			return
		}
		w.send(201, "data", cached.Value)
		return
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		workError(w, err)
		return
	}
	var data any
	var changes []store.Change
	if r.URL.Path == "/v1/uploads" {
		var in transfer.UploadInput
		if wire.Object(raw, &in) != nil || !transfer.ValidPath(in.Destination) || in.Destination.Path == "/" || !transfer.Policy(in.Collision) || in.Checksum != "" && !transfer.HashOK(in.Checksum) {
			w.fail(400, "invalid_request")
			return
		}
		size, err := strconv.ParseInt(in.Size, 10, 64)
		if err != nil || size < 0 || strconv.FormatInt(size, 10) != in.Size {
			w.fail(422, "validation_failed")
			return
		}
		if err := s.writable(ctx, in.Destination.Site, in.Destination.Path); err != nil {
			workError(w, err)
			return
		}
		owners, err := s.owners(ctx, []string{in.Destination.Site})
		if err != nil {
			workError(w, err)
			return
		}
		u := transfer.Upload{ID: events.ID(), Offset: "0", Size: in.Size, Max: transfer.MaxChunk, Expiry: time.Now().UTC().Add(24 * time.Hour)}
		session := transfer.Session{Upload: u, Owner: owners[in.Destination.Site], Input: in}
		changes = append(changes, session.Change())
		data = u
	} else {
		var in transfer.Path
		if wire.Object(raw, &in) != nil || !transfer.ValidPath(in) || in.Path == "/" {
			w.fail(400, "invalid_request")
			return
		}
		data, err = s.mkdir(ctx, in, w.id)
		if err != nil {
			workError(w, err)
			return
		}
	}
	payload, _ := json.Marshal(data)
	if err = s.Store.Batch(ctx, append(changes, store.Change{Bucket: "writes", ID: key, Value: memo{hash, payload, time.Now()}})...); err != nil {
		workError(w, err)
		return
	}
	w.send(201, "data", data)
}

func (s *server) chunk(w response, r *http.Request, parts []string) {
	ctx := r.Context()
	var data []byte
	var offset int64
	if r.Method == "PUT" {
		var err error
		offset, err = strconv.ParseInt(parts[3], 10, 64)
		if err != nil || offset < 0 || r.ContentLength < 1 || r.ContentLength > transfer.MaxChunk || r.Header.Get("Content-Type") != "application/octet-stream" {
			w.fail(400, "invalid_request")
			return
		}
		data, err = io.ReadAll(http.MaxBytesReader(w, r.Body, transfer.MaxChunk))
		if err != nil || int64(len(data)) != r.ContentLength {
			w.fail(400, "invalid_request")
			return
		}
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	var u transfer.Session
	if err := s.Store.Load(ctx, "uploads", parts[1], &u); err != nil {
		workError(w, err)
		return
	}
	if r.Method == "DELETE" {
		if u.Sealed {
			w.fail(409, "conflict")
			return
		}
		if err := s.Store.Batch(ctx, store.Change{Bucket: "uploads", ID: u.Upload.ID}); err != nil {
			workError(w, err)
			return
		}
		delete(s.work.verifiedUploads, u.Upload.ID)
		_ = os.Remove(u.File(s.work.temp))
		w.send(200, "data", map[string]bool{"ok": true})
		return
	}
	if r.Method == "PUT" {
		if err := s.writable(ctx, u.Input.Destination.Site, u.Input.Destination.Path); err != nil {
			workError(w, err)
			return
		}
	}
	if time.Now().After(u.Upload.Expiry) {
		w.fail(410, "expired")
		return
	}
	if !u.Sealed && !s.work.verifiedUploads[u.Upload.ID] {
		if err := u.VerifyPrefix(s.work.temp); err != nil {
			workError(w, err)
			return
		}
		s.work.verifiedUploads[u.Upload.ID] = true
	}
	if r.Method == "PUT" {
		if err := u.Chunk(ctx, s.Store, s.work.temp, offset, data, r.Header.Get("X-Chunk-SHA256")); err != nil {
			workError(w, err)
			return
		}
	}
	w.send(200, "data", u.Upload)
}
func (s *server) cleanupCancelledTask(t jobs.Task) {
	if t.Job.Kind != "transfer" {
		return
	}
	var req transfer.Request
	if json.Unmarshal(t.Input, &req) != nil || req.Source.Remote == nil || req.Destination.Local == nil {
		return
	}
	rootCfg, ok := s.work.roots[req.Destination.Local.Root]
	if !ok {
		return
	}
	key := transfer.CheckpointKey(t.Owners[req.Source.Remote.Site], req, rootCfg.Path)
	if key == "" {
		return
	}
	if list, err := s.work.engine.List(); err == nil {
		for _, other := range list {
			if other.Job.ID == t.Job.ID || other.Job.Kind != "transfer" {
				continue
			}
			switch other.Job.State {
			case "queued", "running", "waiting", "paused", "cancelling":
				var oreq transfer.Request
				if json.Unmarshal(other.Input, &oreq) == nil && oreq.Source.Remote != nil && oreq.Destination.Local != nil {
					if oroot, ok := s.work.roots[oreq.Destination.Local.Root]; ok && transfer.CheckpointKey(other.Owners[oreq.Source.Remote.Site], oreq, oroot.Path) == key {
						return
					}
				}
			}
		}
	}
	env := transfer.Env{Roots: s.work.roots, Store: s.Store, Owners: t.Owners}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = env.ClearDownload(ctx, req)
}
func (s *server) owners(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		site, a, err := s.lookup(ctx, id)
		if err != nil {
			return nil, err
		}
		if a == nil {
			return nil, jobs.Offline
		}
		out[id] = site.Base + "\x00" + site.Account
	}
	return out, nil
}
func (s *server) environment(ctx context.Context, owners map[string]string) (transfer.Env, context.Context, func(), error) {
	env := transfer.Env{Roots: s.work.roots, Clients: map[string]openlist.Client{}, Temp: s.work.temp, Store: s.Store, Owners: owners}
	linked, cancel := context.WithCancel(ctx)
	var unlink []func() bool
	done := func() {
		for _, f := range unlink {
			f()
		}
		cancel()
	}
	for id, identity := range owners {
		site, a, err := s.lookup(ctx, id)
		if err != nil || a == nil {
			done()
			return env, linked, done, jobs.Offline
		}
		if site.Base+"\x00"+site.Account != identity {
			done()
			return env, linked, done, os.ErrPermission
		}
		env.Clients[id] = a.client
		unlink = append(unlink, context.AfterFunc(a.ctx, cancel))
	}
	return env, linked, done, nil
}
