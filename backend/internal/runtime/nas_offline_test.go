//go:build !openlist_embedded

package runtime_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/nas"
)

func TestNASOpenList(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	local := fmt.Sprintf(`{"engine":"openlist_aria2","siteId":%q,"urls":["https://example.invalid/file"],"destination":{"siteId":%q,"path":"/test"}}`, f.site, f.site)
	f.run("/downloads", local)
	var list struct{ Items []nas.Download }
	f.call("GET", "/downloads?siteId="+f.site, "", 200, &list)
	if len(list.Items) != 1 || list.Items[0].State != "succeeded" || list.Items[0].Progress.Done != "120" {
		t.Fatal(list)
	}
	var missing, queued atomic.Bool
	queued.Store(true)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/public/settings" {
			fmt.Fprint(w, `{"code":200,"data":{}}`)
			return
		}
		if r.Header.Get("Authorization") != "secret" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/me":
			fmt.Fprint(w, `{"code":200,"data":{"id":1,"username":"demo"}}`)
		case "/api/fs/add_offline_download":
			var in struct {
				Tool, Path string
				Urls       []string
				Policy     string `json:"delete_policy"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Tool != "aria2" || in.Path != "/test" || in.Policy != "delete_never" || len(in.Urls) != 2 {
				t.Error("offline input")
			}
			fmt.Fprint(w, `{"code":200,"data":{"tasks":[{"id":"n1"},{"id":"n2"}]}}`)
		case "/api/task/offline_download/info":
			id := r.URL.Query().Get("tid")
			if missing.Load() && id == "n2" {
				w.WriteHeader(404)
				return
			}
			state := 1
			if queued.Load() {
				state = 0
			}
			fmt.Fprintf(w, `{"code":200,"data":{"id":%q,"state":%d,"total_bytes":100,"progress":30}}`, id, state)
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	f.device("openlist", up.URL)
	f.call("POST", "/nas/services/svc/login", `{"token":"secret"}`, 200, nil)
	f.run("/downloads", fmt.Sprintf(`{"engine":"openlist_aria2","serviceId":"svc","urls":["https://example.invalid/1","https://example.invalid/2"],"destination":{"siteId":%q,"path":"/test"}}`, f.site))
	f.call("GET", "/downloads?serviceId=svc", "", 200, &list)
	if len(list.Items) != 1 || list.Items[0].State != "queued" {
		t.Fatal(list)
	}
	queued.Store(false)
	f.call("GET", "/downloads?serviceId=svc", "", 200, &list)
	if len(list.Items) != 1 || list.Items[0].Progress.Done != "60" || list.Items[0].State != "running" {
		t.Fatal(list)
	}
	d := list.Items[0]
	f.call("POST", "/downloads/"+d.ID+"/actions", fmt.Sprintf(`{"rev":%q,"action":"pause"}`, d.Rev), 422, nil)
	missing.Store(true)
	f.call("GET", "/downloads/"+d.ID, "", 200, &d)
	if d.State != "unknown" {
		t.Fatal(d)
	}
}
func TestNASPeers(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var auth atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer example" {
			auth.Store(true)
		}
		fmt.Fprint(w, `{"Self":{"ID":"node"},"Peer":{"p":{"ID":"peer-id","Online":true,"HostName":"other","TailscaleIPs":["100.64.0.3"]}}}`)
	}))
	defer up.Close()
	f.device("tailscale", up.URL)
	f.call("POST", "/nas/services/svc/login", `{"token":"example"}`, 200, nil)
	var peers struct{ Items []nas.Node }
	f.call("GET", "/nas/services/svc/peers", "", 200, &peers)
	if !auth.Load() || len(peers.Items) != 1 || peers.Items[0].ID != "peer-id" || !peers.Items[0].Online {
		t.Fatal(peers)
	}
}
