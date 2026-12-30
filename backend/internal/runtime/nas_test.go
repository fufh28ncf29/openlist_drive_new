//go:build !openlist_embedded

package runtime_test

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/diagnostics"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/nas"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/secrets"
)

func (f *fixture) device(kind, base string) nas.Device {
	f.t.Helper()
	body := fmt.Sprintf(`{"name":"home","services":[{"id":"svc","kind":%q,"endpoints":[{"id":"main","kind":"lan","url":%q,"priority":0}]}],"mappings":[{"containerPath":"/mnt","sharePath":"/volume1","remote":{"siteId":%q,"path":"/media"}}]}`, kind, base, f.site)
	var d nas.Device
	for range 2 {
		q := req(f.app.Info, "POST", "/nas/devices", body)
		q.Header.Set("Idempotency-Key", "device")
		raw, _ := check(f.t, q, 201)
		var next nas.Device
		if json.Unmarshal(raw, &next) != nil || next.ID == "" || d.ID != "" && d.ID != next.ID {
			f.t.Fatal("device replay")
		}
		d = next
	}
	f.call("POST", "/nas/devices", body, 422, nil)
	f.call("GET", "/nas/devices/"+d.ID, "", 200, nil)
	var route nas.Route
	f.call("POST", "/nas/services/svc/probe", "", 200, &route)
	if !route.Online || route.Endpoint == nil || *route.Endpoint != "main" {
		f.t.Fatal(route)
	}
	return d
}
func TestNASDSM(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var stops atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/webapi/query.cgi" {
			fmt.Fprint(w, `{"success":true}`)
			return
		}
		if r.URL.Path != "/webapi/entry.cgi" || r.Method != "POST" || r.URL.RawQuery != "" {
			t.Error("DSM route")
			w.WriteHeader(404)
			return
		}
		method := r.FormValue("method")
		if method != "login" && r.FormValue("_sid") != "private-session" {
			w.WriteHeader(403)
			return
		}
		switch method {
		case "login":
			if r.FormValue("otp_code") != "123456" {
				fmt.Fprint(w, `{"success":false,"error":{"code":403}}`)
				return
			}
			fmt.Fprint(w, `{"success":true,"data":{"sid":"private-session"}}`)
		case "load_info":
			fmt.Fprint(w, `{"success":true,"data":{"volumes":[{"id":"volume1","size":{"total":"100","used":30}}],"disks":[{"id":"disk1","temp":"38"}]}}`)
		case "list":
			fmt.Fprint(w, `{"success":true,"data":{"containers":[{"id":"box","name":"test","running":true,"image":"example"}]}}`)
		case "stop":
			if r.FormValue("name") != "test" {
				t.Error("target")
			}
			stops.Add(1)
			fmt.Fprint(w, `{"success":true}`)
		case "logout":
			fmt.Fprint(w, `{"success":true}`)
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	d := f.device("dsm", server.URL)
	const service = "/nas/services/svc/"
	var auth nas.Auth
	f.call("POST", service+"login", `{"username":"me","password":"hidden"}`, 200, &auth)
	if auth.State != "otpRequired" {
		t.Fatal(auth)
	}
	f.call("GET", service+"storage", "", 403, nil)
	f.call("POST", service+"login", `{"username":"me","password":"hidden","otp":"123456"}`, 200, &auth)
	var h nas.Health
	f.call("GET", service+"storage", "", 200, &h)
	if len(h.Volumes) != 1 || h.Volumes[0].Free != "70" || len(h.Disks) != 1 || *h.Disks[0].Temperature != 38 {
		t.Fatal(h)
	}
	var list struct{ Items []nas.Container }
	f.call("GET", service+"containers", "", 200, &list)
	if len(list.Items) != 1 {
		t.Fatal(list)
	}
	endpoint := service + "containers/box/actions"
	f.call("POST", endpoint, `{"action":"stop","rev":"old"}`, 422, nil)
	f.call("POST", endpoint, `{"action":"stop","rev":"old","confirmImpact":true}`, 412, nil)
	f.run(endpoint, fmt.Sprintf(`{"action":"stop","rev":%q,"confirmImpact":true}`, list.Items[0].Rev))
	if stops.Load() != 1 {
		t.Fatal(stops.Load())
	}
	f.call("POST", service+"logout", "", 200, nil)
	f.call("GET", service+"storage", "", 403, nil)
	path := "/nas/devices/" + d.ID
	f.call("DELETE", path, "", 428, nil)
	for _, rev := range []string{"stale", d.Rev} {
		q := req(f.app.Info, "DELETE", path, "")
		q.Header.Set("If-Match", fmt.Sprintf("%q", rev))
		want := 412
		if rev == d.Rev {
			want = 200
		}
		check(t, q, want)
	}
	f.call("GET", path, "", 404, nil)
}

