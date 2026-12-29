//go:build !openlist_embedded

package runtime_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/httpapi"
)

func TestNativePlayerSeekRevocationExpiryAndFallback(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	mustWrite(t, f.remote, "movie-a.mp4", "0123456789abcdef")
	mustWrite(t, f.remote, "movie-b.mp4", "fedcba9876543210")

	var list struct{ Items []store.File }
	f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &list)
	var idA, idB string
	for _, it := range list.Items {
		switch it.Name {
		case "movie-a.mp4":
			idA = it.ID
		case "movie-b.mp4":
			idB = it.ID
		}
	}
	if idA == "" || idB == "" {
		t.Fatalf("missing test videos: %+v", list)
	}

	type launchEvent struct {
		url string
		at  int64
	}
	launched := make(chan launchEvent, 8)
	httpapi.NativeLaunch = func(url string, at int64) bool {
		launched <- launchEvent{url: url, at: at}
		return true
	}
	prevTTL := httpapi.PlayerSessionTTL
	defer func() {
		httpapi.NativeLaunch = nil
		httpapi.PlayerSessionTTL = prevTTL
	}()

	fetchStream := func(link, span string) (int, string, http.Header) {
		t.Helper()
		rq, _ := http.NewRequest("GET", link, nil)
		if span != "" {
			rq.Header.Set("Range", span)
		}
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(b), res.Header
	}

	// 1. Seek from 10 min (600000ms) -> 40 min (2400000ms), close, restart, and verify <= 3s drift.
	var ticketA struct{ ID string }
	f.call("POST", "/player", fmt.Sprintf(`{"fileId":%q,"positionMs":600000}`, idA), 200, &ticketA)
	evA := <-launched
	if evA.at != 600000 {
		t.Fatalf("expected launch at 600000ms, got %d", evA.at)
	}
	if code, body, _ := fetchStream(evA.url, "bytes=2-5"); code != 206 || body != "2345" {
		t.Fatalf("stream range failed: %d %q", code, body)
	}
	httpapi.NativeProgress(evA.url, 2400000, 3600000, 0)
	httpapi.NativeProgress(evA.url, 2400000, 3600000, 1)
	var pos struct {
		Position int64 `json:"positionMs"`
		Duration int64 `json:"durationMs"`
	}
	for i := 0; i < 100; i++ {
		f.call("GET", "/media/"+idA+"/progress", "", 200, &pos)
		if pos.Position == 2400000 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pos.Position != 2400000 || pos.Duration != 3600000 {
		t.Fatalf("40m seek progress not persisted: %+v", pos)
	}
	// After close (end=1), old stream URL must be rejected.
	if code, _, _ := fetchStream(evA.url, "bytes=0-3"); code != 403 {
		t.Fatalf("closed stream URL still accepted: %d", code)
	}

	// Restart runtime and re-open at persisted position (0ms drift <= 3s).
	f.restart()
	f.call("GET", "/media/"+idA+"/progress", "", 200, &pos)
	if pos.Position != 2400000 {
		t.Fatalf("persisted 40m position lost across restart: %+v", pos)
	}
	f.call("POST", "/player", fmt.Sprintf(`{"fileId":%q,"positionMs":%d}`, idA, pos.Position), 200, &ticketA)
	evA2 := <-launched
	if evA2.at != 2400000 {
		t.Fatalf("reopen position mismatch: %d", evA2.at)
	}

	// 2. Switching to video B immediately revokes video A's stream URL and ignores late reports.
	var ticketB struct{ ID string }
	f.call("POST", "/player", fmt.Sprintf(`{"fileId":%q,"positionMs":0}`, idB), 200, &ticketB)
	evB := <-launched
	if code, _, _ := fetchStream(evA2.url, "bytes=0-3"); code != 403 {
		t.Fatalf("previous video stream not revoked on switch: %d", code)
	}
	httpapi.NativeProgress(evA2.url, 12345, 3600000, 1)
	if code, body, _ := fetchStream(evB.url, "bytes=0-3"); code != 206 || body != "fedc" {
		t.Fatalf("new video stream failed: %d %q", code, body)
	}
	f.call("GET", "/media/"+idA+"/progress", "", 200, &pos)
	if pos.Position != 2400000 {
		t.Fatalf("late progress from revoked session overwrote saved progress: %+v", pos)
	}

	// 3. Logging out of the site immediately revokes active stream URL.
	f.call("POST", "/sites/"+f.site+"/logout", "", 200, nil)
	if code, _, _ := fetchStream(evB.url, "bytes=0-3"); code != 403 {
		t.Fatalf("stream URL not revoked after logout: %d", code)
	}
	var state struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
		Issue  string `json:"issue"`
	}
	f.call("GET", "/player", "", 200, &state)
	if state.Active {
		t.Fatalf("player still active after logout: %+v", state)
	}
	f.call("POST", "/sites/"+f.site+"/login", `{"token":"mock"}`, 200, nil)

	// 4. Session TTL expiry rejects stream URL and reports issue="expired".
	httpapi.PlayerSessionTTL = 150 * time.Millisecond
	f.call("POST", "/player", fmt.Sprintf(`{"fileId":%q,"positionMs":0}`, idA), 200, &ticketA)
	evExp := <-launched
	time.Sleep(250 * time.Millisecond)
	if code, _, _ := fetchStream(evExp.url, "bytes=0-3"); code != 403 {
		t.Fatalf("expired stream URL still accepted: %d", code)
	}
	f.call("GET", "/player", "", 200, &state)
	if state.Active || state.Issue != "expired" {
		t.Fatalf("expected expired player state, got %+v", state)
	}
	httpapi.PlayerSessionTTL = prevTTL

	// 5. Playback error (end=3) reports issue="playback", cancels stream, while built-in preview stays usable.
	f.call("POST", "/player", fmt.Sprintf(`{"fileId":%q,"positionMs":0}`, idA), 200, &ticketA)
	evErr := <-launched
	httpapi.NativeProgress(evErr.url, 0, 0, 3)
	for i := 0; i < 100; i++ {
		f.call("GET", "/player", "", 200, &state)
		if !state.Active && state.Issue == "playback" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if state.Active || state.Issue != "playback" {
		t.Fatalf("expected playback issue after native error, got %+v", state)
	}
	if code, _, _ := fetchStream(evErr.url, "bytes=0-3"); code != 403 {
		t.Fatalf("errored stream URL still accepted: %d", code)
	}
	// Built-in preview endpoint still streams normally as fallback.
	previewReq := req(f.app.Info, "GET", "/files/"+idA+"/content", "")
	previewReq.Header.Set("Range", "bytes=0-3")
	previewRes, err := http.DefaultClient.Do(previewReq)
	if err != nil {
		t.Fatal(err)
	}
	previewData, _ := io.ReadAll(previewRes.Body)
	previewRes.Body.Close()
	if previewRes.StatusCode != 206 || string(previewData) != "0123" {
		t.Fatalf("built-in preview fallback failed: %d %q", previewRes.StatusCode, previewData)
	}

	// 6. Changing file revision revokes active stream with 410 expired.
	f.call("POST", "/player", fmt.Sprintf(`{"fileId":%q,"positionMs":0}`, idA), 200, &ticketA)
	evRev := <-launched
	mustWrite(t, f.remote, "movie-a.mp4", "updated-video-content-longer")
	refresh := req(f.app.Info, "GET", "/files?siteId="+f.site+"&path=/", "")
	refresh.Header.Set("Cache-Control", "no-cache")
	check(t, refresh, 200)
	if code, _, _ := fetchStream(evRev.url, "bytes=0-3"); code != 410 {
		t.Fatalf("changed video revision must return 410 expired, got %d", code)
	}
}

