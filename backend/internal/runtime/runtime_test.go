//go:build !openlist_embedded

package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/kernel"
	rt "github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
)

const origin = "tauri://localhost"

var client = &http.Client{Timeout: 4 * time.Second}

func start(t *testing.T) *rt.Runtime {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "runtime.json"), []byte(`{"origins":["tauri://localhost"],"roots":[{"id":"a","label":"Docs","writable":true}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := rt.Start(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Stop(); err != nil {
			t.Error(err)
		}
	})
	return r
}

func req(b rt.Bootstrap, method, path, body string) *http.Request {
	r, _ := http.NewRequest(method, b.BaseURL+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+b.Token)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", origin)
	return r
}

type result struct {
	Data  json.RawMessage `json:"data"`
	ID    string          `json:"requestId"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func check(t *testing.T, q *http.Request, status int) (json.RawMessage, http.Header) {
	t.Helper()
	res, err := client.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != status {
		t.Fatalf("%s %s: want %d got %d", q.Method, q.URL.Path, status, res.StatusCode)
	}
	var v result
	if status != 204 {
		if json.NewDecoder(res.Body).Decode(&v) != nil || v.ID == "" || v.ID != res.Header.Get("X-Request-Id") || (status >= 400) != (v.Error.Code != "") {
			t.Fatal("bad envelope")
		}
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("cacheable private response")
	}
	return v.Data, res.Header
}

func TestAuthenticationAndOrigin(t *testing.T) {
	b := start(t).Info
	for _, tc := range []struct {
		header, value string
		code          int
	}{
		{"Authorization", "", 401}, {"Authorization", "Bearer wrong", 401}, {"Origin", "null", 403}, {"Origin", "https://evil.invalid", 403}, {"Cookie", "k=v", 400},
	} {
		q := req(b, "GET", "/status", "")
		q.Header.Set(tc.header, tc.value)
		check(t, q, tc.code)
	}
	q := req(b, "GET", "/kernel", "")
	q.Host = "evil.invalid"
	check(t, q, 403)
	q = req(b, "OPTIONS", "/settings", "")
	q.Header.Del("Authorization")
	q.Header.Set("Access-Control-Request-Method", "PATCH")
	_, h := check(t, q, 204)
	if h.Get("Access-Control-Allow-Origin") != origin {
		t.Fatal("CORS")
	}
	check(t, req(b, "GET", "/status?token=anything", ""), 400)
	check(t, req(b, "GET", "/unknown", ""), 404)
	check(t, req(b, "POST", "/kernel", ""), 405)
	data, _ := check(t, req(b, "GET", "/roots", ""), 200)
	if !strings.Contains(string(data), "Docs") {
		t.Fatal("root registration")
	}
}

func TestSettingsStrictnessAndCAS(t *testing.T) {
	b := start(t).Info
	_, h := check(t, req(b, "GET", "/settings", ""), 200)
	tag := h.Get("ETag")
	if tag != `"1"` {
		t.Fatal(tag)
	}
	for _, tc := range []struct {
		raw, rev string
		status   int
	}{
		{`{}`, "", 428}, {`{"extra":1}`, tag, 400}, {`{"Parallel":3}`, tag, 400},
		{`{"parallel":3,"parallel":4}`, tag, 400}, {`{}{}`, tag, 400}, {`null`, tag, 400},
		{`{"parallel":null}`, tag, 422}, {`{"cacheBytes":1}`, tag, 422},
		{strings.Repeat(" ", 1<<20+1), tag, 413},
		{`{"parallel":8,"defaultSiteId":"s"}`, tag, 200},
		{`{"parallel":7}`, tag, 412}, {`{"defaultSiteId":null}`, `"2"`, 200},
	} {
		q := req(b, "PATCH", "/settings", tc.raw)
		q.Header.Set("If-Match", tc.rev)
		check(t, q, tc.status)
	}
	var wg sync.WaitGroup
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := req(b, "PATCH", "/settings", `{"parallel":3}`)
			q.Header.Set("If-Match", `"3"`)
			res, err := client.Do(q)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			_, _ = io.Copy(io.Discard, res.Body)
			codes <- res.StatusCode
		}()
	}
	wg.Wait()
	close(codes)
	count := map[int]int{}
	for n := range codes {
		count[n]++
	}
	if count[200] != 1 || count[412] != 7 {
		t.Fatal(count)
	}
}

func ticket(t *testing.T, b rt.Bootstrap, key, body string, status int) string {
	t.Helper()
	q := req(b, "POST", "/events/tickets", body)
	q.Header.Set("Idempotency-Key", key)
	data, _ := check(t, q, status)
	if status != 201 {
		return ""
	}
	var v struct{ Ticket string }
	if json.Unmarshal(data, &v) != nil || v.Ticket == "" {
		t.Fatal("no ticket")
	}
	return v.Ticket
}

