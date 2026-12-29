//go:build !openlist_embedded

package runtime_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/music"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	syncer "github.com/fufh28ncf29/openlist_drive_new/backend/internal/sync"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

func TestSyncPreviewConflictAndDeletion(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	mustWrite(t, f.local, "a.txt", "first")
	mustWrite(t, f.remote, "b.txt", "second")
	mustWrite(t, f.local, "skip.tmp", "excluded")
	var rule syncer.Rule
	input := fmt.Sprintf(`{"name":"both","local":{"rootId":"r","relative":"."},"remote":{"siteId":%q,"path":"/"},"direction":"both","ignore":["*.tmp"],"deletePolicy":"trash","conflict":"ask","intervalSec":0,"enabled":true}`, f.site)
	f.call("POST", "/sync/rules", input, 201, &rule)
	runs := "/sync/rules/" + rule.ID + "/runs"
	job := f.run(runs, `{"dryRun":true}`)
	var preview struct{ Items []jobs.Result }
	f.call("GET", "/jobs/"+job.ID+"/results", "", 200, &preview)
	if len(preview.Items) != 2 {
		t.Fatalf("missing preview: %v", preview.Items)
	}
	if _, err := os.Stat(filepath.Join(f.remote, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote remote")
	}
	f.run(runs, `{"dryRun":false}`)
	mustRead(t, f.remote, "a.txt", "first")
	mustRead(t, f.local, "b.txt", "second")
	if _, err := os.Stat(filepath.Join(f.remote, "skip.tmp")); !os.IsNotExist(err) {
		t.Fatal("ignore failed")
	}
	f.restart()
	mustWrite(t, f.local, "a.txt", "local revision")
	mustWrite(t, f.remote, "a.txt", "remote revision")
	f.run(runs, `{"dryRun":false}`)
	var conflicts struct{ Items []syncer.Conflict }
	f.call("GET", "/sync/conflicts?ruleId="+rule.ID, "", 200, &conflicts)
	if len(conflicts.Items) != 1 {
		t.Fatalf("expected one conflict, got %v", conflicts)
	}
	c := conflicts.Items[0]
	endpoint := "/sync/conflicts/" + c.ID + "/resolve"
	f.call("POST", endpoint, `{"choice":"local","rev":"old"}`, 412, nil)
	f.run(endpoint, fmt.Sprintf(`{"choice":"keepBoth","rev":%q}`, c.Rev))
	mustRead(t, f.local, "a.txt", "remote revision")
	copies, _ := filepath.Glob(filepath.Join(f.local, "*.conflict-*"))
	if len(copies) != 1 {
		t.Fatal("lost conflict copy")
	}
	mustRead(t, f.local, filepath.Base(copies[0]), "local revision")
	mustRead(t, f.remote, filepath.Base(copies[0]), "local revision")
	if err := os.Remove(filepath.Join(f.remote, "b.txt")); err != nil {
		t.Fatal(err)
	}
	f.run(runs, `{"dryRun":false}`)
	trash, _ := filepath.Glob(filepath.Join(f.local, ".drive-trash", "*", "b.txt"))
	if len(trash) != 1 {
		t.Fatal("missing recoverable copy")
	}
	mustRead(t, filepath.Dir(trash[0]), "b.txt", "second")
	f.call("GET", "/sync/conflicts", "", 200, &conflicts)
	if len(conflicts.Items) != 0 {
		t.Fatal("conflict remained")
	}
}
func TestScheduledUpload(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	mustWrite(t, f.local, "scheduled.txt", "on timer")
	input := fmt.Sprintf(`{"name":"timer","local":{"rootId":"r","relative":"."},"remote":{"siteId":%q,"path":"/"},"direction":"upload","ignore":[],"deletePolicy":"never","conflict":"ask","intervalSec":1,"enabled":true}`, f.site)
	f.call("POST", "/sync/rules", input, 201, nil)
	for i := 0; i < 80; i++ {
		if data, err := os.ReadFile(filepath.Join(f.remote, "scheduled.txt")); err == nil && string(data) == "on timer" {
			return
		}
		time.Sleep(75 * time.Millisecond)
	}
	t.Fatal("enabled rule never ran")
}
func TestTwoDeviceReplication(t *testing.T) {
	cloud := t.TempDir()
	if err := os.Mkdir(filepath.Join(cloud, "meta"), 0700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, cloud, "book.txt", "favorite")
	a, b := fixtureAt(t, cloud), fixtureAt(t, cloud)
	config := func(f *fixture, id string) string {
		input := fmt.Sprintf(`{"enabled":true,"deviceId":%q,"root":{"siteId":%q,"path":"/meta"},"scopes":["preferences","favorites","progress","tags"]}`, id, f.site)
		f.call("PUT", "/sync/metadata", input, 200, nil)
		var list struct{ Items []store.File }
		f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &list)
		for _, item := range list.Items {
			if item.Name == "book.txt" {
				return item.ID
			}
		}
		t.Fatal("no book")
		return ""
	}
	fileA := config(a, "alpha")
	fileB := config(b, "beta")
	var prefs store.Settings
	a.call("GET", "/settings", "", 200, &prefs)
	change := req(a.app.Info, "PATCH", "/settings", `{"parallel":11,"defaultSiteId":"local-only"}`)
	change.Header.Set("If-Match", strconv.Quote(prefs.Rev))
	check(t, change, 200)
	a.call("PUT", "/favorites/"+fileA, "", 200, nil)
	for path, body := range map[string]string{"progress": `{"positionMs":4200,"completed":false}`, "tags": `{"values":["example"]}`} {
		update := req(a.app.Info, "PUT", "/media/"+fileA+"/"+path, body)
		update.Header.Set("If-None-Match", "*")
		check(t, update, 200)
	}
	replicate := func(f *fixture) { f.run("/sync/metadata/runs", "") }
	replicate(a)
	replicate(b)
	replicate(b)
	b.call("GET", "/settings", "", 200, &prefs)
	if prefs.Parallel != 11 || prefs.DefaultSiteID != nil || prefs.Rev != "2" {
		t.Fatalf("duplicate or leaked preferences: %+v", prefs)
	}
	var peers []store.Peer
	b.call("GET", "/sync/peers", "", 200, &peers)
	if len(peers) != 1 || peers[0].Through != "4" {
		t.Fatalf("bad peer cursor: %+v", peers)
	}
	var progress struct {
		Position int `json:"positionMs"`
	}
	var detail struct {
		Tags struct{ Values []string }
	}
	b.call("GET", "/media/"+fileB+"/progress", "", 200, &progress)
	b.call("GET", "/media/"+fileB, "", 200, &detail)
	if progress.Position != 4200 || len(detail.Tags.Values) != 1 || detail.Tags.Values[0] != "example" {
		t.Fatal("metadata not visible", progress, detail)
	}
	var item store.File
	b.call("GET", "/files/"+fileB, "", 200, &item)
	if !item.Favorite {
		t.Fatal("favorite not replicated")
	}
	b.call("DELETE", "/favorites/"+fileB, "", 200, nil)
	replicate(b)
	replicate(a)
	a.call("GET", "/files/"+fileA, "", 200, &item)
	if item.Favorite {
		t.Fatal("tombstone not applied")
	}
	objects, err := os.ReadDir(filepath.Join(cloud, "meta"))
	if err != nil || len(objects) != 5 {
		t.Fatal("echo or missing delta", err, len(objects))
	}
}

