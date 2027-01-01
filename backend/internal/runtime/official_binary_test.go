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

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/kernel"
	rt "github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
)

// Representative subset across every category that was previously dropped by the 20-package crop.
var mustHaveOfficialDrivers = []string{
	"115 Cloud", "115 Open", "115 Share",
	"123Pan", "123 Open", "123PanLink", "123PanShare",
	"139Yun", "189Cloud", "189CloudPC", "189CloudTV",
	"Alias", "AList V3", "Aliyundrive", "AliyundriveOpen", "AliyundriveShare",
	"BaiduNetdisk", "BaiduPhoto", "Chunk", "Cloudreve", "Cloudreve V4", "Crypt",
	"Doge", "Dropbox", "Emby", "FTP", "GoogleDrive", "GooglePhoto",
	"Local", "Mega_nz", "Onedrive", "OnedriveAPP", "OpenList", "OpenListShare",
	"PikPak", "PikPakShare", "Quark", "QuarkOpen", "QuarkTV",
	"S3", "Seafile", "SFTP", "SMB", "Strm",
	"Terabox", "Thunder", "ThunderX", "UC", "UCTV",
	"UrlTree", "Virtual", "WebDav", "WeiYun", "WoPan", "WPS", "YandexDisk",
}

func assertFullDriverParityAndRestore(t *testing.T, baseURL, token string) {
	t.Helper()
	do := func(method, path, body, idem string, want int) []byte {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		rq, _ := http.NewRequest(method, baseURL+path, reader)
		rq.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			rq.Header.Set("Content-Type", "application/json")
		}
		if idem != "" {
			rq.Header.Set("Idempotency-Key", idem)
		}
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s returned %d (want %d): %s", method, path, res.StatusCode, want, string(raw))
		}
		return raw
	}

	var driversResp struct {
		Data []struct {
			Name       string `json:"name"`
			Restorable bool   `json:"restorable"`
			Supported  bool   `json:"supported"`
			ReasonCode string `json:"reasonCode"`
			Guide      *struct {
				AuthMode string   `json:"authMode"`
				Steps    []string `json:"steps"`
			} `json:"guide"`
		} `json:"data"`
	}
	raw := do("GET", "/sites/local/drivers", "", "", 200)
	if err := json.Unmarshal(raw, &driversResp); err != nil {
		t.Fatal(err)
	}
	if len(driversResp.Data) != 94 {
		t.Fatalf("expected all 94 official OpenList drivers, got %d", len(driversResp.Data))
	}
	byName := make(map[string]int, len(driversResp.Data))
	for i, d := range driversResp.Data {
		byName[d.Name] = i
		if d.Name == "Local" {
			if d.Restorable || d.Supported || d.ReasonCode != "platform_sandbox_restricted" {
				t.Fatalf("Local must report platform_sandbox_restricted: %+v", d)
			}
			continue
		}
		if !d.Restorable || !d.Supported || d.Guide == nil || len(d.Guide.Steps) == 0 {
			t.Fatalf("official driver %s must be dynamically supported with guide: %+v", d.Name, d)
		}
	}
	for _, want := range mustHaveOfficialDrivers {
		if _, ok := byName[want]; !ok {
			t.Fatalf("missing official OpenList driver %q (loaded %d total)", want, len(byName))
		}
	}

	// Verify internal/offline_download is loaded (at least SimpleHttp present).
	var toolsResp struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(do("GET", "/sites/local/offline-tools", "", "", 200), &toolsResp); err != nil || len(toolsResp.Data) == 0 {
		t.Fatalf("expected non-empty offline download tools, got %+v (%v)", toolsResp.Data, err)
	}

	// Verify internal/archive is loaded and exposed via /sites/local/archive-extensions.
	var archiveResp struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(do("GET", "/sites/local/archive-extensions", "", "", 200), &archiveResp); err != nil || len(archiveResp.Data) < 10 {
		t.Fatalf("expected full official archive extensions (>=10), got %d (%v)", len(archiveResp.Data), err)
	}

	// Verify /sites/local/index progress endpoint works cleanly (even when search_index defaults to none).
	do("GET", "/sites/local/index", "", "", 200)

	// Verify reload_all endpoint works on real OpenList kernel.
	do("POST", "/sites/local/storages/reload", `{}`, "parity-reload-all", 200)

	// Verify structured 6-category rejection reasons on real OpenList kernel.
	if !strings.Contains(string(do("POST", "/sites/local/restore",
		`{"driver":"Local","mount_path":"/私密","addition":"{\"root_folder_path\":\"/\"}"}`, "deny-local", 422)),
		"platform_sandbox_restricted") {
		t.Fatal("expected platform_sandbox_restricted for Local")
	}
	if !strings.Contains(string(do("POST", "/sites/local/restore",
		`{"driver":"NonExistentDriverV9","mount_path":"/未知","addition":"{}"}`, "deny-unregistered", 422)),
		"driver_not_registered") {
		t.Fatal("expected driver_not_registered for unknown driver")
	}
	if !strings.Contains(string(do("POST", "/sites/local/restore",
		`{"driver":"WebDav","mount_path":"/本机文件/越界","addition":"{\"address\":\"https://127.0.0.1:1\"}"}`, "deny-system-path", 422)),
		"data_safety_risk") {
		t.Fatal("expected data_safety_risk for /本机文件 subpath")
	}
	if !strings.Contains(string(do("POST", "/sites/local/restore",
		`{"driver":"WebDav","mount_path":"/公网明文","addition":"{\"address\":\"http://example.com/dav\"}"}`, "deny-pub-http", 422)),
		"invalid_config") {
		t.Fatal("expected invalid_config for public http")
	}

	// Verify previously blocked official drivers restore and load cleanly:
	// 1) Virtual (formerly dropped), 2) Alias depending on /本机文件 (formerly dropped),
	// 3) LAN HTTP WebDav with explicit allowLanHttp, 4) Disabled mount preserved as disabled.
	var created []struct {
		ID, Rev string
	}
	for i, tc := range []struct {
		body       string
		wantStatus string
	}{
		{`{"driver":"Virtual","mount_path":"/虚拟目录","remark":"保留备注","addition":"{\"num_file\":1,\"num_folder\":0}"}`, "loaded"},
		{`{"driver":"Alias","mount_path":"/聚合本机","addition":"{\"paths\":\"本地:/本机文件\"}"}`, "loaded"},
		{`{"driver":"WebDav","mount_path":"/内网停用","disabled":true,"allowLanHttp":true,"addition":"{\"address\":\"http://192.168.1.2:5244/dav\",\"username\":\"u\",\"password\":\"p\",\"root_folder_path\":\"/\"}"}`, "disabled"},
	} {
		var saved struct {
			Data struct {
				ID, Rev, Status string
				Remark          string
			} `json:"data"`
		}
		resp := do("POST", "/sites/local/restore", tc.body, "parity-restore-"+string(rune('a'+i)), 201)
		if err := json.Unmarshal(resp, &saved); err != nil || saved.Data.ID == "" {
			t.Fatalf("restore case %d failed: %s", i, string(resp))
		}
		if saved.Data.Status != tc.wantStatus {
			t.Fatalf("restore case %d status=%q want=%q", i, saved.Data.Status, tc.wantStatus)
		}
		if i == 0 && saved.Data.Remark != "保留备注" {
			t.Fatalf("expected original remark preserved, got %q", saved.Data.Remark)
		}
		created = append(created, struct{ ID, Rev string }{saved.Data.ID, saved.Data.Rev})
	}
	// Clean up restored test mounts in reverse dependency order.
	for i := len(created) - 1; i >= 0; i-- {
		rq, _ := http.NewRequest("DELETE", baseURL+"/sites/local/storages/"+created[i].ID, nil)
		rq.Header.Set("Authorization", "Bearer "+token)
		rq.Header.Set("If-Match", `"`+created[i].Rev+`"`)
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("cleanup storage %s failed: %d", created[i].ID, res.StatusCode)
		}
	}
}

