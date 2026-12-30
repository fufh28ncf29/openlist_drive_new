package index

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func TestRefreshBrowseStaleEmptyDirSyncAndNonEmptySWR(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "drive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var (
		mu      sync.Mutex
		remote  []map[string]any
		blockCh chan struct{}
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/fs/list" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		ch := blockCh
		mu.Unlock()
		if ch != nil {
			<-ch
		}
		mu.Lock()
		items := append([]map[string]any(nil), remote...)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 200,
			"data": map[string]any{
				"content": items,
				"total":   len(items),
			},
		})
	}))
	defer srv.Close()

	site, err := db.SaveSite(ctx, store.Site{ID: "local", Name: "local", Base: srv.URL}, false)
	if err != nil {
		t.Fatal(err)
	}
	client := openlist.Client{Base: srv.URL, Token: "tok"}
	cat := Catalog{FreshSince: time.Now().UTC(), DB: db, Key: []byte("k")}

	// 1. Initial visit caches an empty subdirectory (mirrors native/smoke.py boot #1).
	if err := cat.RefreshBrowse(ctx, ctx, site, client, "/本机文件", "r1", false); err != nil {
		t.Fatal(err)
	}
	page, err := cat.List(ctx, store.Query{Site: site.ID, Dir: "/本机文件", Limit: 50}, "")
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("expected empty initial dir, got %d err=%v", len(page.Items), err)
	}

	// 2. Simulate restart (FreshSince advances) after a new file appeared on disk.
	// Previously empty directories must refresh synchronously so new files appear immediately.
	mu.Lock()
	remote = []map[string]any{{"name": "probe.txt", "size": 5, "is_dir": false}}
	mu.Unlock()
	cat.FreshSince = time.Now().UTC().Add(time.Second)

	if err := cat.RefreshBrowse(ctx, ctx, site, client, "/本机文件", "r2", false); err != nil {
		t.Fatal(err)
	}
	page, err = cat.List(ctx, store.Query{Site: site.ID, Dir: "/本机文件", Limit: 50}, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Name != "probe.txt" {
		t.Fatalf("expected synchronous refresh to see probe.txt, got %+v err=%v", page.Items, err)
	}

	// 3. Simulate another restart on a now non-empty subdirectory with a slow upstream.
	// SWR should return the cached items immediately without blocking, then update asynchronously.
	release := make(chan struct{})
	mu.Lock()
	remote = []map[string]any{
		{"name": "probe.txt", "size": 5, "is_dir": false},
		{"name": "second.txt", "size": 6, "is_dir": false},
	}
	blockCh = release
	mu.Unlock()
	cat.FreshSince = time.Now().UTC().Add(2 * time.Second)

	bgCtx, bgCancel := context.WithCancel(ctx)
	defer bgCancel()
	reqCtx, reqCancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer reqCancel()
	if err := cat.RefreshBrowse(reqCtx, bgCtx, site, client, "/本机文件", "r3", false); err != nil {
		t.Fatalf("expected SWR immediate return on non-empty dir, got %v", err)
	}
	page, err = cat.List(ctx, store.Query{Site: site.ID, Dir: "/本机文件", Limit: 50}, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Name != "probe.txt" {
		t.Fatalf("expected cached probe.txt immediately under SWR, got %+v err=%v", page.Items, err)
	}

	close(release)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		page, err = cat.List(ctx, store.Query{Site: site.ID, Dir: "/本机文件", Limit: 50}, "")
		if err == nil && len(page.Items) == 2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected background SWR refresh to populate second.txt, got %+v", page.Items)
}