func TestNASRememberVaultPersistence(t *testing.T) {
	key, _ := aes.NewCipher(bytes.Repeat([]byte{99}, 32))
	a, _ := cipher.NewGCMWithRandomNonce(key)
	secrets.Install(testVault{a})
	defer secrets.Install(nil)
	f := fixtureAt(t, t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/webapi/query.cgi" {
			fmt.Fprint(w, `{"success":true}`)
			return
		}
		method := r.FormValue("method")
		if method == "login" {
			if r.FormValue("account") != "admin" || r.FormValue("passwd") != "secret-pass" {
				fmt.Fprint(w, `{"success":false,"error":{"code":400}}`)
				return
			}
			fmt.Fprint(w, `{"success":true,"data":{"sid":"saved-sid","synotoken":"tok1"}}`)
			return
		}
		if r.FormValue("_sid") != "saved-sid" {
			w.WriteHeader(403)
			return
		}
		switch method {
		case "load_info":
			fmt.Fprint(w, `{"success":true,"data":{"volumes":[{"id":"vol1","size":{"total":"200","used":50}}],"disks":[]}}`)
		case "logout":
			fmt.Fprint(w, `{"success":true}`)
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	d := f.device("dsm", server.URL)
	var auth nas.Auth
	f.call("POST", "/nas/services/svc/login", `{"username":"admin","password":"secret-pass","remember":true}`, 200, &auth)
	if auth.State != "authenticated" {
		t.Fatal(auth)
	}
	var dev nas.Device
	f.call("GET", "/nas/devices/"+d.ID, "", 200, &dev)
	if len(dev.Routes) != 1 || !dev.Routes[0].Authenticated || !dev.Routes[0].HasSavedCreds || dev.Routes[0].Username != "admin" {
		t.Fatalf("unexpected route state: %+v", dev.Routes)
	}
	// Restart backend: saved NAS credentials must auto-reconnect on storage call.
	f.restart()
	var h nas.Health
	f.call("GET", "/nas/services/svc/storage", "", 200, &h)
	if len(h.Volumes) != 1 || h.Volumes[0].Free != "150" {
		t.Fatalf("auto-reconnect failed after restart: %+v", h)
	}
	// Explicit logout must wipe saved credentials so restart requires fresh login.
	f.call("POST", "/nas/services/svc/logout", "", 200, nil)
	f.restart()
	f.call("GET", "/nas/services/svc/storage", "", 403, nil)
}
func TestNASDownloads(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var tag atomic.Value
	var adds, deletes atomic.Int32
	var gone atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/version":
			fmt.Fprint(w, "v5.1.0")
			return
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "private-session", Path: "/"})
			fmt.Fprint(w, "Ok.")
			return
		}
		if c, err := r.Cookie("SID"); err != nil || c.Value != "private-session" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/v2/torrents/add":
			if r.FormValue("savepath") != "/mnt/sub" || !strings.Contains(r.FormValue("urls"), "private-query") {
				t.Error("mapping")
			}
			tag.Store(r.FormValue("tags"))
			adds.Add(1)
			fmt.Fprint(w, "Ok.")
		case "/api/v2/torrents/info":
			if gone.Load() {
				fmt.Fprint(w, "[]")
				return
			}
			fmt.Fprintf(w, `[{"hash":"abcd","tags":%q,"state":"downloading","completed":56,"size":100}]`, tag.Load())
		case "/api/v2/torrents/delete":
			if r.FormValue("deleteFiles") != "false" || r.FormValue("hashes") != "abcd" {
				t.Error("unsafe delete")
			}
			deletes.Add(1)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	f.device("qbittorrent", server.URL)
	f.call("POST", "/nas/services/svc/login", `{"username":"me","password":"private-password"}`, 200, nil)
	body := fmt.Sprintf(`{"engine":"qbittorrent","serviceId":"svc","urls":["https://example.invalid/file?key=private-query"],"destination":{"siteId":%q,"path":"/media/sub"}}`, f.site)
	f.call("POST", "/downloads", strings.Replace(body, "/media/sub", "/media2", 1), 403, nil)
	var job jobs.Job
	for range 2 {
		q := req(f.app.Info, "POST", "/downloads", body)
		q.Header.Set("Idempotency-Key", "add")
		raw, _ := check(t, q, 202)
		if json.Unmarshal(raw, &job) != nil {
			t.Fatal("job")
		}
		f.wait(job.ID)
	}
	q := req(f.app.Info, "POST", "/downloads", strings.Replace(body, "/sub", "/other", 1))
	q.Header.Set("Idempotency-Key", "add")
	check(t, q, 409)
	var batch struct{ Items []nas.Download }
	f.call("GET", "/downloads?serviceId=svc", "", 200, &batch)
	if adds.Load() != 1 || len(batch.Items) != 1 || batch.Items[0].Progress.Done != "56" || batch.Items[0].Job != job.ID {
		t.Fatal(batch)
	}
	d := batch.Items[0]
	endpoint := "/downloads/" + d.ID
	gone.Store(true)
	f.call("GET", endpoint, "", 200, &d)
	if d.State != "unknown" {
		t.Fatal(d)
	}
	gone.Store(false)
	f.call("GET", endpoint, "", 200, &d)
	f.call("POST", endpoint+"/actions", fmt.Sprintf(`{"rev":%q,"action":"remove","deleteData":true}`, d.Rev), 422, nil)
	f.run(endpoint+"/actions", fmt.Sprintf(`{"rev":%q,"action":"remove"}`, d.Rev))
	if deletes.Load() != 1 {
		t.Fatal("delete")
	}
	f.checkDiagnostics()
	f.restart()
	f.call("GET", endpoint, "", 403, nil)
	f.call("POST", "/nas/services/svc/login", `{"username":"me","password":"private-password"}`, 200, nil)
	f.call("GET", endpoint, "", 200, &d)
	if d.State != "removed" {
		t.Fatal("lost state")
	}
}
func (f *fixture) checkDiagnostics() {
	t := f.t
	t.Helper()
	f.call("GET", "/diagnostics/logs?level=info", "", 200, nil)
	f.call("GET", "/diagnostics/audit", "", 200, nil)
	f.call("POST", "/diagnostics/export", `{"includeLogs":true}`, 422, nil)
	j := f.run("/diagnostics/export", `{"includeLogs":true,"includeAudit":true}`)
	if j.Artifact == nil || j.Artifact.Mime != "application/zip" {
		t.Fatal(j.Artifact)
	}
	url := "/artifacts/" + j.Artifact.ID
	q := req(f.app.Info, "GET", url, "")
	q.Header.Del("Authorization")
	check(t, q, 401)
	res, err := client.Do(req(f.app.Info, "GET", url, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != 2 {
		t.Fatal(err)
	}
	for _, file := range z.File {
		stream, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(stream)
		stream.Close()
		if err != nil || !json.Valid(b) || bytes.Contains(b, []byte("private-")) || bytes.Contains(b, []byte("example.invalid")) || !bytes.Contains(b, []byte("download.add")) {
			t.Fatal("unsafe or empty archive")
		}
	}
	f.call("DELETE", url, "", 200, nil)
}
func TestNASCache(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	dir := filepath.Join(f.home, "staging")
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{"upload-1", "media-234", "drive-1", "original"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
		if name != "drive-1" {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	var c diagnostics.Cache
	f.call("GET", "/cache", "", 200, &c)
	if c.Temporary != "3" {
		t.Fatal(c)
	}
	f.call("POST", "/cache/clear", `{"kinds":["uploads"]}`, 422, nil)
	f.run("/cache/clear", `{"kinds":["temporary","thumbnail","metadata"]}`)
	for _, name := range []string{"upload-1", "media-234", "drive-1", "original"} {
		_, err := os.Stat(filepath.Join(dir, name))
		if os.IsNotExist(err) != (name == "media-234") {
			t.Fatal(name, err)
		}
	}
}
