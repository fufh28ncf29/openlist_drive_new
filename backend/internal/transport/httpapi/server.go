package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/cloudfiles"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
	"io"
	"mime"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/kernel"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

const maxBody = 1 << 20

type Root struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Writable bool   `json:"writable"`
}

type Config struct {
	DataDir               string
	RootPaths             map[string]string
	Host, Token, Instance string
	Origins               []string
	Roots                 []Root
	Store                 *store.Store
	Bus                   *events.Bus
	Health                func() kernel.Health
	LocalKernel           bool
	Suspended             func() bool
}

type server struct {
	player  playerState
	mountMu sync.Mutex
	started time.Time
	vault   credentials
	clock   scheduler
	Config
	work    workState
	remote  remoteState
	origins map[string]bool
	patchMu sync.Mutex
	idemMu  sync.Mutex
	cache   map[string]entry
}

type entry struct {
	hash   [32]byte
	expiry time.Time
	ticket events.Ticket
}

func New(c Config) (*server, error) {
	s := &server{started: time.Now(), Config: c, origins: make(map[string]bool), cache: make(map[string]entry)}
	s.remote.init()
	for _, origin := range c.Origins {
		s.origins[origin] = true
	}
	if s.Roots == nil {
		s.Roots = []Root{}
	}
	if err := s.startWorkers(); err != nil {
		return nil, err
	}
	s.restoreCredentials()
	s.restoreCloud()
	return s, nil
}

type response struct {
	http.ResponseWriter
	id string
}

func (w response) send(status int, key string, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"requestId": w.id, key: v})
}

func (w response) fail(status int, code string) {
	w.send(status, "error", map[string]any{"code": code, "message": http.StatusText(status), "retryable": status == 429 || status == 503})
}

var routes = map[string]string{
	"/v1/profile/export": "POST", "/v1/profile/preview": "POST", "/v1/profile/restore": "POST",
	"/v1/profile/undo": "POST", "/v1/profile/mounts": "POST", "/v1/profile/mount": "POST",
	"/v1/player": "GET, POST, DELETE", "/v1/status": "GET", "/v1/roots": "GET", "/v1/kernel": "GET",
	"/v1/settings": "GET, PATCH", "/v1/events/tickets": "POST", "/v1/events": "GET",
}

func allowed(methods, m string) bool {
	for _, v := range strings.Split(methods, ", ") {
		if v == m {
			return true
		}
	}
	return false
}

