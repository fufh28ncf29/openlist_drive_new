//go:build !openlist_embedded

package runtime_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	rt "github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
)

type fakeAdminUpstream struct {
	mu       sync.Mutex
	tokens   map[string]uint
	users    map[uint]map[string]any
	nextUser uint
	metas    map[uint]map[string]any
	nextMeta uint
	settings map[string]map[string]any
}

func newFakeAdminUpstream(t *testing.T) (*httptest.Server, *fakeAdminUpstream) {
	t.Helper()
	st := &fakeAdminUpstream{
		tokens: map[string]uint{
			"tok-admin":  1,
			"tok-guest":  2,
			"tok-viewer": 3,
		},
		users: map[uint]map[string]any{
			1: {"id": uint(1), "username": "admin", "password": "admin-secret-password", "base_path": "/", "role": 2, "disabled": false, "permission": int32(65535), "otp": false},
			2: {"id": uint(2), "username": "guest", "password": "", "base_path": "/", "role": 1, "disabled": false, "permission": int32(0), "otp": false},
			3: {"id": uint(3), "username": "viewer", "password": "viewer-password", "base_path": "/public", "role": 0, "disabled": false, "permission": int32(256), "otp": false},
		},
		nextUser: 4,
		metas:    map[uint]map[string]any{},
		nextMeta: 1,
		settings: map[string]map[string]any{
			"version":          {"key": "version", "value": "v4.0.0-test", "help": "", "type": "string", "options": "", "group": 1, "flag": 2, "index": 0},
			"site_title":       {"key": "site_title", "value": "OpenList", "help": "站点名称", "type": "string", "options": "", "group": 1, "flag": 0, "index": 1},
			"pagination_type":  {"key": "pagination_type", "value": "all", "help": "", "type": "select", "options": "all,pagination,load_more", "group": 1, "flag": 0, "index": 2},
			"package_download": {"key": "package_download", "value": "true", "help": "", "type": "bool", "options": "", "group": 4, "flag": 0, "index": 1},
			"token":            {"key": "token", "value": "upstream-private-token-999", "help": "", "type": "string", "options": "", "group": 0, "flag": 1, "index": 0},
			"api_secret_key":   {"key": "api_secret_key", "value": "secret-key-xyz", "help": "", "type": "string", "options": "", "group": 4, "flag": 0, "index": 3},
			"customize_head":   {"key": "customize_head", "value": "<script>evil()</script>", "help": "", "type": "text", "options": "", "group": 4, "flag": 1, "index": 2},
		},
	}
	drivers := map[string]any{
		"Local": map[string]any{
			"additional": []map[string]any{
				{"name": "root_folder_path", "type": "string", "required": true, "default": "", "options": "", "help": "本地路径"},
			},
		},
		"WebDav": map[string]any{
			"additional": []map[string]any{
				{"name": "address", "type": "string", "required": true, "default": "", "options": "", "help": "HTTPS WebDAV 地址"},
				{"name": "username", "type": "string", "required": true, "default": "", "options": "", "help": ""},
				{"name": "password", "type": "string", "required": true, "default": "", "options": "", "help": "专用应用密码"},
			},
		},
		"Crypt": map[string]any{
			"additional": []map[string]any{
				{"name": "remote_path", "type": "string", "required": true, "default": "", "options": "", "help": "密文源目录"},
				{"name": "password", "type": "string", "required": true, "default": "", "options": "", "help": "主密码"},
			},
		},
		"Quark": map[string]any{
			"additional": []map[string]any{
				{"name": "cookie", "type": "string", "required": true, "default": "", "options": "", "help": "网页 Cookie"},
			},
		},
		"ExperimentalDriver": map[string]any{
			"additional": []map[string]any{
				{"name": "endpoint", "type": "string", "required": true, "default": "", "options": "", "help": ""},
			},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := func(code int, data any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "data": data})
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		uid, ok := st.tokens[r.Header.Get("Authorization")]
		if !ok {
			send(401, nil)
			return
		}
		actor := st.users[uid]
		isAdmin := actor["role"] == 2
		if strings.HasPrefix(r.URL.Path, "/api/admin/") && !isAdmin {
			send(403, nil)
			return
		}
		switch r.URL.Path {
		case "/api/me":
			send(200, map[string]any{
				"id":         actor["id"],
				"username":   actor["username"],
				"role":       actor["role"],
				"base_path":  actor["base_path"],
				"permission": actor["permission"],
			})
		case "/api/admin/driver/names":
			send(200, []string{"Local", "WebDav", "Crypt", "Quark", "ExperimentalDriver"})
		case "/api/admin/driver/list":
			send(200, drivers)
		case "/api/public/offline_download_tools":
			send(200, []string{"SimpleHttp", "aria2"})
		case "/api/admin/storage/list":
			send(200, map[string]any{"content": []map[string]any{}, "total": 0})
		case "/api/admin/storage/load_all":
			send(200, nil)
		case "/api/admin/user/list":
			list := make([]map[string]any, 0, len(st.users))
			for id := uint(1); id < st.nextUser; id++ {
				if u, ok := st.users[id]; ok {
					list = append(list, u)
				}
			}
			send(200, map[string]any{"content": list, "total": len(list)})
		case "/api/admin/user/get":
			id, _ := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64)
			if u, ok := st.users[uint(id)]; ok {
				send(200, u)
			} else {
				send(404, nil)
			}
		case "/api/admin/user/create":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := st.nextUser
			st.nextUser++
			body["id"] = id
			body["role"] = 0
			st.users[id] = body
			send(200, map[string]any{"id": id})
		case "/api/admin/user/update":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := uint(body["id"].(float64))
			old, ok := st.users[id]
			if !ok {
				send(404, nil)
				return
			}
			if pwd, _ := body["password"].(string); pwd == "" {
				body["password"] = old["password"]
			}
			body["id"] = id
			body["role"] = old["role"]
			st.users[id] = body
			send(200, map[string]any{})
		case "/api/admin/user/delete":
			id, _ := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64)
			delete(st.users, uint(id))
			send(200, map[string]any{})
		case "/api/admin/meta/list":
			list := make([]map[string]any, 0, len(st.metas))
			for id := uint(1); id < st.nextMeta; id++ {
				if m, ok := st.metas[id]; ok {
					list = append(list, m)
				}
			}
			send(200, map[string]any{"content": list, "total": len(list)})
		case "/api/admin/meta/get":
			id, _ := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64)
			if m, ok := st.metas[uint(id)]; ok {
				send(200, m)
			} else {
				send(404, nil)
			}
		case "/api/admin/meta/create":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := st.nextMeta
			st.nextMeta++
			body["id"] = id
			st.metas[id] = body
			send(200, map[string]any{"id": id})
		case "/api/admin/meta/update":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := uint(body["id"].(float64))
			if _, ok := st.metas[id]; !ok {
				send(404, nil)
				return
			}
			body["id"] = id
			st.metas[id] = body
			send(200, map[string]any{})
		case "/api/admin/meta/delete":
			id, _ := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64)
			delete(st.metas, uint(id))
			send(200, map[string]any{})
		case "/api/admin/setting/list":
			list := make([]map[string]any, 0, len(st.settings))
			for _, v := range st.settings {
				list = append(list, v)
			}
			send(200, list)
		case "/api/admin/setting/save":
			var body []map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, item := range body {
				key, _ := item["key"].(string)
				if old, ok := st.settings[key]; ok {
					old["value"] = item["value"]
				}
			}
			send(200, map[string]any{})
		default:
			send(404, nil)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, st
}

