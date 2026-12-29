//go:build !openlist_embedded

package runtime_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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
			fmt.Fprint(w, `{"code":200,"data":{"id":7,"username":"viewer","permission":1,"base_path":"/private"}}`)
		case "/api/share/create":
			var in struct {
				Files []string
				Pwd   string
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Files) != 1 || in.Files[0] != "/private/Demo 1.mp4" || in.Pwd != "hide-me" {
				t.Error("bad share request")
			}
			fmt.Fprint(w, `{"code":200,"data":{"creator":"viewer","id":"sample","pwd":"hide-me","files":["/private/Demo 1.mp4"]}}`)
		case "/api/share/list":
			fmt.Fprint(w, `{"code":200,"data":{"total":2,"content":[{"creator":"viewer","id":"sample","pwd":"hide-me"},{"creator":"another","id":"not-ours"}]}}`)
		case "/api/share/get":
			if r.URL.Query().Get("id") == "sample" {
				fmt.Fprint(w, `{"code":200,"data":{"id":"sample","creator":"viewer"}}`)
			} else {
				fmt.Fprint(w, `{"code":200,"data":{"id":"not-ours","creator":"another"}}`)
			}
		case "/api/share/delete":
			if r.Method != "POST" || r.URL.Query().Get("id") != "sample" {
				t.Error("wrong revoke")
			}
			fmt.Fprint(w, `{"code":200}`)
		case "/api/fs/search":
			var in struct {
				Parent, Keywords string
				Page             int
				Limit            int `json:"per_page"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Parent != "/" || in.Limit != 1 {
				t.Error("bad remote query")
			}
			switch in.Keywords {
			case "Demo":
				if in.Page == 1 {
					fmt.Fprint(w, `{"code":200,"data":{"total":2,"content":[{"parent":"/private","name":"Demo 1.mp4","size":5,"sign":"never-send"}]}}`)
				} else {
					fmt.Fprint(w, `{"code":200,"data":{"total":2,"content":[{"parent":"/private/Album","name":"Demo 2","is_dir":true}]}}`)
				}
			case "bad":
				fmt.Fprint(w, `{"code":200,"data":{"total":1,"content":[{"parent":"/private-two","name":"other"}]}}`)
			default:
				w.WriteHeader(404)
			}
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
			var get struct{ Path string }
			_ = json.NewDecoder(r.Body).Decode(&get)
			if get.Path == "/Album" {
				fmt.Fprint(w, `{"code":200,"data":{"is_dir":true,"mount_details":{"total_space":100,"used_space":35,"free_space":65},"raw_url":"never-send"}}`)
				return
			}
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
	remote := "/search" + dir + "&scope=remote&limit=1&q="
	before := lists.Load()
	first, _ := check(t, req(b, "GET", remote+"Demo", ""), 200)
	var hits index.Hits
	if json.Unmarshal(first, &hits) != nil || hits.Next == nil || len(hits.Items) != 1 || hits.Items[0].Path != file.Path || strings.Contains(string(first), "/private") || strings.Contains(string(first), "never-send") {
		t.Fatal("unexpected remote response")
	}
	token := "&cursor=" + url.QueryEscape(*hits.Next)
	check(t, req(b, "GET", remote+"other"+token, ""), 410)
	second, _ := check(t, req(b, "GET", remote+"Demo"+token, ""), 200)
	if json.Unmarshal(second, &hits) != nil || hits.Next != nil || len(hits.Items) != 1 || hits.Items[0].Path != "/Album/Demo 2" || hits.Items[0].Kind != "folder" {
		t.Fatal("bad remote page")
	}
	check(t, req(b, "GET", remote+"bad", ""), 502)
	check(t, req(b, "GET", remote+"unavailable", ""), 422)
	check(t, req(b, "GET", remote+"%20", ""), 400)
	if lists.Load() != before {
		t.Fatal("search must not crawl parent directories")
	}
	resolved, _ := check(t, req(b, "GET", "/search/resolve"+dir+"Demo%201.mp4", ""), 200)
	var opened store.File
	if json.Unmarshal(resolved, &opened) != nil || opened.ID != file.ID || lists.Load() != before+2 {
		t.Fatal("lost catalog identity")
	}
	check(t, req(b, "GET", "/search/resolve"+dir+"deleted.txt", ""), 404)
	quota, _ := check(t, req(b, "GET", "/capacity"+dir+"Album", ""), 200)
	if !strings.Contains(string(quota), `"freeBytes":"65"`) || strings.Contains(string(quota), "never-send") {
		t.Fatal("bad capacity")
	}
	share := root + "/shares"
	request := fmt.Sprintf(`{"fileId":%q,"rev":%q,"password":"hide-me","days":7,"confirm":true}`, opened.ID, opened.Rev)
	created := post(share, "share", request, 201)
	links, _ := check(t, req(b, "GET", share, ""), 200)
	for _, data := range []json.RawMessage{created, links} {
		if !strings.Contains(string(data), "/@s/sample") || strings.Contains(string(data), "hide-me") || strings.Contains(string(data), "not-ours") || strings.Contains(string(data), "/private") {
			t.Fatal("incorrect share redaction")
		}
	}
	_, meta := check(t, req(b, "GET", root, ""), 200)
	lock := req(b, "PATCH", root, `{"readOnlyPaths":"/"}`)
	lock.Header.Set("If-Match", meta.Get("ETag"))
	check(t, lock, 200)
	check(t, req(b, "GET", detail, ""), 200)
	post("/directories", "mkdir-locked", fmt.Sprintf(`{"siteId":%q,"path":"/new"}`, site.ID), 403)
	post(share, "protected", request, 403)
	check(t, req(b, "DELETE", share+"/not-ours", ""), 403)
	check(t, req(b, "DELETE", share+"/sample", ""), 200)
	post(root+"/logout", "out", "", 200)
	check(t, req(b, "GET", remote+"Demo", ""), 403)
	check(t, req(b, "GET", "/capacity"+dir+"Album", ""), 403)
	check(t, req(b, "GET", detail, ""), 403)
	_, headers := check(t, req(b, "GET", root, ""), 200)
	del := req(b, "DELETE", root, "")
	del.Header.Set("If-Match", headers.Get("ETag"))
	check(t, del, 200)
	check(t, req(b, "GET", detail, ""), 404)
}

func TestWebDAVSiteLifecycle(t *testing.T) {
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "sample" || password != "dav-password" || r.Method != "PROPFIND" || r.URL.Path != "/library/" {
			t.Error("unexpected WebDAV request")
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(207)
		fmt.Fprint(w, `<multistatus xmlns="DAV:"><response><href>/library/</href><propstat><prop><resourcetype><collection/></resourcetype></prop><status>HTTP/1.1 200 OK</status></propstat></response>`)
		if r.Header.Get("Depth") == "1" {
			fmt.Fprint(w, `<response><href>/library/example.pdf</href><propstat><prop><resourcetype/><getcontentlength>200</getcontentlength></prop><status>HTTP/1.1 200 OK</status></propstat></response>`)
		}
		fmt.Fprint(w, `</multistatus>`)
	}))
	defer dav.Close()
	b := start(t).Info
	post := func(path, key, body string, status int) json.RawMessage {
		q := req(b, "POST", path, body)
		q.Header.Set("Idempotency-Key", key)
		data, _ := check(t, q, status)
		if strings.Contains(string(data), "dav-password") {
			t.Fatal("password in response")
		}
		return data
	}
	var site store.Site
	body := fmt.Sprintf(`{"kind":"webdav","name":"DAV","baseUrl":%q,"readOnlyPaths":"/"}`, dav.URL+"/library/")
	if json.Unmarshal(post("/sites", "new-dav", body, 201), &site) != nil || site.Kind != "webdav" {
		t.Fatal("new site")
	}
	root := "/sites/" + site.ID
	post(root+"/login", "dav-login", `{"username":"sample","password":"dav-password"}`, 200)
	data, _ := check(t, req(b, "GET", root, ""), 200)
	if json.Unmarshal(data, &site) != nil || site.Kind != "webdav" || !site.Authenticated || site.Locked != "/" {
		t.Fatal("lost site policy")
	}
	list := "/files?siteId=" + site.ID + "&path=/"
	items, _ := check(t, req(b, "GET", list, ""), 200)
	if !strings.Contains(string(items), "example.pdf") {
		t.Fatal("missing DAV entry")
	}
	check(t, req(b, "GET", root+"/shares", ""), 422)
	check(t, req(b, "GET", root+"/drivers", ""), 422)
	post("/directories", "protected-dir", fmt.Sprintf(`{"siteId":%q,"path":"/test"}`, site.ID), 403)
	post(root+"/logout", "end-dav", "", 200)
	check(t, req(b, "GET", list, ""), 403)
}