func TestNativePlayerNonRangeUpstream(t *testing.T) {
	payload := "0123456789abcdef"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "mock" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"id": 1, "username": "demo"}})
		case "/api/fs/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"content": []map[string]any{{"name": "norange.mp4", "is_dir": false, "size": len(payload), "modified": time.Now().UTC()}},
					"total":   1,
				},
			})
		case "/api/fs/get":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"name": "norange.mp4", "size": len(payload), "is_dir": false}})
		case "/p/norange.mp4":
			// Non-Range upstream always ignores Range and replies 200 OK without Accept-Ranges.
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(200)
			_, _ = w.Write([]byte(payload))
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

	launched := make(chan string, 1)
	httpapi.NativeLaunch = func(url string, _ int64) bool {
		launched <- url
		return true
	}
	defer func() { httpapi.NativeLaunch = nil }()

	var list struct{ Items []store.File }
	f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &list)
	if len(list.Items) != 1 {
		t.Fatalf("expected 1 video, got %+v", list)
	}
	f.call("POST", "/player", fmt.Sprintf(`{"fileId":%q,"positionMs":0}`, list.Items[0].ID), 200, nil)
	link := <-launched

	// Range request against non-Range upstream must be rejected with 416 (never mislabeled 206) and must not advertise Accept-Ranges: bytes.
	rqRange, _ := http.NewRequest("GET", link, nil)
	rqRange.Header.Set("Range", "bytes=0-3")
	resRange, err := http.DefaultClient.Do(rqRange)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resRange.Body)
	resRange.Body.Close()
	if resRange.StatusCode != 416 || strings.EqualFold(resRange.Header.Get("Accept-Ranges"), "bytes") {
		t.Fatalf("non-Range upstream range check failed: status=%d accept-ranges=%q", resRange.StatusCode, resRange.Header.Get("Accept-Ranges"))
	}

	// Sequential (non-Range) GET succeeds with 200 OK and full payload without falsely advertising Accept-Ranges: bytes.
	resFull, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	fullBody, _ := io.ReadAll(resFull.Body)
	resFull.Body.Close()
	if resFull.StatusCode != 200 || string(fullBody) != payload || strings.EqualFold(resFull.Header.Get("Accept-Ranges"), "bytes") {
		t.Fatalf("non-Range full stream failed: status=%d body=%q accept-ranges=%q", resFull.StatusCode, fullBody, resFull.Header.Get("Accept-Ranges"))
	}
}