func addRemoteSiteWithToken(t *testing.T, b rt.Bootstrap, name, baseURL, token string) string {
	t.Helper()
	q := req(b, "POST", "/sites", `{"name":"`+name+`","kind":"remote","baseUrl":"`+baseURL+`"}`)
	q.Header.Set("Idempotency-Key", "add-"+name+"-"+token)
	raw, _ := check(t, q, 201)
	var site struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &site); err != nil || site.ID == "" {
		t.Fatal("failed to create site")
	}
	q = req(b, "POST", "/sites/"+site.ID+"/login", `{"token":"`+token+`"}`)
	q.Header.Set("Idempotency-Key", "login-"+site.ID+"-"+token)
	check(t, q, 200)
	return site.ID
}

func TestAdminRejectsNonAdminUsers(t *testing.T) {
	srv, _ := newFakeAdminUpstream(t)
	b := start(t).Info

	q := req(b, "POST", "/sites", `{"name":"nonadmin-site","kind":"remote","baseUrl":"`+srv.URL+`"}`)
	q.Header.Set("Idempotency-Key", "add-nonadmin-site")
	raw, _ := check(t, q, 201)
	var site struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &site); err != nil || site.ID == "" {
		t.Fatal("failed to create site")
	}
	siteID := site.ID

	for _, tc := range []struct {
		name     string
		token    string
		wantRole string
	}{
		{"general", "tok-viewer", "general"},
		{"guest", "tok-guest", "guest"},
	} {
		q = req(b, "POST", "/sites/"+siteID+"/login", `{"token":"`+tc.token+`"}`)
		q.Header.Set("Idempotency-Key", "login-"+tc.name)
		check(t, q, 200)

		raw, _ := check(t, req(b, "GET", "/sites/"+siteID+"/me", ""), 200)
		var me openlist.Account
		if err := json.Unmarshal(raw, &me); err != nil || me.Role != tc.wantRole || me.Admin {
			t.Fatalf("%s me mismatch: %+v (%v)", tc.name, me, err)
		}
		for _, ep := range []string{"/drivers", "/storages", "/users", "/metas", "/site-settings"} {
			check(t, req(b, "GET", "/sites/"+siteID+ep, ""), 403)
		}
		q := req(b, "POST", "/sites/"+siteID+"/users", `{"username":"x","password":"password123","basePath":"/","permissions":[]}`)
		q.Header.Set("Idempotency-Key", "nonadmin-user-"+tc.name)
		check(t, q, 403)
		q = req(b, "POST", "/sites/"+siteID+"/metas", `{"path":"/x"}`)
		q.Header.Set("Idempotency-Key", "nonadmin-meta-"+tc.name)
		check(t, q, 403)
		q = req(b, "PUT", "/sites/"+siteID+"/site-settings", `{"items":[{"key":"site_title","value":"hack"}]}`)
		q.Header.Set("If-Match", `"any"`)
		check(t, q, 403)
	}
}

