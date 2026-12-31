//go:build !openlist_embedded

package runtime_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	rt "github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

type fixture struct {
	t                               *testing.T
	home, local, remote, base, site string
	app                             *rt.Runtime
}

func fixtureAt(t *testing.T, remote string) *fixture {
	return fixtureWithRenameFault(t, remote, "")
}
func fixtureWithRenameFault(t *testing.T, remote, reject string) *fixture {
	return fixtureWithHook(t, remote, reject, nil)
}

func fixtureWithHook(t *testing.T, remote, reject string, hook func(http.ResponseWriter, *http.Request) bool) *fixture {
	f := &fixture{t: t, home: t.TempDir(), local: t.TempDir(), remote: remote}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/small.jpg" && hook != nil && hook(w, r) {
			return
		}
		if r.Header.Get("Authorization") != "mock" {
			w.WriteHeader(403)
			return
		}
		if hook != nil && hook(w, r) {
			return
		}
		send := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": v}) }
		disk := func(p string) string { return filepath.Join(remote, strings.TrimLeft(p, "/")) }
		var in struct {
			Path, Name, Dir string
			Names           []string
		}
		if r.Method == "POST" {
			_ = json.NewDecoder(r.Body).Decode(&in)
		}
		switch r.URL.Path {
		case "/api/fs/add_offline_download":
			if in.Path != "/test" {
				w.WriteHeader(400)
				return
			}
			send(map[string]any{"tasks": []map[string]any{{"id": "local1"}}})
		case "/api/task/offline_download/info":
			if r.URL.Query().Get("tid") != "local1" {
				w.WriteHeader(404)
				return
			}
			send(map[string]any{"id": "local1", "state": 2, "progress": 100, "total_bytes": 120})
		case "/api/me":
			send(map[string]any{"id": 1, "username": "demo"})
		case "/api/fs/list":
			if in.Path == "/timeout-fixture" {
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
			list, err := os.ReadDir(disk(in.Path))
			if err != nil {
				w.WriteHeader(404)
				return
			}
			out := []any{}
			for _, v := range list {
				meta, err := v.Info()
				if err != nil {
					w.WriteHeader(500)
					return
				}
				out = append(out, map[string]any{"name": v.Name(), "is_dir": v.IsDir(), "size": meta.Size(), "modified": meta.ModTime().UTC()})
			}
			send(map[string]any{"content": out, "total": len(out)})
		case "/api/fs/get":
			send(map[string]string{"name": filepath.Base(in.Path)})
		case "/api/fs/mkdir":
			if os.MkdirAll(disk(in.Path), 0700) != nil {
				w.WriteHeader(500)
				return
			}
			send(nil)
		case "/api/fs/put":
			p, _ := url.PathUnescape(r.Header.Get("File-Path"))
			b, err := io.ReadAll(r.Body)
			if err != nil || os.WriteFile(disk(p), b, 0600) != nil {
				w.WriteHeader(500)
				return
			}
			send(nil)
		case "/api/fs/rename":
			if reject != "" && in.Path == reject {
				w.WriteHeader(500)
				return
			}
			if os.Rename(disk(in.Path), filepath.Join(filepath.Dir(disk(in.Path)), in.Name)) != nil {
				w.WriteHeader(500)
				return
			}
			send(nil)
		case "/api/fs/remove":
			if len(in.Names) != 1 || os.Remove(filepath.Join(disk(in.Dir), in.Names[0])) != nil {
				w.WriteHeader(500)
				return
			}
			send(nil)
		default:
			if strings.HasPrefix(r.URL.Path, "/p/") {
				http.ServeFile(w, r, disk(strings.TrimPrefix(r.URL.Path, "/p")))
				return
			}
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)
	f.base = up.URL
	config := fmt.Sprintf(`{"roots":[{"id":"r","label":"Home","writable":true}],"rootPaths":{"r":%q},"origins":["tauri://localhost"]}`, f.local)
	if err := os.WriteFile(filepath.Join(f.home, "runtime.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	f.restart()
	t.Cleanup(func() { f.app.Stop() })
	return f
}
func (f *fixture) restart() {
	if f.app != nil {
		if err := f.app.Stop(); err != nil {
			f.t.Fatal(err)
		}
	}
	r, err := rt.Start(f.home)
	if err != nil {
		f.t.Fatal(err)
	}
	f.app = r
	if f.site == "" {
		var v store.Site
		f.call("POST", "/sites", fmt.Sprintf(`{"kind":"remote","baseUrl":%q,"name":"remote"}`, f.base), 201, &v)
		f.site = v.ID
	}
	f.call("POST", "/sites/"+f.site+"/login", `{"token":"mock"}`, 200, nil)
}
func (f *fixture) call(method, path, body string, status int, out any) {
	f.t.Helper()
	q := req(f.app.Info, method, path, body)
	if method == "POST" {
		q.Header.Set("Idempotency-Key", fmt.Sprintf("test-%d", time.Now().UnixNano()))
	}
	if method == "PUT" {
		q.Header.Set("If-None-Match", "*")
	}
	raw, _ := check(f.t, q, status)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			f.t.Fatal(err)
		}
	}
}
func (f *fixture) wait(id string) jobs.Job {
	f.t.Helper()
	for i := 0; i < 400; i++ {
		var j jobs.Job
		f.call("GET", "/jobs/"+id, "", 200, &j)
		switch j.State {
		case "succeeded":
			return j
		case "partial", "failed", "cancelled":
			f.t.Fatalf("unexpected job state: %s %s %v", j.Kind, j.State, j.Problem)
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatal("job timeout")
	return jobs.Job{}
}
func (f *fixture) run(path, raw string) jobs.Job {
	f.t.Helper()
	var j jobs.Job
	f.call("POST", path, raw, 202, &j)
	return f.wait(j.ID)
}
func mustWrite(t *testing.T, dir, name, value string) {
	if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}
func mustRead(t *testing.T, dir, name, value string) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || !bytes.Equal(b, []byte(value)) {
		t.Fatalf("read %s: %q %v", name, b, err)
	}
}
func TestWork(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	p := func(name string) string { return fmt.Sprintf(`{"siteId":%q,"path":%q}`, f.site, name) }
	f.call("POST", "/directories", p("/dir"), 201, nil)
	var u transfer.Upload
	f.call("POST", "/uploads", fmt.Sprintf(`{"destination":%s,"size":"6","collision":"fail"}`, p("/dir/test.txt")), 201, &u)
	upload := "/uploads/" + u.ID
	chunk := func(off int, b string, code int) {
		q := req(f.app.Info, "PUT", fmt.Sprintf("%s/chunks/%d", upload, off), b)
		q.Header.Set("Content-Type", "application/octet-stream")
		q.Header.Set("X-Chunk-SHA256", fmt.Sprintf("%x", sha256.Sum256([]byte(b))))
		check(t, q, code)
	}
	chunk(0, "abc", 200)
	chunk(0, "abc", 200)
	chunk(0, "bad", 409)
	chunk(4, "x", 409)
	f.restart()
	chunk(3, "def", 200)
	j := f.run(upload+"/complete", fmt.Sprintf(`{"size":"6","checksum":"%x"}`, sha256.Sum256([]byte("abcdef"))))
	mustRead(t, f.remote, "dir/test.txt", "abcdef")
	f.restart()
	f.wait(j.ID)
	scan := fmt.Sprintf(`{"siteId":%q,"path":"/","recursive":true,"mode":"full"}`, f.site)
	submit := func(body string, status int) string {
		q := req(f.app.Info, "POST", "/index/scans", body)
		q.Header.Set("Idempotency-Key", "same-scan")
		raw, _ := check(t, q, status)
		var j jobs.Job
		_ = json.Unmarshal(raw, &j)
		return j.ID
	}
	id := submit(scan, 202)
	f.wait(id)
	if submit(scan, 202) != id {
		t.Fatal("duplicate job")
	}
	submit(scan+" ", 409)
	var result struct{ Items []store.File }
	f.call("GET", "/search?siteId="+f.site+"&path=/&q=test", "", 200, &result)
	if len(result.Items) != 1 {
		t.Fatal("missing nested entry")
	}
	file := result.Items[0]
	f.call("PUT", "/favorites/"+file.ID, "", 200, nil)
	move := fmt.Sprintf(`{"action":"rename","items":[{"source":{"id":%q,"rev":%q},"destination":%s}],"collision":"fail"}`, file.ID, file.Rev, p("/dir/new.txt"))
	f.run("/files/operations", move)
	var moved store.File
	f.call("GET", "/files/"+file.ID, "", 200, &moved)
	if moved.Name != "new.txt" || !moved.Favorite {
		t.Fatal("lost file identity or favorite after rename")
	}
	mustRead(t, f.remote, "dir/new.txt", "abcdef")
	download := fmt.Sprintf(`{"source":{"remote":%s},"destination":{"local":{"rootId":"r","relative":"test.txt"}},"collision":"fail","engine":"go"}`, p("/dir/new.txt"))
	f.run("/transfers", download)
	mustRead(t, f.local, "test.txt", "abcdef")
	f.call("POST", "/transfers", strings.Replace(download, "test.txt", "../escape", 1), 422, nil)
}

func TestDownloadFolder(t *testing.T) {
	remote := t.TempDir()
	if err := os.MkdirAll(filepath.Join(remote, "旅行", "片段", "空"), 0700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, remote, "旅行/片段/a.mp4", "video")
	mustWrite(t, remote, "旅行/片段/a.nfo", "metadata")
	f := fixtureAt(t, remote)
	var page struct{ Items []store.File }
	f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &page)
	if len(page.Items) != 1 {
		t.Fatal(page)
	}
	dir := page.Items[0]
	j := f.run("/folder-downloads", fmt.Sprintf(`{"fileId":%q,"rev":%q}`, dir.ID, dir.Rev))
	base := filepath.Join(f.home, "OpenList", "Files", "下载", filepath.Base(j.Folder), "片段")
	mustRead(t, base, "a.mp4", "video")
	mustRead(t, base, "a.nfo", "metadata")
	if st, err := os.Stat(filepath.Join(base, "空")); err != nil || !st.IsDir() {
		t.Fatal("missing empty folder", err)
	}
}
