package httpapi

import (
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
)

func TestBackupMountPolicy(t *testing.T) {
	const dav = `{"address":"https://nas.example/dav","root_folder_path":"/Photos","password":"secret"}`
	for _, tc := range []struct {
		driver, path, options string
		valid                 bool
	}{
		{"WebDav", "/家庭/相册", dav, true},
		{"WebDav", "/本机文件/照片", dav, false},
		{"WebDav", "/相册/../文件", dav, false},
		{"WebDav", "/相册", `{"address":"http://nas.example"}`, false},
		{"WebDav", "/相册", `{"address":"https://nas.example","tls_insecure_skip_verify":true}`, false},
		{"Local", "/本地", `{"root_folder_path":"/"}`, false},
		{"Unknown", "/盘", dav, false},
		{"Crypt", "/照片", `{"remote_path":"/源/照片","password":"example"}`, true},
		{"Crypt", "/照片", `{"remote_path":"/照片/循环","password":"example"}`, false},
		{"Quark", "/网盘", `{"cookie":"sample"}`, true},
		{"Quark", "/网盘", `null`, false},
	} {
		if validBackupMount(openlist.BackupMount{Driver: tc.driver, Mount: tc.path, Addition: tc.options}) != tc.valid {
			t.Errorf("unexpected policy for %s %s", tc.driver, tc.path)
		}
	}
}

func TestCryptDependency(t *testing.T) {
	v := openlist.BackupMount{Driver: "Crypt", Mount: "/显示", Addition: `{"remote_path":"/原盘/照片/2025","password":"p"}`}
	rows := []openlist.Storage{{Mount: "/原", Enabled: true, Status: "loaded"}}
	if sourceReady(v, rows) {
		t.Fatal("partial path segment accepted")
	}
	rows = append(rows, openlist.Storage{Mount: "/原盘", Enabled: true, Status: "loaded"})
	if !sourceReady(v, rows) {
		t.Fatal("missing parent")
	}
	rows = append(rows, openlist.Storage{Mount: "/原盘/照片", Status: "error"})
	if sourceReady(v, rows) {
		t.Fatal("bypassed unavailable child")
	}
}