func TestAdminUsersPermissionsAndAntiLockout(t *testing.T) {
	srv, up := newFakeAdminUpstream(t)
	b := start(t).Info
	siteID := addRemoteSiteWithToken(t, b, "remote-admin", srv.URL, "tok-admin")

	// /me reports admin=true and role="admin".
	raw, _ := check(t, req(b, "GET", "/sites/"+siteID+"/me", ""), 200)
	var me openlist.Account
	if err := json.Unmarshal(raw, &me); err != nil || !me.Admin || me.Role != "admin" || me.BasePath != "/" {
		t.Fatalf("unexpected admin /me: %+v (%v)", me, err)
	}

	// List users must never leak passwords.
	raw, _ = check(t, req(b, "GET", "/sites/"+siteID+"/users", ""), 200)
	if strings.Contains(string(raw), "admin-secret-password") || strings.Contains(string(raw), "viewer-password") {
		t.Fatal("user list leaked password")
	}
	var page struct {
		Items []openlist.AdminUser `json:"items"`
	}
	if err := json.Unmarshal(raw, &page); err != nil || len(page.Items) != 3 {
		t.Fatalf("unexpected users list: %s", string(raw))
	}
	var adminUser, guestUser openlist.AdminUser
	for _, u := range page.Items {
		if u.Role == "admin" {
			adminUser = u
		}
		if u.Role == "guest" {
			guestUser = u
		}
	}

	// Anti-lockout: cannot disable admin, narrow admin basePath, delete admin, or delete/rename guest.
	q := req(b, "PUT", "/sites/"+siteID+"/users/"+adminUser.ID, `{"username":"admin","basePath":"/","disabled":true,"permissions":["write"]}`)
	q.Header.Set("If-Match", `"`+adminUser.Rev+`"`)
	check(t, q, 409)

	q = req(b, "PUT", "/sites/"+siteID+"/users/"+adminUser.ID, `{"username":"admin","basePath":"/narrow","disabled":false,"permissions":["write"]}`)
	q.Header.Set("If-Match", `"`+adminUser.Rev+`"`)
	check(t, q, 409)

	q = req(b, "DELETE", "/sites/"+siteID+"/users/"+adminUser.ID, "")
	q.Header.Set("If-Match", `"`+adminUser.Rev+`"`)
	check(t, q, 409)

	q = req(b, "DELETE", "/sites/"+siteID+"/users/"+guestUser.ID, "")
	q.Header.Set("If-Match", `"`+guestUser.Rev+`"`)
	check(t, q, 409)

	q = req(b, "PUT", "/sites/"+siteID+"/users/"+guestUser.ID, `{"username":"renamed-guest","basePath":"/","disabled":false,"permissions":[]}`)
	q.Header.Set("If-Match", `"`+guestUser.Rev+`"`)
	check(t, q, 422)

	// Create general user with specific permission bitmask.
	q = req(b, "POST", "/sites/"+siteID+"/users", `{"username":"alice","password":"alice-init-secret","basePath":"/family","disabled":false,"permissions":["write","webdav_read","share"]}`)
	q.Header.Set("Idempotency-Key", "create-alice")
	raw, hdr := check(t, q, 201)
	if strings.Contains(string(raw), "alice-init-secret") {
		t.Fatal("create response leaked password")
	}
	var alice openlist.AdminUser
	if err := json.Unmarshal(raw, &alice); err != nil || alice.Role != "general" || alice.BasePath != "/family" {
		t.Fatalf("bad created user: %+v", alice)
	}
	wantMask := int32((1 << 3) | (1 << 8) | (1 << 14))
	if alice.Permission != wantMask || hdr.Get("ETag") != `"`+alice.Rev+`"` {
		t.Fatalf("unexpected mask/etag: mask=%d want=%d etag=%s", alice.Permission, wantMask, hdr.Get("ETag"))
	}

	// Duplicate username -> 409; unknown permission -> 422.
	q = req(b, "POST", "/sites/"+siteID+"/users", `{"username":"ALICE","password":"password123","basePath":"/","permissions":[]}`)
	q.Header.Set("Idempotency-Key", "dup-alice")
	check(t, q, 409)

	q = req(b, "POST", "/sites/"+siteID+"/users", `{"username":"bob","password":"password123","basePath":"/","permissions":["root_shell"]}`)
	q.Header.Set("Idempotency-Key", "bad-perm")
	check(t, q, 422)

	// CAS precondition required (428) and mismatch (412).
	check(t, req(b, "PUT", "/sites/"+siteID+"/users/"+alice.ID, `{"username":"alice","basePath":"/family","disabled":false,"permissions":["copy"]}`), 428)
	q = req(b, "PUT", "/sites/"+siteID+"/users/"+alice.ID, `{"username":"alice","basePath":"/family","disabled":false,"permissions":["copy"]}`)
	q.Header.Set("If-Match", `"stale-rev"`)
	check(t, q, 412)

	// Update alice without password -> preserves upstream password and updates permissions.
	q = req(b, "PUT", "/sites/"+siteID+"/users/"+alice.ID, `{"username":"alice","basePath":"/family/photos","disabled":false,"permissions":["write","copy","remove"]}`)
	q.Header.Set("If-Match", `"`+alice.Rev+`"`)
	raw, _ = check(t, q, 200)
	if err := json.Unmarshal(raw, &alice); err != nil || alice.BasePath != "/family/photos" || alice.Permission != int32((1<<3)|(1<<6)|(1<<7)) {
		t.Fatalf("unexpected updated user: %+v", alice)
	}
	up.mu.Lock()
	uid, _ := strconv.ParseUint(alice.ID, 10, 64)
	if up.users[uint(uid)]["password"] != "alice-init-secret" {
		up.mu.Unlock()
		t.Fatal("updating user without password clobbered stored password")
	}
	up.mu.Unlock()

	// Delete alice succeeds with current rev.
	q = req(b, "DELETE", "/sites/"+siteID+"/users/"+alice.ID, "")
	q.Header.Set("If-Match", `"`+alice.Rev+`"`)
	check(t, q, 200)

	// Audit log recorded create/update/delete and leaked zero passwords.
	auditRaw, _ := check(t, req(b, "GET", "/diagnostics/audit", ""), 200)
	auditText := string(auditRaw)
	for _, want := range []string{"openlist.user.create", "openlist.user.update", "openlist.user.delete"} {
		if !strings.Contains(auditText, want) {
			t.Fatalf("missing audit action %s", want)
		}
	}
	if strings.Contains(auditText, "alice-init-secret") || strings.Contains(auditText, "admin-secret-password") {
		t.Fatal("audit log leaked password")
	}
}

