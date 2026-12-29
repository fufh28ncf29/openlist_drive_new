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
