//go:build openlist_real && openlist_embedded

package runtime_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	rt "github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/httpapi"
)

func TestLinkedCore(t *testing.T) {
	var playback = make(chan string, 1)
	httpapi.NativeLaunch = func(url string, at int64) bool {
		playback <- url
		return at == 1234
	}
	defer func() { httpapi.NativeLaunch = nil }()
	dir := t.TempDir()
	r, err := rt.Start(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	for until := time.Now().Add(60 * time.Second); time.Now().Before(until) && r.Health().State == "starting"; {
		time.Sleep(100 * time.Millisecond)
	}
	if r.Health().State != "ready" {
		t.Fatal(r.Health())
	}
	q, _ := http.NewRequest("GET", r.Info.BaseURL+"/sites/local/me", nil)
	q.Header.Set("Authorization", "Bearer "+r.Info.Token)
	resp, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result struct{ Data struct{ Username string } }
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&result) != nil || result.Data.Username == "" {
		t.Fatalf("account check failed: %d", resp.StatusCode)
	}
	// Exercise both APIs through the actual Local driver, including a seek.
	const folder = "/本机文件"
	if err := os.WriteFile(filepath.Join(dir, "OpenList", "Files", "sample.mp4"), []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	read := func(path, span string, status int) []byte {
		t.Helper()
		rq, _ := http.NewRequest("GET", r.Info.BaseURL+path, nil)
		rq.Header.Set("Authorization", "Bearer "+r.Info.Token)
		if span != "" {
			rq.Header.Set("Range", span)
		}
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("%s returned %d: %v", path, res.StatusCode, err)
		}
		return data
	}
	if !strings.Contains(string(read("/files?siteId=local&path=/", "", 200)), folder) {
		t.Fatal("missing managed storage")
	}
	var page struct {
		Data struct{ Items []struct{ ID, Name string } }
	}
	if err := json.Unmarshal(read("/files?siteId=local&path="+folder, "", 200), &page); err != nil || len(page.Data.Items) != 1 || page.Data.Items[0].Name != "sample.mp4" {
		t.Fatal("private file missing", err)
	}
	if string(read("/files/"+page.Data.Items[0].ID+"/content", "bytes=3-6", 206)) != "3456" {
		t.Fatal("invalid range data")
	}
	if _, err := os.Stat(filepath.Join(dir, "OpenList", "data.db")); err != nil {
		t.Fatal(err)
	}

	const prefix = "/sites/local/storages"
	if !strings.Contains(string(read("/sites/local/drivers", "", 200)), "WebDav") {
		t.Fatal("missing driver")
	}
	if strings.Contains(string(read(prefix, "", 200)), dir) {
		t.Fatal("private path exposed")
	}
	const body = `{"driver":"WebDav","mountPath":"/云盘","enabled":true,"options":{"address":"https://127.0.0.1:1","username":"test"},"secrets":{"password":"private-test-password"}}`
	change := func(method, path, raw, rev string, want int) []byte {
		t.Helper()
		rq, _ := http.NewRequest(method, r.Info.BaseURL+path, strings.NewReader(raw))
		rq.Header.Set("Authorization", "Bearer "+r.Info.Token)
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("Idempotency-Key", method+path+rev)
		if rev != "" {
			rq.Header.Set("If-Match", `"`+rev+`"`)
		}
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want || strings.Contains(string(data), "private-test-password") {
			t.Fatalf("storage %s returned %d", method, res.StatusCode)
		}
		return data
	}
	var ticket struct{ Data struct{ ID string } }
	if err := json.Unmarshal(change("POST", "/player", `{"fileId":"`+page.Data.Items[0].ID+`","positionMs":1234}`, "", 200), &ticket); err != nil || ticket.Data.ID == "" {
		t.Fatal("missing player session")
	}
	link := <-playback
	if !strings.HasPrefix(link, strings.TrimSuffix(r.Info.BaseURL, "/v1")+"/stream/") || strings.Contains(link, r.Info.Token) {
		t.Fatal("invalid player link")
	}
	checkStream := func(want int) {
		t.Helper()
		req, _ := http.NewRequest("GET", link, nil)
		req.Header.Set("Range", "bytes=3-6")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal("playback request failed")
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want || want == 206 && string(body) != "3456" {
			t.Fatal("invalid native response", res.StatusCode)
		}
	}
	checkStream(206)
	change("DELETE", "/player", "", "stale", 412)
	httpapi.NativeProgress(link, 42000, 90000, 0)
	prog := "/media/" + page.Data.Items[0].ID + "/progress"
	for i := 0; i < 100 && !strings.Contains(string(read(prog, "", 200)), `"positionMs":42000`); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	change("DELETE", "/player", "", ticket.Data.ID, 200)
	httpapi.NativeProgress(link, 50000, 90000, 1)
	if !strings.Contains(string(read(prog, "", 200)), `"positionMs":42000`) {
		t.Fatal("missing or stale native position")
	}
	checkStream(403)
	var mounted struct {
		Data struct {
			ID, Rev string
			Managed bool
		}
	}
	if err := json.Unmarshal(change("POST", prefix, body, "", 201), &mounted); err != nil || !mounted.Data.Managed {
		t.Fatal("failed to create managed WebDAV", err)
	}
	path := prefix + "/" + mounted.Data.ID
	if strings.Contains(string(read(path, "", 200)), "private-test-password") {
		t.Fatal("leaked credentials")
	}
	if !strings.Contains(string(read("/files?siteId=local&path=/", "", 200)), "云盘") {
		t.Fatal("missing mount")
	}
	change("DELETE", path, "", "stale", 412)
	if err := json.Unmarshal(change("PUT", path, strings.Replace(body, "private-test-password", "replacement", 1), mounted.Data.Rev, 200), &mounted); err != nil {
		t.Fatal(err)
	}
	change("DELETE", path, "", mounted.Data.Rev, 200)
	if strings.Contains(string(read("/files?siteId=local&path=/", "", 200)), "云盘") {
		t.Fatal("stale folder after detach")
	}
	const backup = `{"driver":"WebDav","mount_path":"/恢复","addition":"{\"address\":\"https://127.0.0.1:1\",\"root_folder_path\":\"/Photos\",\"username\":\"demo\",\"password\":\"private-test-password\"}"}`
	const restore = "/sites/local/restore"
	if err := json.Unmarshal(change("POST", restore, backup, "first", 201), &mounted); err != nil || !mounted.Data.Managed {
		t.Fatal("restore failed")
	}
	change("POST", restore, backup, "second", 409)
	change("POST", restore, strings.Replace(backup, "WebDav", "Local", 1), "third", 422)
	path = prefix + "/" + mounted.Data.ID
	change("PUT", path, backup, "obsolete", 412)
	if err := json.Unmarshal(change("PUT", path, `{"cacheMinutes":45}`, mounted.Data.Rev, 200), &mounted); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(read(path, "", 200)), `"cacheMinutes":"45"`) {
		t.Fatal("policy not persisted")
	}
	change("PUT", path, strings.Replace(backup, "/恢复", "/其他", 1), mounted.Data.Rev, 422)
	change("PUT", path, `{"enabled":false}`, mounted.Data.Rev, 200)
	if !strings.Contains(string(read(path, "", 200)), `"disabled"`) {
		t.Fatal("disable failed")
	}
	if err := json.Unmarshal(read(path, "", 200), &mounted); err != nil {
		t.Fatal(err)
	}
	change("PUT", path, `{"enabled":true}`, mounted.Data.Rev, 200)
	if err := json.Unmarshal(read(path, "", 200), &mounted); err != nil {
		t.Fatal(err)
	}
	change("DELETE", path, "", mounted.Data.Rev, 200)

	// P1-01 real embedded OpenList admin extensions verification.
	var meAccount struct {
		Data struct {
			Role  string `json:"role"`
			Admin bool   `json:"admin"`
		}
	}
	if err := json.Unmarshal(read("/sites/local/me", "", 200), &meAccount); err != nil || !meAccount.Data.Admin || meAccount.Data.Role != "admin" {
		t.Fatalf("local /me must report admin: %+v (%v)", meAccount.Data, err)
	}
	driversRaw := string(read("/sites/local/drivers", "", 200))
	if !strings.Contains(driversRaw, "unsupportedReason") || !strings.Contains(driversRaw, `"guide"`) {
		t.Fatal("drivers missing unsupportedReason or guide")
	}

	var usersPage struct {
		Data struct {
			Items []struct {
				ID, Rev, Username, Role string
			}
		}
	}
	if err := json.Unmarshal(read("/sites/local/users", "", 200), &usersPage); err != nil || len(usersPage.Data.Items) == 0 {
		t.Fatalf("local users list failed: %v", err)
	}
	for _, u := range usersPage.Data.Items {
		if u.Role == "admin" {
			change("PUT", "/sites/local/users/"+u.ID, `{"username":"`+u.Username+`","basePath":"/","disabled":true,"permissions":[]}`, u.Rev, 409)
			change("DELETE", "/sites/local/users/"+u.ID, "", u.Rev, 409)
		}
	}
	var createdUser struct {
		Data struct {
			ID, Rev     string
			Permissions []string
		}
	}
	if err := json.Unmarshal(change("POST", "/sites/local/users", `{"username":"linked_member","password":"linked-user-secret","basePath":"/","disabled":false,"permissions":["webdav_read"]}`, "create-linked-user", 201), &createdUser); err != nil || createdUser.Data.ID == "" {
		t.Fatalf("create local user failed: %v", err)
	}
	if err := json.Unmarshal(change("PUT", "/sites/local/users/"+createdUser.Data.ID, `{"username":"linked_member","basePath":"/","disabled":false,"permissions":["webdav_read","share"]}`, createdUser.Data.Rev, 200), &createdUser); err != nil || len(createdUser.Data.Permissions) != 2 {
		t.Fatalf("update local user failed: %v", err)
	}
	change("DELETE", "/sites/local/users/"+createdUser.Data.ID, "", createdUser.Data.Rev, 200)

	var createdMeta struct {
		Data struct {
			ID, Rev     string
			HasPassword bool
		}
	}
	metaRaw := change("POST", "/sites/local/metas", `{"path":"/本机文件","password":"linked-meta-secret","passwordSub":true,"write":false,"readme":"Linked README"}`, "create-linked-meta", 201)
	if strings.Contains(string(metaRaw), "linked-meta-secret") {
		t.Fatal("real OpenList meta leaked password")
	}
	if err := json.Unmarshal(metaRaw, &createdMeta); err != nil || !createdMeta.Data.HasPassword {
		t.Fatalf("create local meta failed: %v", err)
	}
	if err := json.Unmarshal(change("PUT", "/sites/local/metas/"+createdMeta.Data.ID, `{"path":"/本机文件","passwordSub":true,"write":false,"readme":"Linked README v2"}`, createdMeta.Data.Rev, 200), &createdMeta); err != nil || !createdMeta.Data.HasPassword {
		t.Fatalf("meta update lost password: %v", err)
	}
	change("DELETE", "/sites/local/metas/"+createdMeta.Data.ID, "", createdMeta.Data.Rev, 200)

	var settingsSnap struct {
		Data struct {
			Rev   string
			Items []struct {
				Key      string
				Value    string
				Writable bool
				Redacted bool
			}
		}
	}
	if err := json.Unmarshal(read("/sites/local/site-settings", "", 200), &settingsSnap); err != nil || settingsSnap.Data.Rev == "" {
		t.Fatalf("local site-settings failed: %v", err)
	}
	tokenRedacted := false
	for _, it := range settingsSnap.Data.Items {
		if it.Key == "token" && it.Redacted && !it.Writable && it.Value == "" {
			tokenRedacted = true
		}
	}
	if !tokenRedacted {
		t.Fatal("real OpenList token setting was not redacted")
	}
	change("PUT", "/sites/local/site-settings", `{"items":[{"key":"site_title","value":"OpenList Linked"}]}`, settingsSnap.Data.Rev, 200)
	if !strings.Contains(string(read("/sites/local/site-settings", "", 200)), "OpenList Linked") {
		t.Fatal("real OpenList site_title update did not persist")
	}

	// P0-R1 & P0-R2: full 94 official drivers parity + offline tools + non-allowlisted restore + reload.
	assertFullDriverParityAndRestore(t, r.Info.BaseURL, r.Info.Token)
}

func TestDriverRegistryParity(t *testing.T) {
	// Embedded OpenList is process-global; run parity assertions when invoked standalone.
	dir := t.TempDir()
	r, err := rt.Start(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	for until := time.Now().Add(60 * time.Second); time.Now().Before(until) && r.Health().State == "starting"; {
		time.Sleep(100 * time.Millisecond)
	}
	if r.Health().State != "ready" {
		t.Fatal(r.Health())
	}
	assertFullDriverParityAndRestore(t, r.Info.BaseURL, r.Info.Token)
}
