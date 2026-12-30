package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/index"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

var remoteMethods = map[string]string{
	"shares": "GET, POST", "share": "DELETE",
	"restore": "POST", "drivers": "GET", "offline-tools": "GET", "archive-extensions": "GET", "storages": "GET, POST", "storages-reload": "POST", "storage": "GET, PUT, DELETE",
	"users": "GET, POST", "user": "GET, PUT, DELETE",
	"metas": "GET, POST", "meta": "GET, PUT, DELETE",
	"site-settings": "GET, PUT", "index": "GET, POST",
	"sites": "GET, POST", "site": "GET, PATCH, DELETE", "login": "POST", "logout": "POST", "me": "GET",
	"files": "GET", "file": "GET", "content": "GET", "search": "GET", "status": "GET", "resolve": "GET", "capacity": "GET",
}

func remoteRoute(path string) (string, string) {
	parts := strings.Split(strings.TrimPrefix(path, "/v1/"), "/")
	if !strings.HasPrefix(path, "/v1/") {
		return "", ""
	}
	if len(parts) == 1 && (parts[0] == "sites" || parts[0] == "files" || parts[0] == "search") {
		return parts[0], ""
	}
	if path == "/v1/search/resolve" {
		return "resolve", ""
	}
	if path == "/v1/capacity" {
		return "capacity", ""
	}
	if path == "/v1/index/status" {
		return "status", ""
	}
	if len(parts) < 2 || parts[1] == "" {
		return "", ""
	}
	switch parts[0] {
	case "sites":
		if len(parts) == 2 {
			return "site", parts[1]
		}
		if len(parts) == 3 && allowed("login, logout, me, shares, drivers, offline-tools, archive-extensions, storages, restore, users, metas, site-settings, index", parts[2]) {
			return parts[2], parts[1]
		}
		if len(parts) == 4 && parts[3] != "" {
			switch parts[2] {
			case "shares":
				return "share", parts[1]
			case "storages":
				if parts[3] == "reload" {
					return "storages-reload", parts[1]
				}
				return "storage", parts[1]
			case "users":
				return "user", parts[1]
			case "metas":
				return "meta", parts[1]
			}
		}
	case "files":
		if len(parts) == 2 {
			return "file", parts[1]
		}
		if len(parts) == 3 && parts[2] == "content" {
			return "content", parts[1]
		}
	}
	return "", ""
}

type session struct {
	client openlist.Client
	ctx    context.Context
	cancel context.CancelFunc
}
type remoteState struct {
	mu       sync.Mutex
	sessions map[string]*session
	posts    map[string]*post
}

func (s *remoteState) init() {
	s.sessions = make(map[string]*session)
	s.posts = make(map[string]*post)
}

type post struct {
	hash     [32]byte
	deadline time.Time
	done     chan struct{}
	status   int
	data     any
}

func (s *server) serveRemote(w response, r *http.Request, route, id string) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		w.fail(400, "invalid_request")
		return
	}
	if allowed("files, search, file, content, status, resolve, capacity", route) {
		s.browse(w, r, params, route, id)
		return
	}
	if len(params) > 0 && !(route == "shares" && r.Method == "GET" && queryOK(params, "page")) && !(allowed("storages, users, metas", route) && r.Method == "GET" && queryOK(params, "limit, cursor")) {
		w.fail(400, "invalid_request")
		return
	}
	raw, ok := read(w, r)
	if !ok {
		return
	}
	if r.Method == "POST" {
		key := r.Header.Get("Idempotency-Key")
		if len(r.Header.Values("Idempotency-Key")) != 1 || len(key) == 0 || len(key) > 256 {
			w.fail(400, "invalid_request")
			return
		}
		key = r.URL.Path + "\x00" + r.Header.Get("Origin") + "\x00" + key
		hash := sha256.Sum256(raw)
		state := &s.remote
		state.mu.Lock()
		now := time.Now()
		for k, v := range state.posts {
			if now.After(v.deadline) {
				delete(state.posts, k)
			}
		}
		if p := state.posts[key]; p != nil {
			state.mu.Unlock()
			if p.hash != hash {
				w.fail(409, "conflict")
				return
			}
			select {
			case <-p.done:
				if p.status == 0 {
					w.fail(409, "duplicate_pending")
					return
				}
				sendSite(w, p.status, p.data)
			case <-r.Context().Done():
			}
			return
		}
		if len(state.posts) >= 4096 {
			state.mu.Unlock()
			w.fail(429, "rate_limited")
			return
		}
		p := &post{hash: hash, deadline: now.Add(24 * time.Hour), done: make(chan struct{})}
		state.posts[key] = p
		state.mu.Unlock()
		defer func() {
			state.mu.Lock()
			if p.status == 0 {
				delete(state.posts, key)
			}
			close(p.done)
			state.mu.Unlock()
		}()
		p.status, p.data = s.siteRequest(w, r, route, id, raw)
		if p.status != 0 {
			sendSite(w, p.status, p.data)
		}
		return
	}
	status, data := s.siteRequest(w, r, route, id, raw)
	if status != 0 {
		sendSite(w, status, data)
	}
}