func (s *server) ServeHTTP(out http.ResponseWriter, r *http.Request) {
	w := response{out, events.ID()}
	h := out.Header()
	h.Set("X-Request-Id", w.id)
	h.Set("Cache-Control", "no-store")
	h.Set("Vary", "Origin")
	h.Set("X-Content-Type-Options", "nosniff")
	origin := r.Header.Get("Origin")
	if r.Host != s.Host || len(r.Header.Values("Origin")) > 1 || (len(r.Header.Values("Origin")) == 1 && !s.origins[origin]) {
		w.fail(403, "forbidden")
		return
	}
	if origin != "" {
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Expose-Headers", "ETag, X-Request-Id, Content-Range, Accept-Ranges, Content-Disposition")
	}
	path := r.URL.Path
	if strings.HasPrefix(path, "/stream/") {
		s.playStream(w, r)
		return
	}
	methods, ok := routes[path]
	route, id := remoteRoute(path)
	if route != "" {
		methods, ok = remoteMethods[route]
	}
	jobMethods := workMethods(path)
	if jobMethods != "" {
		methods, ok = jobMethods, true
	}
	if (route == "" && jobMethods == "" && r.URL.RawQuery != "") || r.URL.EscapedPath() != path || len(r.Header.Values("Cookie")) > 0 {
		w.fail(400, "invalid_request")
		return
	}
	if r.Method == "OPTIONS" && origin != "" {
		if !ok || !allowed(methods, r.Header.Get("Access-Control-Request-Method")) {
			w.fail(403, "forbidden")
			return
		}
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, If-Match, If-None-Match, Idempotency-Key, X-Chunk-SHA256, Cache-Control, Range")
		h.Set("Access-Control-Allow-Methods", methods)
		w.WriteHeader(204)
		return
	}
	ws := path == "/v1/events" && r.Method == "GET" && websocket.IsWebSocketUpgrade(r)
	if !ws && (len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Token)) != 1) {
		h.Set("WWW-Authenticate", "Bearer")
		w.fail(401, "unauthorized")
		return
	}
	if !ok {
		w.fail(404, "not_found")
		return
	}
	if !allowed(methods, r.Method) {
		h.Set("Allow", methods)
		w.fail(405, "method_not_allowed")
		return
	}
	if r.Method == "GET" && (r.ContentLength != 0 || len(r.TransferEncoding) > 0) {
		w.fail(400, "invalid_request")
		return
	}
	if s.Suspended != nil && s.Suspended() && path != "/v1/status" {
		w.fail(503, "not_ready")
		return
	}
	if jobMethods != "" {
		s.workRequest(w, r)
		return
	}
	if route != "" {
		s.serveRemote(w, r, route, id)
		return
	}
	switch path {
	case "/v1/profile/export", "/v1/profile/preview", "/v1/profile/restore", "/v1/profile/undo", "/v1/profile/mounts", "/v1/profile/mount":
		s.profile(w, r)
	case "/v1/player":
		s.play(w, r)
	case "/v1/events":
		nonce, err := base64.StdEncoding.DecodeString(r.Header.Get("Sec-WebSocket-Key"))
		if !ws || r.Header.Get("Sec-WebSocket-Version") != "13" || err != nil || len(nonce) != 16 {
			w.fail(400, "invalid_request")
			return
		}
		s.Bus.Upgrade(out, r)
	case "/v1/events/tickets":
		s.idempotent(w, r)
	case "/v1/status":
		caps := map[string]bool{"persistentCredentials": s.vault.provider != nil, "localKernel": s.LocalKernel, "nativePlayer": NativeLaunch != nil || mpvPath() != "", "systemSQLite": runtime.GOOS == "ios", "desktopMounts": runtime.GOOS != "ios" && runtime.GOOS != "android", "range": true, "rclone": false, "ffmpeg": false, "ffprobe": false, "trash": false, "versions": false, "webdav": true, "siteReadOnly": true, "openlistShares": true, "remoteLyrics": true, "bookSources": true, "nas": true}
		caps["cloudFiles"] = cloudfiles.Available()
		for _, t := range tools.List() {
			caps[t.Name] = t.Available
		}
		w.send(200, "data", map[string]any{"instanceId": s.Instance, "version": "0.1.0", "apiVersion": "v1", "ready": s.Suspended == nil || !s.Suspended(), "seq": s.Bus.Head(), "kernel": s.Health(), "capabilities": caps, "tools": tools.List()})
	case "/v1/kernel":
		w.send(200, "data", s.Health())
	case "/v1/roots":
		w.send(200, "data", s.Roots)
	case "/v1/settings":
		if r.Method == "PATCH" {
			s.ifMatch(w, r)
			return
		}
		v, err := s.Store.Settings(r.Context())
		if err != nil {
			w.fail(500, "internal")
			return
		}
		h.Set("ETag", strconv.Quote(v.Rev))
		w.send(200, "data", v)
	}
}

func read(w response, r *http.Request) ([]byte, bool) {
	limit := int64(maxBody)
	if strings.HasPrefix(r.URL.Path, "/v1/profile/") {
		limit = 17 << 20
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			w.fail(413, "too_large")
		} else {
			w.fail(400, "invalid_request")
		}
		return nil, false
	}
	if len(raw) > 0 {
		t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || t != "application/json" {
			w.fail(415, "unsupported_media")
			return nil, false
		}
	}
	return raw, true
}