func TestOfficialBinaryKernel(t *testing.T) {
	bin := os.Getenv("DRIVE_OPENLIST")
	if bin == "" {
		t.Skip("set DRIVE_OPENLIST to test official prebuilt OpenList binary")
	}
	dir := t.TempDir()
	boot := func() *rt.Runtime {
		r, err := rt.StartWith(dir, kernel.NewProcess(bin))
		if err != nil {
			t.Fatal(err)
		}
		for until := time.Now().Add(45 * time.Second); time.Now().Before(until) && r.Health().State == "starting"; {
			time.Sleep(100 * time.Millisecond)
		}
		if r.Health().State != "ready" {
			_ = r.Stop()
			t.Fatalf("official binary kernel failed to become ready: %+v", r.Health())
		}
		return r
	}

	r := boot()
	assertFullDriverParityAndRestore(t, r.Info.BaseURL, r.Info.Token)

	// Verify /本机文件 works and persists across clean restart of official binary.
	sample := filepath.Join(dir, "OpenList", "Files", "hello.txt")
	if err := os.WriteFile(sample, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.Stop(); err != nil {
		t.Fatal(err)
	}

	// Older desktop profiles can carry a server site_url with a path prefix.
	// Keep the original database, existing mounts and file across this restart.
	cfgFile := filepath.Join(dir, "OpenList", "config.json")
	cfgRaw, err := os.ReadFile(cfgFile)
	var cfg map[string]json.RawMessage
	if err != nil || json.Unmarshal(cfgRaw, &cfg) != nil {
		t.Fatal("cannot read official profile")
	}
	cfg["site_url"] = json.RawMessage(`"https://external.invalid/drive/"`)
	cfgRaw, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgFile, cfgRaw, 0600); err != nil {
		t.Fatal(err)
	}
	r2 := boot()
	defer r2.Stop()
	rq, _ := http.NewRequest("GET", r2.Info.BaseURL+"/files?siteId=local&path=/本机文件", nil)
	rq.Header.Set("Authorization", "Bearer "+r2.Info.Token)
	res, err := http.DefaultClient.Do(rq)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(body), "hello.txt") {
		t.Fatalf("persisted /本机文件 file missing after official binary restart: %d %s", res.StatusCode, string(body))
	}
}