func sendSite(w response, status int, v any) {
	switch item := v.(type) {
	case openlist.Storage:
		w.Header().Set("ETag", strconv.Quote(item.Rev))
	case openlist.AdminUser:
		w.Header().Set("ETag", strconv.Quote(item.Rev))
	case openlist.AdminMeta:
		w.Header().Set("ETag", strconv.Quote(item.Rev))
	case openlist.SiteSettingsSnapshot:
		w.Header().Set("ETag", strconv.Quote(item.Rev))
	case store.Site:
		w.Header().Set("ETag", strconv.Quote(item.Rev))
	}
	w.send(status, "data", v)
}

func remoteError(w response, err error) {
	switch {
	case errors.Is(err, store.ErrDuplicate):
		w.fail(409, "conflict")
	case errors.Is(err, store.ErrRevision):
		w.fail(412, "revision_mismatch")
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, openlist.ErrNotFound):
		w.fail(404, "not_found")
	case errors.Is(err, openlist.ErrAuth):
		w.fail(403, "forbidden")
	case errors.Is(err, openlist.ErrUpstream):
		w.fail(502, "upstream_failed")
	case errors.Is(err, openlist.ErrUnsupported):
		w.fail(422, "capability_unavailable")
	case errors.Is(err, openlist.ErrRange):
		w.fail(416, "invalid_range")
	case errors.Is(err, index.ErrCursor):
		w.fail(410, "cursor_expired")
	default:
		w.fail(500, "internal")
	}
}

func (s *server) lookup(ctx context.Context, id string) (store.Site, *session, error) {
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	sites, err := s.Store.Sites(ctx)
	if err != nil {
		return store.Site{}, nil, err
	}
	for _, v := range sites {
		if v.ID == id {
			a := s.remote.sessions[id]
			v.Online = a != nil
			v.Authenticated = a != nil
			return v, a, nil
		}
	}
	return store.Site{}, nil, sql.ErrNoRows
}

func validLocks(value string) bool {
	if value == "" {
		return true
	}
	if len(value) > 8192 || strings.Contains(value, "\r") {
		return false
	}
	for _, dir := range strings.Split(value, "\n") {
		if !files.Path(dir) || dir == "" {
			return false
		}
	}
	return true
}

