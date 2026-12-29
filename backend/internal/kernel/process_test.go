package kernel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAdminTokenAndLoopbackConfig(t *testing.T) {
	raw := []byte("INFO[2026-12-29] init logrus...\r\nAdmin token: openlist-abc-123\r\nINFO closing db\n")
	if got := parseAdminToken(raw); got != "openlist-abc-123" {
		t.Fatalf("unexpected token: %q", got)
	}
	dir := t.TempDir()
	// Pre-existing custom fields must be preserved while enforcing loopback bindings.
	orig := filepath.Join(dir, "config.json")
	if err := os.WriteFile(orig, []byte(`{"jwt_secret":"keep-me","scheme":{"address":"0.0.0.0","http_port":5244}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeLoopbackConfig(dir, 18888); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	data, err := os.ReadFile(orig)
	if err != nil || json.Unmarshal(data, &cfg) != nil {
		t.Fatalf("failed reading rewritten config: %v", err)
	}
	if cfg["jwt_secret"] != "keep-me" {
		t.Fatalf("lost existing config key: %+v", cfg)
	}
	scheme := cfg["scheme"].(map[string]any)
	if scheme["address"] != "127.0.0.1" || int(scheme["http_port"].(float64)) != 18888 || int(scheme["https_port"].(float64)) != -1 {
		t.Fatalf("unexpected loopback scheme: %+v", scheme)
	}
	// Verify one-time cold database backup does not overwrite an existing backup.
	db := filepath.Join(dir, "data.db")
	if err := os.WriteFile(db, []byte("v1-db"), 0600); err != nil {
		t.Fatal(err)
	}
	backupDatabaseOnce(dir)
	bak := filepath.Join(dir, "data.db.pre-official.bak")
	got, err := os.ReadFile(bak)
	if err != nil || string(got) != "v1-db" {
		t.Fatalf("missing backup: %q %v", string(got), err)
	}
	if err := os.WriteFile(db, []byte("v2-db"), 0600); err != nil {
		t.Fatal(err)
	}
	backupDatabaseOnce(dir)
	if got, _ = os.ReadFile(bak); string(got) != "v1-db" {
		t.Fatalf("backup was overwritten: %q", string(got))
	}
}

func TestEnsurePrivateStorageHTTP(t *testing.T) {
	created := false
	updated := false
	var savedRoot string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "tok-1" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/admin/storage/list":
			if !created {
				_, _ = w.Write([]byte(`{"code":200,"data":{"total":0,"content":[]}}`))
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"data": map[string]any{
						"total": 1,
						"content": []map[string]any{{
							"id": 1, "mount_path": "/本机文件", "driver": "Local",
							"remark": "drive-managed-v1", "disabled": false,
							"addition": `{"root_folder_path":"/old/Files","mkdir_perm":"700"}`,
						}},
					},
				})
			}
		case "/api/admin/storage/create":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["mount_path"] == "/本机文件" && body["driver"] == "Local" {
				created = true
				savedRoot, _ = body["addition"].(string)
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"id":1}}`))
		case "/api/admin/storage/get":
			_, _ = w.Write([]byte(`{"code":200,"data":{"id":1,"mount_path":"/本机文件","driver":"Local","remark":"drive-managed-v1","addition":"{}"}}`))
		case "/api/admin/storage/update":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			savedRoot, _ = body["addition"].(string)
			updated = true
			_, _ = w.Write([]byte(`{"code":200,"data":null}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	client := srv.Client()
	if err := ensurePrivateStorageHTTP(context.Background(), client, srv.URL, "tok-1", dir); err != nil {
		t.Fatal(err)
	}
	if !created || !strings.Contains(savedRoot, filepath.Base(dir)) {
		t.Fatalf("expected initial create, got created=%v root=%s", created, savedRoot)
	}
	if err := ensurePrivateStorageHTTP(context.Background(), client, srv.URL, "tok-1", dir); err != nil {
		t.Fatal(err)
	}
	if !updated {
		t.Fatal("expected relocated /本机文件 update")
	}
}