// Replaying a previous grant never
// re-inserts its ticket into the bus, even if it has expired or been consumed.
func (s *server) idempotent(w response, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if len(r.Header.Values("Idempotency-Key")) != 1 || len(key) == 0 || len(key) > 256 {
		w.fail(400, "invalid_request")
		return
	}
	raw, ok := read(w, r)
	if !ok {
		return
	}
	origin := r.Header.Get("Origin")
	key = r.Method + "\x00" + r.URL.Path + "\x00" + origin + "\x00" + key
	hash := sha256.Sum256(raw)
	s.idemMu.Lock()
	now := time.Now()
	for k, e := range s.cache {
		if !now.Before(e.expiry) {
			delete(s.cache, k)
		}
	}
	if e, found := s.cache[key]; found {
		s.idemMu.Unlock()
		if e.hash != hash {
			w.fail(409, "conflict")
			return
		}
		w.send(201, "data", e.ticket)
		return
	}
	if len(raw) > 0 && wire.Object(raw, &struct{}{}) != nil {
		s.idemMu.Unlock()
		w.fail(400, "invalid_request")
		return
	}
	if len(s.cache) >= 65536 {
		s.idemMu.Unlock()
		w.fail(429, "rate_limited")
		return
	}
	t, err := s.Bus.Issue(origin)
	if err == nil {
		s.cache[key] = entry{hash, now.Add(24 * time.Hour), t}
	}
	s.idemMu.Unlock()
	if err != nil {
		w.fail(429, "rate_limited")
		return
	}
	w.send(201, "data", t)
}

type patch struct {
	Site     json.RawMessage `json:"defaultSiteId"`
	Parallel json.RawMessage `json:"parallel"`
	Cache    json.RawMessage `json:"cacheBytes"`
	Level    json.RawMessage `json:"logLevel"`
}

func (p patch) apply(v *store.Settings) bool {
	if p.Site == nil && p.Parallel == nil && p.Cache == nil && p.Level == nil {
		return false
	}
	if p.Site != nil && (json.Unmarshal(p.Site, &v.DefaultSiteID) != nil || v.DefaultSiteID != nil && strings.TrimSpace(*v.DefaultSiteID) == "") {
		return false
	}
	if p.Parallel != nil && (string(p.Parallel) == "null" || json.Unmarshal(p.Parallel, &v.Parallel) != nil || v.Parallel < 1 || v.Parallel > 128) {
		return false
	}
	if p.Cache != nil {
		if string(p.Cache) == "null" || json.Unmarshal(p.Cache, &v.CacheBytes) != nil {
			return false
		}
		if _, err := strconv.ParseUint(v.CacheBytes, 10, 64); err != nil {
			return false
		}
	}
	if p.Level != nil && (string(p.Level) == "null" || json.Unmarshal(p.Level, &v.LogLevel) != nil || !allowed("error, warn, info, debug", v.LogLevel)) {
		return false
	}
	return true
}

func (s *server) ifMatch(w response, r *http.Request) {
	if r.Header.Get("If-Match") == "" {
		w.fail(428, "precondition_required")
		return
	}
	raw, ok := read(w, r)
	if !ok {
		return
	}
	var p patch
	if wire.Object(raw, &p) != nil {
		w.fail(400, "invalid_request")
		return
	}
	// Order CAS and publish together, never hold the lock during network writes.
	s.patchMu.Lock()
	v, err := s.Store.Settings(r.Context())
	if err == nil {
		if len(r.Header.Values("If-Match")) != 1 || r.Header.Get("If-Match") != strconv.Quote(v.Rev) {
			err = store.ErrRevision
		} else if !p.apply(&v) {
			s.patchMu.Unlock()
			w.fail(422, "validation_failed")
			return
		} else {
			v, err = s.Store.Save(r.Context(), v)
			if err == nil {
				_ = s.Bus.Publish("settings.changed", w.id, map[string]string{"id": "settings", "op": "upsert", "rev": v.Rev})
			}
		}
	}
	s.patchMu.Unlock()
	if errors.Is(err, store.ErrRevision) {
		w.fail(412, "revision_mismatch")
		return
	}
	if err != nil {
		w.fail(500, "internal")
		return
	}
	w.Header().Set("ETag", strconv.Quote(v.Rev))
	w.send(200, "data", v)
}