func (s *server) siteRequest(w response, r *http.Request, route, id string, raw []byte) (int, any) {
	ctx := r.Context()
	state := &s.remote
	if route == "sites" && r.Method == "GET" {
		state.mu.Lock()
		list, err := s.Store.Sites(ctx)
		for i, v := range list {
			list[i].Authenticated = state.sessions[v.ID] != nil
			list[i].Online = list[i].Authenticated
		}
		state.mu.Unlock()
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		return 200, list
	}
	var v store.Site
	var current *session
	var err error
	if id != "" {
		v, current, err = s.lookup(ctx, id)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
	}
	if route == "shares" || route == "share" {
		return s.shares(w, r, v, current, raw)
	}
	if allowed("storage, storages, storages-reload, drivers, offline-tools, archive-extensions, restore, users, user, metas, meta, site-settings, index", route) {
		if v.Kind == "webdav" {
			w.fail(422, "capability_unavailable")
			return 0, nil
		}
		if v.Locked != "" && r.Method != "GET" {
			w.fail(403, "forbidden")
			return 0, nil
		}
	}
	if allowed("storage, storages, storages-reload, drivers, offline-tools, archive-extensions, restore", route) {
		return s.mounts(w, r, route, id, v, current, raw)
	}
	if allowed("users, user, metas, meta, site-settings, index", route) {
		return s.adminRequest(w, r, route, id, v, current, raw)
	}
	if id == "local" && r.Method != "GET" && !(route == "site" && r.Method == "PATCH") {
		w.fail(403, "forbidden")
		return 0, nil
	}
	previousLocks := v.Locked
	status := 200
	var responseData any
	var login *openlist.Client
	revoke := false
	remove := r.Method == "DELETE"
	switch route {
	case "sites":
		var in struct {
			Name   string `json:"name"`
			Kind   string `json:"kind"`
			Base   string `json:"baseUrl"`
			Locked string `json:"readOnlyPaths"`
		}
		if wire.Object(raw, &in) != nil {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		if in.Kind == "embedded" {
			if site, a, err := s.lookup(ctx, "local"); err == nil && a != nil {
				return 200, site
			}
			w.fail(422, "capability_unavailable")
			return 0, nil
		}
		if in.Kind != "remote" && in.Kind != "webdav" {
			w.fail(422, "validation_failed")
			return 0, nil
		}
		v = store.Site{ID: events.ID(), Name: in.Name, Kind: in.Kind, Base: in.Base, Locked: in.Locked}
		status = 201
	case "site":
		if r.Method == "GET" {
			return 200, v
		}
		if r.Header.Get("If-Match") == "" {
			w.fail(428, "precondition_required")
			return 0, nil
		}
		if len(r.Header.Values("If-Match")) != 1 || r.Header.Get("If-Match") != strconv.Quote(v.Rev) {
			w.fail(412, "revision_mismatch")
			return 0, nil
		}
		if remove {
			if len(raw) > 0 {
				w.fail(400, "invalid_request")
				return 0, nil
			}
			responseData = map[string]bool{"ok": true}
			revoke = true
		} else {
			var in struct {
				Locked *string         `json:"readOnlyPaths"`
				Name   json.RawMessage `json:"name"`
				Base   json.RawMessage `json:"baseUrl"`
			}
			if wire.Object(raw, &in) != nil || (in.Name == nil && in.Base == nil && in.Locked == nil) || id == "local" && (in.Base != nil || in.Name != nil) {
				w.fail(400, "invalid_request")
				return 0, nil
			}
			if in.Locked != nil {
				v.Locked = *in.Locked
			}
			if in.Name != nil && (string(in.Name) == "null" || json.Unmarshal(in.Name, &v.Name) != nil) {
				w.fail(422, "validation_failed")
				return 0, nil
			}
			if in.Base != nil {
				old := v.Base
				if string(in.Base) == "null" || json.Unmarshal(in.Base, &v.Base) != nil {
					w.fail(422, "validation_failed")
					return 0, nil
				}
				if v.Base != old {
					revoke = true
					v.Account = ""
				}
			}
		}
	case "login":
		var in openlist.Login
		if wire.Object(raw, &in) != nil {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		if (in.Token == "" && (in.Username == "" || in.Password == "")) || (in.Token != "" && (in.Username != "" || in.Password != "" || in.OTP != "")) {
			w.fail(422, "validation_failed")
			return 0, nil
		}
		client, account, err := (openlist.Client{Base: v.Base, DAV: v.Kind == "webdav", Locked: v.Locked}).Authenticate(ctx, in)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		v.Account = account.ID
		login = &client
		revoke = true
		responseData = account
	case "logout":
		if len(raw) > 0 && wire.Object(raw, &struct{}{}) != nil {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		revoke = true
		responseData = map[string]bool{"ok": true}
	case "me":
		if current == nil {
			w.fail(403, "forbidden")
			return 0, nil
		}
		account, err := current.client.Me(ctx)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		if current.ctx.Err() != nil || account.ID != v.Account {
			w.fail(403, "forbidden")
			return 0, nil
		}
		return 200, account
	}
	if id == "local" {
		v.Base = "embedded://local"
	} else {
		v.Base, err = openlist.Base(v.Base)
	}
	v.Name = strings.TrimSpace(v.Name)
	if err != nil || v.Name == "" || len(v.Name) > 256 || !validLocks(v.Locked) {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	var secret [][]byte
	if revoke {
		var enc []byte
		if login != nil && s.vault.provider != nil {
			enc, err = s.vault.provider.Seal(scope(v), []byte(login.Token))
			if err != nil {
				enc = nil
			}
		}
		secret = append(secret, enc)
	}
	v, err = s.Store.SaveSite(ctx, v, remove, secret...)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	if id == "local" {
		v.Base = ""
	}
	if !revoke && previousLocks != v.Locked && current != nil {
		client := current.client
		client.Locked = v.Locked
		login = &client
		revoke = true
	}
	if revoke {
		if a := state.sessions[v.ID]; a != nil {
			a.cancel()
			delete(state.sessions, v.ID)
		}
	}
	if login != nil {
		live, cancel := context.WithCancel(context.Background())
		state.sessions[v.ID] = &session{*login, live, cancel}
	}
	v.Online = state.sessions[v.ID] != nil
	v.Authenticated = v.Online
	op := "upsert"
	if remove {
		op = "delete"
	}
	_ = s.Bus.Publish("site.changed", w.id, map[string]string{"id": v.ID, "op": op, "rev": v.Rev})
	if responseData != nil {
		return status, responseData
	}
	return status, v
}

func (s *server) AttachLocal(ctx context.Context, base, token string) error {
	c := openlist.Client{Base: base, Token: token}
	me, err := c.Me(ctx)
	if err != nil {
		return err
	}
	v, _, err := s.lookup(ctx, "local")
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	c.Locked = v.Locked
	v.ID = "local"
	v.Base = "embedded://local"
	v.Name = "OpenList"
	v.Account = me.ID
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	v, err = s.Store.SaveSite(ctx, v, false)
	if err != nil {
		return err
	}
	live, cancel := context.WithCancel(ctx)
	s.remote.sessions["local"] = &session{c, live, cancel}
	_ = s.Bus.Publish("site.changed", "", map[string]string{"id": "local", "rev": v.Rev, "op": "upsert"})
	s.work.engine.Wake()
	return nil
}