func TestCrossRestartTransferResumeAndCancel(t *testing.T) {
	prevStep := transfer.DownloadCheckpointBytes
	transfer.DownloadCheckpointBytes = 1024
	defer func() { transfer.DownloadCheckpointBytes = prevStep }()

	payload := bytes.Repeat([]byte("resume-payload!!"), 1536) // 24 KiB
	sum := sha256.Sum256(payload)

	var mu sync.Mutex
	dropAfter := int64(4096)
	var ranges []string

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "mock" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"id": 1, "username": "demo"}})
		case "/api/fs/get":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"name": "big.bin", "size": len(payload), "is_dir": false}})
		case "/p/big.bin":
			rng := r.Header.Get("Range")
			mu.Lock()
			cut := dropAfter
			ranges = append(ranges, rng)
			mu.Unlock()
			var start int64
			if rng != "" {
				n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-"), 10, 64)
				if err != nil || n < 0 || n >= int64(len(payload)) {
					w.WriteHeader(416)
					return
				}
				start = n
				w.Header().Set("ETag", `"big-v1"`)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)-int(start)))
				w.WriteHeader(206)
			} else {
				w.Header().Set("ETag", `"big-v1"`)
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
				w.WriteHeader(200)
			}
			rem := payload[start:]
			if cut > 0 && int64(len(rem)) > cut {
				if hj, ok := w.(http.Hijacker); ok {
					_, _ = w.Write(rem[:cut])
					if fl, ok := w.(http.Flusher); ok {
						fl.Flush()
					}
					if conn, _, err := hj.Hijack(); err == nil {
						_ = conn.Close()
					}
					return
				}
				_, _ = w.Write(rem[:cut])
				return
			}
			_, _ = w.Write(rem)
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()

	f := &fixture{t: t, home: t.TempDir(), local: t.TempDir(), remote: t.TempDir(), base: up.URL}
	cfg := fmt.Sprintf(`{"roots":[{"id":"r","label":"Home","writable":true}],"rootPaths":{"r":%q},"origins":["tauri://localhost"]}`, f.local)
	if err := os.WriteFile(filepath.Join(f.home, "runtime.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	f.restart()
	t.Cleanup(func() { f.app.Stop() })

	// 1. Download fails mid-stream, leaving verified .part + SQLite checkpoint.
	body := fmt.Sprintf(`{"source":{"remote":{"siteId":%q,"path":"/big.bin"}},"destination":{"local":{"rootId":"r","relative":"big.bin"}},"collision":"fail","engine":"go","checksum":%q}`, f.site, hex.EncodeToString(sum[:]))
	var first jobs.Job
	f.call("POST", "/transfers", body, 202, &first)
	for i := 0; i < 400; i++ {
		f.call("GET", "/jobs/"+first.ID, "", 200, &first)
		if first.State == "failed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if first.State != "failed" {
		t.Fatalf("expected interrupted transfer to fail, got %s", first.State)
	}
	parts, _ := filepath.Glob(filepath.Join(f.local, ".drive-dl-*.part"))
	if len(parts) != 1 {
		t.Fatalf("expected persisted .part file across failure, got %v", parts)
	}

	// 2. Full runtime restart -> retry child job resumes via Range instead of byte 0.
	f.restart()
	mu.Lock()
	dropAfter = 0
	ranges = nil
	mu.Unlock()
	var child jobs.Job
	f.call("POST", "/jobs/"+first.ID+"/actions", fmt.Sprintf(`{"action":"retry","rev":%q}`, first.Rev), 200, &child)
	f.wait(child.ID)
	mu.Lock()
	gotRanges := append([]string(nil), ranges...)
	mu.Unlock()
	if len(gotRanges) != 1 || !strings.HasPrefix(gotRanges[0], "bytes=") {
		t.Fatalf("expected cross-restart resumed Range request, got %v", gotRanges)
	}
	got, err := os.ReadFile(filepath.Join(f.local, "big.bin"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("resumed file mismatch: %v len=%d", err, len(got))
	}
	if left, _ := filepath.Glob(filepath.Join(f.local, ".drive-dl-*.part")); len(left) != 0 {
		t.Fatalf("staging .part leaked after resume success: %v", left)
	}

	// 3. Cancel cleans up staged .part and checkpoint.
	mu.Lock()
	dropAfter = 4096
	mu.Unlock()
	cancelBody := fmt.Sprintf(`{"source":{"remote":{"siteId":%q,"path":"/big.bin"}},"destination":{"local":{"rootId":"r","relative":"cancelled.bin"}},"collision":"fail","engine":"go"}`, f.site)
	var j jobs.Job
	f.call("POST", "/transfers", cancelBody, 202, &j)
	for i := 0; i < 400; i++ {
		f.call("GET", "/jobs/"+j.ID, "", 200, &j)
		if j.State == "failed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if left, _ := filepath.Glob(filepath.Join(f.local, ".drive-dl-*.part")); len(left) != 1 {
		t.Fatalf("expected .part before retry+cancel: %v", left)
	}
	// Pause a fresh retry (or queue+cancel while paused) to exercise cancel cleanup.
	f.call("POST", "/sites/"+f.site+"/logout", "", 200, nil)
	var waiting jobs.Job
	f.call("POST", "/jobs/"+j.ID+"/actions", fmt.Sprintf(`{"action":"retry","rev":%q}`, j.Rev), 200, &waiting)
	for i := 0; i < 400; i++ {
		f.call("GET", "/jobs/"+waiting.ID, "", 200, &waiting)
		if waiting.State == "waiting" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if waiting.State != "waiting" {
		t.Fatalf("expected waiting job while offline, got %s", waiting.State)
	}
	f.call("POST", "/jobs/"+waiting.ID+"/actions", fmt.Sprintf(`{"action":"cancel","rev":%q}`, waiting.Rev), 200, &waiting)
	if waiting.State != "cancelled" {
		t.Fatalf("expected cancelled state, got %s", waiting.State)
	}
	if left, _ := filepath.Glob(filepath.Join(f.local, ".drive-dl-*.part")); len(left) != 0 {
		t.Fatalf("cancel did not clean up .part: %v", left)
	}
}

func TestUploadPowerLossRecoveryHTTP(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	p := func(name string) string { return fmt.Sprintf(`{"siteId":%q,"path":%q}`, f.site, name) }
	chunk := func(uploadID string, off int, data string, code int) {
		t.Helper()
		q := req(f.app.Info, "PUT", fmt.Sprintf("/uploads/%s/chunks/%d", uploadID, off), data)
		q.Header.Set("Content-Type", "application/octet-stream")
		q.Header.Set("X-Chunk-SHA256", fmt.Sprintf("%x", sha256.Sum256([]byte(data))))
		check(t, q, code)
	}

	// 1. Torn uncommitted suffix after power loss is safely truncated on restart.
	var u1 transfer.Upload
	f.call("POST", "/uploads", fmt.Sprintf(`{"destination":%s,"size":"9","collision":"fail"}`, p("/torn.bin")), 201, &u1)
	chunk(u1.ID, 0, "abc", 200)
	chunk(u1.ID, 3, "def", 200)
	stage1 := filepath.Join(f.home, "staging", "upload-"+u1.ID)
	sf, err := os.OpenFile(stage1, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sf.Write([]byte("UNCOMMITTED-TAIL")); err != nil {
		t.Fatal(err)
	}
	_ = sf.Close()
	f.restart()
	var probe transfer.Upload
	f.call("GET", "/uploads/"+u1.ID, "", 200, &probe)
	if probe.Offset != "6" {
		t.Fatalf("expected offset 6 after torn tail, got %+v", probe)
	}
	chunk(u1.ID, 6, "ghi", 200)
	f.run("/uploads/"+u1.ID+"/complete", fmt.Sprintf(`{"size":"9","checksum":"%x"}`, sha256.Sum256([]byte("abcdefghi"))))
	mustRead(t, f.remote, "torn.bin", "abcdefghi")

	// 2. Corrupted acknowledged chunk on disk after power loss is rejected on resume GET, PUT and complete.
	var u2 transfer.Upload
	f.call("POST", "/uploads", fmt.Sprintf(`{"destination":%s,"size":"6","collision":"fail"}`, p("/corrupt.bin")), 201, &u2)
	chunk(u2.ID, 0, "abc", 200)
	stage2 := filepath.Join(f.home, "staging", "upload-"+u2.ID)
	if err = os.WriteFile(stage2, []byte("Xbc"), 0600); err != nil {
		t.Fatal(err)
	}
	f.restart()
	f.call("GET", "/uploads/"+u2.ID, "", 409, nil)
	chunk(u2.ID, 3, "def", 409)

	// 3. Corruption introduced after all chunks are uploaded is rejected before sealing /complete.
	var u3 transfer.Upload
	f.call("POST", "/uploads", fmt.Sprintf(`{"destination":%s,"size":"6","collision":"fail"}`, p("/corrupt-complete.bin")), 201, &u3)
	chunk(u3.ID, 0, "abc", 200)
	chunk(u3.ID, 3, "def", 200)
	stage3 := filepath.Join(f.home, "staging", "upload-"+u3.ID)
	if err = os.WriteFile(stage3, []byte("abXdef"), 0600); err != nil {
		t.Fatal(err)
	}
	f.call("POST", "/uploads/"+u3.ID+"/complete", `{"size":"6"}`, 409, nil)
}

func TestFullScopeOfflineConcurrentReplication(t *testing.T) {
	cloud := t.TempDir()
	if err := os.Mkdir(filepath.Join(cloud, "meta"), 0700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, cloud, "song.mp3", "ID3-sample-audio")
	mustWrite(t, cloud, "movie.mp4", "ftyp-sample-video")
	mustWrite(t, cloud, "photo.txt", "favorite-target")
	writeSampleEPUB(t, cloud, "book.epub", `<html><head><title>第二章</title></head><body><h2>第二章 湖畔</h2><p id="intro">山谷里的风吹过湖面，夜色渐浓。</p></body></html>`)

	a, b := fixtureAt(t, cloud), fixtureAt(t, cloud)
	allScopes := `["favorites","preferences","tags","progress","playlists","watched","highlights"]`

	type deviceIDs struct {
		song, movie, book, photo string
		metaRev                  string
	}
	setup := func(f *fixture, dev string) deviceIDs {
		t.Helper()
		var rep store.Replica
		f.call("PUT", "/sync/metadata", fmt.Sprintf(`{"enabled":true,"deviceId":%q,"root":{"siteId":%q,"path":"/meta"},"scopes":%s}`, dev, f.site, allScopes), 200, &rep)
		for _, kind := range []string{"music", "books", "movies"} {
			var lib struct{ ID string }
			f.call("POST", "/libraries", fmt.Sprintf(`{"root":{"siteId":%q,"path":"/"},"kind":%q,"recursive":false,"exclude":[]}`, f.site, kind), 201, &lib)
			f.run("/libraries/"+lib.ID+"/scans", `{"mode":"full","refreshMetadata":false}`)
		}
		var list struct{ Items []store.File }
		f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &list)
		ids := deviceIDs{metaRev: rep.Rev}
		for _, item := range list.Items {
			switch item.Name {
			case "song.mp3":
				ids.song = item.ID
			case "movie.mp4":
				ids.movie = item.ID
			case "book.epub":
				ids.book = item.ID
			case "photo.txt":
				ids.photo = item.ID
			}
		}
		if ids.song == "" || ids.movie == "" || ids.book == "" || ids.photo == "" {
			t.Fatalf("missing indexed files: %+v", ids)
		}
		return ids
	}

	idsA := setup(a, "alpha")
	idsB := setup(b, "beta")
	if idsA.song == idsB.song || idsA.book == idsB.book {
		t.Fatal("expected distinct local file IDs across two devices")
	}

	// Write all 7 scopes on device A.
	var prefs store.Settings
	a.call("GET", "/settings", "", 200, &prefs)
	patchSettings := func(f *fixture, rev string, parallel int) {
		q := req(f.app.Info, "PATCH", "/settings", fmt.Sprintf(`{"parallel":%d}`, parallel))
		q.Header.Set("If-Match", strconv.Quote(rev))
		check(t, q, 200)
	}
	patchSettings(a, prefs.Rev, 10)
	a.call("PUT", "/favorites/"+idsA.photo, "", 200, nil)
	a.call("PUT", "/media/"+idsA.photo+"/tags", `{"values":["summer"]}`, 200, nil)
	a.call("PUT", "/media/"+idsA.movie+"/progress", `{"positionMs":120000,"durationMs":3600000,"completed":false}`, 200, nil)
	a.call("PUT", "/cinema/watched/"+idsA.movie, `{"watched":true}`, 200, nil)

	var plA music.Playlist
	a.call("POST", "/music/playlists", fmt.Sprintf(`{"siteId":%q,"name":"Roadtrip","trackIds":[%q]}`, a.site, idsA.song), 201, &plA)

	var chapters struct {
		Items []struct {
			ID string `json:"id"`
		}
	}
	a.call("GET", "/books/"+idsA.book+"/chapters", "", 200, &chapters)
	if len(chapters.Items) < 2 {
		t.Fatalf("expected 2 EPUB chapters, got %+v", chapters)
	}
	ch2 := chapters.Items[1].ID
	var hlA books.Highlight
	a.call("POST", "/books/"+idsA.book+"/highlights", fmt.Sprintf(`{"chapterId":%q,"start":0,"end":6,"quote":"第二章 湖畔","note":"初始笔记","color":"yellow"}`, ch2), 201, &hlA)
	if hlA.CFI == "" {
		t.Fatalf("expected EPUB highlight to carry canonical CFI: %+v", hlA)
	}

	// Scope removal guard: cannot remove a scope while pending outbox contains deltas of that scope.
	dropScope := req(a.app.Info, "PUT", "/sync/metadata", fmt.Sprintf(`{"enabled":true,"deviceId":"alpha","root":{"siteId":%q,"path":"/meta"},"scopes":["favorites","preferences","tags","progress","playlists","highlights"]}`, a.site))
	dropScope.Header.Set("If-Match", strconv.Quote(idsA.metaRev))
	check(t, dropScope, 409)

	// Replicate A -> B across all 7 scopes.
	a.run("/sync/metadata/runs", "")
	b.run("/sync/metadata/runs", "")

	// Verify all 7 scopes replicated to B with B's own IDs and zero echo.
	var metaB store.Replica
	b.call("GET", "/sync/metadata", "", 200, &metaB)
	if metaB.Pending != "0" {
		t.Fatalf("unexpected echo outbox on B: %+v", metaB)
	}
	b.call("GET", "/settings", "", 200, &prefs)
	if prefs.Parallel != 10 {
		t.Fatalf("preferences not replicated: %+v", prefs)
	}
	var photoB store.File
	b.call("GET", "/files/"+idsB.photo, "", 200, &photoB)
	if !photoB.Favorite {
		t.Fatal("favorite not replicated")
	}
	var watchedB struct {
		Watched bool   `json:"watched"`
		Rev     string `json:"rev"`
	}
	b.call("GET", "/cinema/watched/"+idsB.movie, "", 200, &watchedB)
	if !watchedB.Watched {
		t.Fatalf("watched not replicated: %+v", watchedB)
	}
	var plListB struct{ Items []music.Playlist }
	b.call("GET", "/music/playlists?siteId="+b.site, "", 200, &plListB)
	if len(plListB.Items) != 1 || plListB.Items[0].Name != "Roadtrip" || len(plListB.Items[0].Tracks) != 1 || plListB.Items[0].Tracks[0] != idsB.song {
		t.Fatalf("playlist not remapped to B track IDs: %+v", plListB)
	}
	plB := plListB.Items[0]
	var hlListB struct{ Items []books.Highlight }
	b.call("GET", "/books/"+idsB.book+"/highlights", "", 200, &hlListB)
	if len(hlListB.Items) != 1 || hlListB.Items[0].ID != hlA.ID || hlListB.Items[0].Note != "初始笔记" || hlListB.Items[0].CFI != hlA.CFI {
		t.Fatalf("EPUB highlight / CFI not replicated: %+v vs %+v", hlListB, hlA)
	}
	hlB := hlListB.Items[0]

	// Offline concurrent conflicting edits on BOTH A and B before either syncs.
	var prefsA store.Settings
	a.call("GET", "/settings", "", 200, &prefsA)
	patchSettings(a, prefsA.Rev, 12)
	var watchedA struct {
		Watched bool   `json:"watched"`
		Rev     string `json:"rev"`
	}
	a.call("GET", "/cinema/watched/"+idsA.movie, "", 200, &watchedA)
	putWithRev := func(f *fixture, method, endpoint, rev, body string) {
		q := req(f.app.Info, method, endpoint, body)
		q.Header.Set("If-Match", strconv.Quote(rev))
		check(t, q, 200)
	}
	putWithRev(a, "PUT", "/cinema/watched/"+idsA.movie, watchedA.Rev, `{"watched":false}`)
	putWithRev(a, "PUT", "/music/playlists/"+plA.ID, plA.Rev, fmt.Sprintf(`{"siteId":%q,"name":"From-A","trackIds":[%q]}`, a.site, idsA.song))
	putWithRev(a, "PUT", "/books/"+idsA.book+"/highlights/"+hlA.ID, hlA.Rev, fmt.Sprintf(`{"chapterId":%q,"start":0,"end":6,"quote":"第二章 湖畔","note":"来自A","color":"blue"}`, ch2))

	time.Sleep(20 * time.Millisecond)

	// Device B makes strictly newer offline edits to the exact same keys.
	var prefsB store.Settings
	b.call("GET", "/settings", "", 200, &prefsB)
	patchSettings(b, prefsB.Rev, 18)
	putWithRev(b, "PUT", "/cinema/watched/"+idsB.movie, watchedB.Rev, `{"watched":true}`)
	putWithRev(b, "PUT", "/music/playlists/"+plB.ID, plB.Rev, fmt.Sprintf(`{"siteId":%q,"name":"From-B","trackIds":[%q]}`, b.site, idsB.song))
	putWithRev(b, "PUT", "/books/"+idsB.book+"/highlights/"+hlB.ID, hlB.Rev, fmt.Sprintf(`{"chapterId":%q,"start":0,"end":6,"quote":"第二章 湖畔","note":"来自B","color":"green"}`, ch2))

	// Reconcile A -> B -> A and restart both devices to verify durable convergence.
	a.run("/sync/metadata/runs", "")
	b.run("/sync/metadata/runs", "")
	a.run("/sync/metadata/runs", "")
	a.restart()
	b.restart()

	for _, pair := range []struct {
		name  string
		f     *fixture
		movie string
		book  string
		plID  string
	}{
		{"A", a, idsA.movie, idsA.book, plA.ID},
		{"B", b, idsB.movie, idsB.book, plB.ID},
	} {
		var s store.Settings
		pair.f.call("GET", "/settings", "", 200, &s)
		if s.Parallel != 18 {
			t.Fatalf("%s settings failed to converge: %+v", pair.name, s)
		}
		var w struct{ Watched bool }
		pair.f.call("GET", "/cinema/watched/"+pair.movie, "", 200, &w)
		if !w.Watched {
			t.Fatalf("%s watched failed to converge", pair.name)
		}
		var pl music.Playlist
		pair.f.call("GET", "/music/playlists/"+pair.plID, "", 200, &pl)
		if pl.Name != "From-B" {
			t.Fatalf("%s playlist failed to converge: %+v", pair.name, pl)
		}
		var hls struct{ Items []books.Highlight }
		pair.f.call("GET", "/books/"+pair.book+"/highlights", "", 200, &hls)
		if len(hls.Items) != 1 || hls.Items[0].Note != "来自B" || hls.Items[0].Color != "green" || hls.Items[0].CFI == "" {
			t.Fatalf("%s highlight failed to converge: %+v", pair.name, hls)
		}
	}

	// Tombstone deletion of playlist & highlight on B propagates to A.
	var plBLatest music.Playlist
	b.call("GET", "/music/playlists/"+plB.ID, "", 200, &plBLatest)
	putWithRev(b, "DELETE", "/music/playlists/"+plB.ID, plBLatest.Rev, "")
	var hlsB struct{ Items []books.Highlight }
	b.call("GET", "/books/"+idsB.book+"/highlights", "", 200, &hlsB)
	putWithRev(b, "DELETE", "/books/"+idsB.book+"/highlights/"+hlsB.Items[0].ID, hlsB.Items[0].Rev, "")
	b.run("/sync/metadata/runs", "")
	a.run("/sync/metadata/runs", "")
	var plListA struct{ Items []music.Playlist }
	a.call("GET", "/music/playlists?siteId="+a.site, "", 200, &plListA)
	if len(plListA.Items) != 0 {
		t.Fatalf("playlist tombstone not applied on A: %+v", plListA)
	}
	var hlsA struct{ Items []books.Highlight }
	a.call("GET", "/books/"+idsA.book+"/highlights", "", 200, &hlsA)
	if len(hlsA.Items) != 0 {
		t.Fatalf("highlight tombstone not applied on A: %+v", hlsA)
	}

	// Unindexed file stalls peer cursor without skipping, then recovers once index is refreshed.
	mustWrite(t, cloud, "later.txt", "late-arrival")
	refreshA := req(a.app.Info, "GET", "/files?siteId="+a.site+"&path=/", "")
	refreshA.Header.Set("Cache-Control", "no-cache")
	rawA, _ := check(t, refreshA, 200)
	var listA struct{ Items []store.File }
	_ = json.Unmarshal(rawA, &listA)
	var laterA string
	for _, it := range listA.Items {
		if it.Name == "later.txt" {
			laterA = it.ID
		}
	}
	if laterA == "" {
		t.Fatal("missing later.txt on A")
	}
	a.call("PUT", "/media/"+laterA+"/tags", `{"values":["late"]}`, 200, nil)
	a.run("/sync/metadata/runs", "")

	var peersBefore []store.Peer
	b.call("GET", "/sync/peers", "", 200, &peersBefore)
	var failedJob jobs.Job
	b.call("POST", "/sync/metadata/runs", "", 202, &failedJob)
	for i := 0; i < 400; i++ {
		b.call("GET", "/jobs/"+failedJob.ID, "", 200, &failedJob)
		if failedJob.State == "failed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if failedJob.State != "failed" {
		t.Fatalf("expected sync to fail when peer file is unindexed, got %s", failedJob.State)
	}
	var peersAfterFail []store.Peer
	b.call("GET", "/sync/peers", "", 200, &peersAfterFail)
	if len(peersBefore) != 1 || len(peersAfterFail) != 1 || peersBefore[0].Through != peersAfterFail[0].Through {
		t.Fatalf("cursor advanced despite unindexed file: before=%+v after=%+v", peersBefore, peersAfterFail)
	}

	// Refresh B's directory index, then retry sync: cursor advances and tag appears.
	refreshB := req(b.app.Info, "GET", "/files?siteId="+b.site+"&path=/", "")
	refreshB.Header.Set("Cache-Control", "no-cache")
	rawB, _ := check(t, refreshB, 200)
	var listB struct{ Items []store.File }
	_ = json.Unmarshal(rawB, &listB)
	var laterB string
	for _, it := range listB.Items {
		if it.Name == "later.txt" {
			laterB = it.ID
		}
	}
	b.run("/sync/metadata/runs", "")
	var detail struct {
		Tags struct{ Values []string }
	}
	b.call("GET", "/media/"+laterB, "", 200, &detail)
	if len(detail.Tags.Values) != 1 || detail.Tags.Values[0] != "late" {
		t.Fatalf("tag did not recover after index refresh: %+v", detail)
	}
}