func open(t *testing.T, b rt.Bootstrap, token, instance, after string) *websocket.Conn {
	t.Helper()
	h := http.Header{"Origin": {origin}}
	c, _, err := websocket.DefaultDialer.Dial(b.WSURL, h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
	v := map[string]string{"type": "hello", "instanceId": instance, "ticket": token}
	if after != "" {
		v["after"] = after
	}
	if err = c.WriteJSON(v); err != nil {
		t.Fatal(err)
	}
	return c
}

func frame(t *testing.T, c *websocket.Conn, kind string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := c.ReadJSON(&v); err != nil || v["type"] != kind {
		t.Fatal(kind, err, v["type"])
	}
	return v
}

func TestTicketIdempotencyConsumptionAndReplay(t *testing.T) {
	r := start(t)
	b := r.Info
	for deadline := time.Now().Add(time.Second); r.Health().State == "starting" && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if c, resp, err := websocket.DefaultDialer.Dial(b.WSURL, http.Header{"Origin": {"https://wrong.invalid"}}); err == nil {
		c.Close()
		t.Fatal("accepted cross-origin socket")
	} else if resp == nil || resp.StatusCode != 403 {
		t.Fatal(err)
	}
	ticket(t, b, "", "", 400)
	ticket(t, b, "bad", `{"token":"x"}`, 400)
	a := ticket(t, b, "a", "", 201)
	if ticket(t, b, "a", "", 201) != a {
		t.Fatal("not replayed")
	}
	ticket(t, b, "a", "{}", 409)
	c := open(t, b, a, b.InstanceID, "")
	frame(t, c, "ready")
	c.Close()
	used := open(t, b, ticket(t, b, "a", "", 201), b.InstanceID, "")
	if _, _, err := used.ReadMessage(); !websocket.IsCloseError(err, 4401) {
		t.Fatal("ticket reused", err)
	}
	var cursor string
	for i := 1; i <= 2; i++ {
		q := req(b, "PATCH", "/settings", `{"parallel":7}`)
		q.Header.Set("If-Match", fmt.Sprintf(`"%d"`, i))
		check(t, q, 200)
		if i == 1 {
			// Reconnect from the first committed update, then miss the second.
			data, _ := check(t, req(b, "GET", "/status", ""), 200)
			var status struct{ Seq string }
			if err := json.Unmarshal(data, &status); err != nil {
				t.Fatal(err)
			}
			cursor = status.Seq
		}
	}
	c = open(t, b, ticket(t, b, "b", "", 201), b.InstanceID, cursor)
	ready := frame(t, c, "ready")
	var change map[string]any
	for {
		if err := c.ReadJSON(&change); err != nil {
			t.Fatal(err)
		}
		if change["type"] == "settings.changed" {
			break
		}
	}
	if change["seq"] != ready["head"] || change["data"].(map[string]any)["rev"] != "3" {
		t.Fatal("invalid replay")
	}
	q := req(b, "PATCH", "/settings", `{"parallel":8}`)
	q.Header.Set("If-Match", `"3"`)
	_, h := check(t, q, 200)
	if frame(t, c, "settings.changed")["requestId"] != h.Get("X-Request-Id") {
		t.Fatal("live event lost")
	}
	stale := open(t, b, ticket(t, b, "c", "", 201), "old", "0")
	if frame(t, stale, "reset")["reason"] != "restart" {
		t.Fatal("expected reset")
	}
	if _, _, err := stale.ReadMessage(); !websocket.IsCloseError(err, 4410) {
		t.Fatal(err)
	}
}

type failing struct{ kernel.Stub }

func (failing) Start(context.Context, string, func(kernel.Health)) error {
	return errors.New("private detail")
}

func TestLockKernelFailureAndShutdown(t *testing.T) {
	dir := t.TempDir()
	r, err := rt.StartWith(dir, failing{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if dup, err := rt.Start(dir); err == nil {
		dup.Stop()
		t.Fatal("duplicate instance")
	}
	for deadline := time.Now().Add(time.Second); r.Health().State == "starting" && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	q := req(r.Info, "GET", "/kernel", "")
	q.Header.Del("Origin") // This profile has no authorized web origins.
	data, _ := check(t, q, 200)
	if !strings.Contains(string(data), "failed") || strings.Contains(string(data), "private") {
		t.Fatal("wrong health")
	}
	if err = r.Stop(); err != nil {
		t.Fatal(err)
	}
	next, err := rt.Start(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Stop()
	if next.Info.Token == r.Info.Token {
		t.Fatal("token not rotated")
	}
}

func TestWebViewPreflight(t *testing.T) {
	b := start(t).Info
	for _, tc := range []struct{ method, path, header string }{
		{"PUT", "/uploads/id/chunks/0", "X-Chunk-SHA256"},
		{"GET", "/files", "Cache-Control"},
		{"GET", "/files/id/content", "Range"},
	} {
		q := req(b, "OPTIONS", tc.path, "")
		q.Header.Del("Authorization")
		q.Header.Set("Access-Control-Request-Method", tc.method)
		q.Header.Set("Access-Control-Request-Headers", "authorization,"+tc.header)
		_, h := check(t, q, 204)
		if !strings.Contains(h.Get("Access-Control-Allow-Headers"), tc.header) || !strings.Contains(h.Get("Access-Control-Expose-Headers"), "Content-Range") {
			t.Fatal(tc)
		}
	}
}