func TestAdminMetasPasswordHandling(t *testing.T) {
	srv, up := newFakeAdminUpstream(t)
	b := start(t).Info
	siteID := addRemoteSiteWithToken(t, b, "remote-meta", srv.URL, "tok-admin")

	q := req(b, "POST", "/sites/"+siteID+"/metas", `{"path":"/private","password":"meta-secret-777","passwordSub":true,"write":true,"writeSub":false,"hide":"^\\.git$","hideSub":true,"readme":"Internal docs","readmeSub":false,"header":"Notice","headerSub":true}`)
	q.Header.Set("Idempotency-Key", "meta-create")
	raw, hdr := check(t, q, 201)
	if strings.Contains(string(raw), "meta-secret-777") {
		t.Fatal("meta create leaked password")
	}
	var m openlist.AdminMeta
	if err := json.Unmarshal(raw, &m); err != nil || !m.HasPassword || !m.PasswordSub || !m.Write || hdr.Get("ETag") != `"`+m.Rev+`"` {
		t.Fatalf("bad meta: %+v", m)
	}

	// Duplicate path -> 409.
	q = req(b, "POST", "/sites/"+siteID+"/metas", `{"path":"/private"}`)
	q.Header.Set("Idempotency-Key", "meta-dup")
	check(t, q, 409)

	// Update without password preserves existing password on upstream.
	q = req(b, "PUT", "/sites/"+siteID+"/metas/"+m.ID, `{"path":"/private","passwordSub":true,"write":false,"writeSub":false,"hide":"^\\.git$","hideSub":true,"readme":"Updated docs","readmeSub":true,"header":"Notice","headerSub":true}`)
	q.Header.Set("If-Match", `"`+m.Rev+`"`)
	raw, _ = check(t, q, 200)
	if strings.Contains(string(raw), "meta-secret-777") {
		t.Fatal("meta update leaked password")
	}
	if err := json.Unmarshal(raw, &m); err != nil || !m.HasPassword || m.Readme != "Updated docs" {
		t.Fatalf("password should be preserved: %+v", m)
	}
	up.mu.Lock()
	mid, _ := strconv.ParseUint(m.ID, 10, 64)
	if up.metas[uint(mid)]["password"] != "meta-secret-777" {
		up.mu.Unlock()
		t.Fatal("upstream meta password was lost")
	}
	up.mu.Unlock()

	// Clear password explicitly.
	q = req(b, "PUT", "/sites/"+siteID+"/metas/"+m.ID, `{"path":"/private","clearPassword":true,"passwordSub":false,"write":false,"hide":"","readme":"Updated docs","header":""}`)
	q.Header.Set("If-Match", `"`+m.Rev+`"`)
	raw, _ = check(t, q, 200)
	if err := json.Unmarshal(raw, &m); err != nil || m.HasPassword {
		t.Fatalf("password should be cleared: %+v", m)
	}

	// Delete meta.
	q = req(b, "DELETE", "/sites/"+siteID+"/metas/"+m.ID, "")
	q.Header.Set("If-Match", `"`+m.Rev+`"`)
	check(t, q, 200)

	auditRaw, _ := check(t, req(b, "GET", "/diagnostics/audit", ""), 200)
	if strings.Contains(string(auditRaw), "meta-secret-777") {
		t.Fatal("audit leaked meta password")
	}
}

