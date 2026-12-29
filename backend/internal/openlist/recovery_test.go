package openlist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestReadBackAfterFailedReplacement(t *testing.T) {
	for _, broken := range []bool{false, true} {
		var mu sync.Mutex
		count := 0
		old := BackupMount{Mount: "/demo", Driver: "WebDav", Addition: `{"address":"https://original.invalid"}`}
		current := old
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodPost {
				count++
				var update BackupMount
				if json.NewDecoder(r.Body).Decode(&update) != nil {
					t.Error("invalid body")
				}
				if count == 1 || !broken {
					current = update
				}
				// First response lost after persisting the change. A later
				// rollback may report success without restoring the old row.
				if count == 1 {
					w.WriteHeader(504)
					return
				}
				fmt.Fprint(w, `{"code":200}`)
				return
			}
			data := map[string]any{"id": 42, "mount_path": current.Mount, "driver": current.Driver, "remark": restoreMarker, "status": "work", "addition": current.Addition}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": data})
		}))
		client := Client{Base: up.URL}
		next := old
		next.Addition = `{"address":"https://replacement.invalid"}`
		_, err := client.ReplaceAddition(context.Background(), 42, next, nil)
		up.Close()
		want := ErrRestored
		if broken {
			want = ErrUnconfirmed
		}
		if !errors.Is(err, want) || count != 2 {
			t.Fatal("incorrect recovery classification", broken, err, count)
		}
	}
}

func TestIncompleteDirectoryPages(t *testing.T) {
	for _, mode := range []string{"overlap", "short", "timeout", "ok"} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q struct{ Page int }
			_ = json.NewDecoder(r.Body).Decode(&q)
			if q.Page == 32 && mode == "timeout" {
				w.WriteHeader(504)
				return
			}
			n := q.Page
			if q.Page == 32 && mode == "overlap" {
				n--
			}
			items := []map[string]any{{"name": fmt.Sprintf("file-%d", n)}}
			if q.Page == 32 && mode == "short" {
				items = nil
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"content": items, "total": 33}})
		}))
		items, err := (Client{Base: up.URL}).List(context.Background(), "/", true)
		up.Close()
		if mode == "ok" && (err != nil || len(items) != 33) || mode != "ok" && (err == nil || len(items) != 0) {
			t.Fatal(mode, len(items), err)
		}
	}
}

func TestRestoreRecoversPersistedRowWithoutDuplicate(t *testing.T) {
	var mu sync.Mutex
	creates := 0
	stored := false
	in := BackupMount{Mount: "/恢复盘", Driver: "WebDav", Addition: `{"address":"https://dav.example","password":"secret"}`}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/admin/storage/create":
			creates++
			// OpenList persists the storage row, then returns an error because driver Init failed (e.g. bad credentials).
			stored = true
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 500, "message": "failed init storage: 401 unauthorized"})
		case "/api/admin/storage/list":
			content := []map[string]any{}
			if stored {
				content = append(content, map[string]any{
					"id": 77, "mount_path": in.Mount, "driver": in.Driver,
					"remark": restoreMarker, "status": "failed init", "disabled": false,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"content": content, "total": len(content)}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()

	got, err := (Client{Base: up.URL}).Restore(context.Background(), in)
	if err != nil {
		t.Fatalf("expected persisted row recovery instead of blind retry error: %v", err)
	}
	if creates != 1 || got.ID != "77" || got.Mount != in.Mount || got.Status != "error" || !got.Restore {
		t.Fatalf("unexpected recovered storage: creates=%d got=%+v", creates, got)
	}
}

func TestCacheOnlyUpdatePreservesCredentials(t *testing.T) {
	const origAddition = `{"address":"https://dav.example","username":"alice","password":"original-secret"}`
	var savedAddition string
	var savedCache int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/admin/storage/get":
			add := origAddition
			cache := 30
			if savedAddition != "" {
				add = savedAddition
				cache = savedCache
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"id": 9, "mount_path": "/dav", "driver": "WebDav",
					"remark": restoreMarker, "status": "work", "disabled": false,
					"cache_expiration": cache, "addition": add,
				},
			})
		case "/api/admin/storage/update":
			var body struct {
				Addition        string `json:"addition"`
				CacheExpiration int    `json:"cache_expiration"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				w.WriteHeader(400)
				return
			}
			savedAddition = body.Addition
			savedCache = body.CacheExpiration
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200})
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()

	cache := 90
	// Caller attempts to pass different addition alongside cache-only update; ReplaceAddition must ignore addition and preserve original credentials.
	got, err := (Client{Base: up.URL}).ReplaceAddition(context.Background(), 9, BackupMount{
		Mount:    "/dav",
		Driver:   "WebDav",
		Addition: `{"address":"https://evil.invalid","password":"overwritten"}`,
	}, &cache)
	if err != nil {
		t.Fatalf("cache-only update failed: %v", err)
	}
	if savedCache != 90 || savedAddition != origAddition || got.Options["cacheMinutes"] != "90" {
		t.Fatalf("cache-only update corrupted credentials or cache: cache=%d addition=%s got=%+v", savedCache, savedAddition, got)
	}
}
