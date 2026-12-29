package openlist

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestStandaloneDAV(t *testing.T) {
	var writes atomic.Int32
	var invalid atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "reader" || pass != "secret" || !strings.HasPrefix(r.URL.Path, "/dav/") {
			t.Error("incorrect authentication or base path")
			w.WriteHeader(403)
			return
		}
		switch r.Method {
		case "PROPFIND":
			w.WriteHeader(207)
			fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/</D:href><D:propstat><D:status>HTTP/1.1 200 OK</D:status><D:prop><D:resourcetype><D:collection/></D:resourcetype><D:quota-available-bytes>30</D:quota-available-bytes><D:quota-used-bytes>70</D:quota-used-bytes></D:prop></D:propstat></D:response>`)
			if r.Header.Get("Depth") == "1" {
				href := "/dav/a%20b.txt"
				if invalid.Load() {
					href = "/outside/file"
				}
				fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:status>HTTP/1.1 200 OK</D:status><D:prop><D:resourcetype/><D:getcontentlength>5</D:getcontentlength></D:prop></D:propstat></D:response>`, href)
			}
			fmt.Fprint(w, `</D:multistatus>`)
		case "GET":
			if r.URL.Path != "/dav/a b.txt" || r.Header.Get("Range") != "bytes=1-2" {
				t.Error("bad read")
			}
			w.Header().Set("Content-Range", "bytes 1-2/5")
			w.WriteHeader(206)
			fmt.Fprint(w, "bc")
		case "MOVE", "COPY", "PUT", "MKCOL", "DELETE":
			if r.Method == "MOVE" && (!strings.HasSuffix(r.Header.Get("Destination"), "/dav/renamed") || r.Header.Get("Overwrite") != "F") {
				t.Error("bad destination")
			}
			writes.Add(1)
			w.WriteHeader(201)
		default:
			t.Error("unexpected method")
		}
	}))
	defer s.Close()
	ctx := context.Background()
	c, me, err := (Client{Base: s.URL + "/dav", DAV: true}).Authenticate(ctx, Login{Username: "reader", Password: "secret"})
	if err != nil || me.Admin || me.Username != "reader" {
		t.Fatal("login failed", err)
	}
	items, err := c.List(ctx, "/", true)
	if err != nil || len(items) != 1 || items[0].Name != "a b.txt" || items[0].Size != 5 {
		t.Fatal("list", err)
	}
	q, err := c.Capacity(ctx, "/")
	if err != nil || q == nil || q.Total != "100" {
		t.Fatal("quota", err)
	}
	r, err := c.Stream(ctx, "/a b.txt", "bytes=1-2")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(b) != "bc" {
		t.Fatal("range")
	}
	if c.Mutate(ctx, "rename", "/a b.txt", "/renamed") != nil || c.Put(ctx, "/test", strings.NewReader("x"), 1) != nil {
		t.Fatal("writes")
	}
	c.Locked = "/a/b\n/locked"
	if !c.Blocks("/a") || c.Blocks("/a/bb") || c.Put(ctx, "/a/b/file", nil, 0) != ErrAuth ||
		c.Mutate(ctx, "remove", "/locked", "") != ErrAuth || c.Mutate(ctx, "move", "/a", "/new") != ErrAuth ||
		c.Mutate(ctx, "copy", "/x", "/locked/y") != ErrAuth || writes.Load() != 2 {
		t.Fatal("read-only guard")
	}
	invalid.Store(true)
	if _, err = c.List(ctx, "/", true); err == nil {
		t.Fatal("accepted out-of-scope entry")
	}
}