func TestAdminSiteSettingsRedactionAndAllowlist(t *testing.T) {
	srv, _ := newFakeAdminUpstream(t)
	b := start(t).Info
	siteID := addRemoteSiteWithToken(t, b, "remote-settings", srv.URL, "tok-admin")

	raw, hdr := check(t, req(b, "GET", "/sites/"+siteID+"/site-settings", ""), 200)
	text := string(raw)
	for _, secret := range []string{"upstream-private-token-999", "secret-key-xyz", "<script>evil()</script>"} {
		if strings.Contains(text, secret) {
			t.Fatalf("site settings leaked protected value %q", secret)
		}
	}
	var snap openlist.SiteSettingsSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil || hdr.Get("ETag") != `"`+snap.Rev+`"` {
		t.Fatalf("invalid settings snapshot: %v", err)
	}
	byKey := map[string]openlist.SiteSetting{}
	for _, it := range snap.Items {
		byKey[it.Key] = it
	}
	if !byKey["token"].Redacted || byKey["token"].Writable || byKey["token"].Value != "" {
		t.Fatalf("token must be redacted: %+v", byKey["token"])
	}
	if !byKey["api_secret_key"].Redacted || byKey["api_secret_key"].Writable {
		t.Fatalf("api_secret_key must be redacted: %+v", byKey["api_secret_key"])
	}
	if !byKey["customize_head"].Redacted || byKey["customize_head"].Writable {
		t.Fatalf("customize_head must be protected: %+v", byKey["customize_head"])
	}
	if byKey["version"].Writable || byKey["version"].ReadonlyReason == "" {
		t.Fatalf("version must be readonly: %+v", byKey["version"])
	}
	if !byKey["site_title"].Writable || !byKey["package_download"].Writable {
		t.Fatalf("allowlisted settings must be writable")
	}

	// CAS required / mismatch.
	check(t, req(b, "PUT", "/sites/"+siteID+"/site-settings", `{"items":[{"key":"site_title","value":"X"}]}`), 428)
	q := req(b, "PUT", "/sites/"+siteID+"/site-settings", `{"items":[{"key":"site_title","value":"X"}]}`)
	q.Header.Set("If-Match", `"stale"`)
	check(t, q, 412)

	// Protected / readonly / invalid type values must all be rejected with 422.
	for _, payload := range []string{
		`{"items":[{"key":"token","value":"new"}]}`,
		`{"items":[{"key":"customize_head","value":"<script>x</script>"}]}`,
		`{"items":[{"key":"version","value":"v9"}]}`,
		`{"items":[{"key":"pagination_type","value":"invalid_mode"}]}`,
		`{"items":[{"key":"package_download","value":"maybe"}]}`,
	} {
		q = req(b, "PUT", "/sites/"+siteID+"/site-settings", payload)
		q.Header.Set("If-Match", `"`+snap.Rev+`"`)
		check(t, q, 422)
	}

	// Valid allowlisted update succeeds and persists.
	q = req(b, "PUT", "/sites/"+siteID+"/site-settings", `{"items":[{"key":"site_title","value":"家庭网盘"},{"key":"package_download","value":"false"}]}`)
	q.Header.Set("If-Match", `"`+snap.Rev+`"`)
	raw, _ = check(t, q, 200)
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	updated := map[string]openlist.SiteSetting{}
	for _, it := range snap.Items {
		updated[it.Key] = it
	}
	if updated["site_title"].Value != "家庭网盘" || updated["package_download"].Value != "false" {
		t.Fatalf("settings update did not persist: %+v", updated)
	}
}

