//go:build !openlist_embedded

package runtime_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/index"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func TestRemoteBrowseAndRecovery(t *testing.T) {
	var broken, ignoreRange atomic.Bool
	var lists atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth/login" {
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["otp_code"] != "123456" || input["username"] != "viewer" {
				t.Error("login payload")
			}
			fmt.Fprint(w, `{"code":200,"data":{"token":"session-example"}}`)
			return
		}
		if r.Header.Get("Authorization") != "session-example" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/me":
			fmt.Fprint(w, `{"code":200,"data":{"id":7,"username":"viewer","permission":1}}`)
		case "/api/fs/list":
			lists.Add(1)
			var in struct {
				Page int
				Path string
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Path != "/" {
				t.Error("bad directory")
			}
			switch in.Page {
			case 1:
				fmt.Fprint(w, `{"code":200,"data":{"total":2,"content":[{"name":"Demo 1.mp4","size":5,"modified":"2026-01-02T03:04:05Z"}]}}`)
			case 2:
				if broken.Load() {
					w.WriteHeader(503)
					return
				}
				fmt.Fprint(w, `{"code":200,"data":{"total":2,"content":[{"name":"Album","is_dir":true}]}}`)
			default:
				t.Error("unexpected page")
			}
		case "/api/fs/get":
			fmt.Fprint(w, `{"code":200,"data":{"name":"Demo 1.mp4","sign":"private-sign","raw_url":"https://untrusted.invalid/"}}`)
		case "/p/Demo 1.mp4":
			if r.URL.Query().Get("sign") != "private-sign" || r.Header.Get("Range") != "bytes=1-3" {
				t.Error("bad range forwarding")
			}
			w.Header().Set("Set-Cookie", "private=value")
			if ignoreRange.Load() {
				fmt.Fprint(w, "ABCDE")
				return
			}
			w.Header().Set("Content-Range", "bytes 1-3/5")
			w.WriteHeader(206)
			fmt.Fprint(w, "BCD")
		default:
			t.Errorf("unexpected upstream route %s", r.URL.Path)
		}
	}))
	defer upstream.Close()
	b := start(t).Info
	post := func(path, key, body string, status int) json.RawMessage {
		q := req(b, "POST", path, body)
		q.Header.Set("Idempotency-Key", key)
		data, _ := check(t, q, status)
		if strings.Contains(string(data), "session-example") {
			t.Fatal("credential leak")
		}
		return data
	}
	body := fmt.Sprintf(`{"kind":"remote","name":"test","baseUrl":%q}`, upstream.URL)
	var site store.Site
	if err := json.Unmarshal(post("/sites", "new", body, 201), &site); err != nil || site.ID == "" {
		t.Fatal("create", err)
	}
	post("/sites", "new", body, 201)
	post("/sites", "new", body+" ", 409)
	root := "/sites/" + site.ID
	dir := "?siteId=" + site.ID + "&path=/"
	list := "/files" + dir + "&limit=1"
	check(t, req(b, "GET", list, ""), 403)
	post(root+"/login", "auth", `{"username":"viewer","password":"example","otp":"123456"}`, 200)
	check(t, req(b, "GET", root+"/me", ""), 200)
	check(t, req(b, "GET", "/files?siteId="+site.ID+"&path=/a/../b", ""), 400)
	getPage := func(path string, refresh bool) index.Page {
		q := req(b, "GET", path, "")
		if refresh {
			q.Header.Set("Cache-Control", "no-cache")
		}
		data, _ := check(t, q, 200)
		var page index.Page
		if err := json.Unmarshal(data, &page); err != nil || len(page.Items) != 1 {
			t.Fatalf("bad page %s", data)
		}
		return page
	}
	page := getPage(list, false)
	if page.Next == nil || page.Items[0].Kind != "folder" {
		t.Fatal("folder order")
	}
	next := list + "&cursor=" + *page.Next
	file := getPage(next, false).Items[0]
	if file.Name != "Demo 1.mp4" || file.Size == nil || *file.Size != "5" || lists.Load() != 2 {
		t.Fatal("bad second page", file)
	}
	check(t, req(b, "GET", next+"&sort=size", ""), 410)
	check(t, req(b, "GET", "/index/status"+dir, ""), 200)
	if getPage("/search"+dir+"&q=demo", false).Items[0].ID != file.ID {
		t.Fatal("search identity")
	}
	broken.Store(true)
	q := req(b, "GET", list, "")
	q.Header.Set("Cache-Control", "no-cache")
	check(t, q, 502)
	if getPage(next, false).Items[0].ID != file.ID {
		t.Fatal("lost prior snapshot")
	}
	broken.Store(false)
	getPage(list, true)
	check(t, req(b, "GET", next, ""), 410)
	detail := "/files/" + file.ID
	check(t, req(b, "GET", detail, ""), 200)
	stream := func() *http.Request {
		q := req(b, "GET", detail+"/content", "")
		q.Header.Set("Range", "bytes=1-3")
		return q
	}
	res, err := client.Do(stream())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 206 || string(raw) != "BCD" || res.Header.Get("Content-Range") != "bytes 1-3/5" || res.Header.Get("Set-Cookie") != "" {
		t.Fatal("bad stream", err, res.StatusCode)
	}
	ignoreRange.Store(true)
	check(t, stream(), 416)
	post(root+"/logout", "out", "", 200)
	check(t, req(b, "GET", detail, ""), 403)
	_, headers := check(t, req(b, "GET", root, ""), 200)
	del := req(b, "DELETE", root, "")
	del.Header.Set("If-Match", headers.Get("ETag"))
	check(t, del, 200)
	check(t, req(b, "GET", detail, ""), 404)
}