func TestAdminDriversGuideAndRemoteBoundary(t *testing.T) {
	srv, _ := newFakeAdminUpstream(t)
	b := start(t).Info
	siteID := addRemoteSiteWithToken(t, b, "remote-drivers", srv.URL, "tok-admin")

	// Remote admin can inspect storages, reload, offline tools, and drivers; non-admin remains forbidden (tested above).
	check(t, req(b, "GET", "/sites/"+siteID+"/storages", ""), 200)
	check(t, req(b, "GET", "/sites/"+siteID+"/offline-tools", ""), 200)
	reload := req(b, "POST", "/sites/"+siteID+"/storages/reload", `{}`)
	reload.Header.Set("Idempotency-Key", "remote-reload-1")
	check(t, reload, 200)

	// Local driver must still be rejected with platform_sandbox_restricted even on remote restore.
	q := req(b, "POST", "/sites/"+siteID+"/restore", `{"driver":"Local","mount_path":"/x","addition":"{\"root_folder_path\":\"/\"}"}`)
	q.Header.Set("Idempotency-Key", "remote-restore-local-denied")
	check(t, q, 422)

	raw, _ := check(t, req(b, "GET", "/sites/"+siteID+"/drivers", ""), 200)
	var drivers []struct {
		Name              string `json:"name"`
		Writable          bool   `json:"writable"`
		Restorable        bool   `json:"restorable"`
		Supported         bool   `json:"supported"`
		ReasonCode        string `json:"reasonCode"`
		UnsupportedReason string `json:"unsupportedReason"`
		Guide             *struct {
			AuthMode string   `json:"authMode"`
			Summary  string   `json:"summary"`
			Steps    []string `json:"steps"`
		} `json:"guide"`
		Additional []openlist.DriverField `json:"additional"`
	}
	if err := json.Unmarshal(raw, &drivers); err != nil || len(drivers) != 5 {
		t.Fatalf("bad drivers response: %s", string(raw))
	}
	byName := map[string]int{}
	for i, d := range drivers {
		byName[d.Name] = i
		if d.Writable {
			t.Fatalf("remote driver %s must not be writable", d.Name)
		}
	}
	local := drivers[byName["Local"]]
	if local.Supported || local.Restorable || local.ReasonCode != "platform_sandbox_restricted" || !strings.Contains(local.UnsupportedReason, "/本机文件") {
		t.Fatalf("Local driver must report platform_sandbox_restricted: %+v", local)
	}
	// Previously blocked custom/official drivers must now be dynamically supported without hardcoding.
	exp := drivers[byName["ExperimentalDriver"]]
	if !exp.Supported || !exp.Restorable || exp.UnsupportedReason != "" || exp.Guide == nil || len(exp.Guide.Steps) == 0 {
		t.Fatalf("kernel-registered driver must be dynamically supported with inferred guide: %+v", exp)
	}
	wd := drivers[byName["WebDav"]]
	if !wd.Supported || wd.UnsupportedReason != "" || wd.Guide == nil || len(wd.Guide.Steps) == 0 || wd.Additional[0].Help == "" {
		t.Fatalf("WebDav driver missing guide/help metadata: %+v", wd)
	}
	quark := drivers[byName["Quark"]]
	if !quark.Supported || quark.Guide == nil || quark.Guide.AuthMode != "cookie" {
		t.Fatalf("Quark driver missing cookie guide: %+v", quark)
	}
}
