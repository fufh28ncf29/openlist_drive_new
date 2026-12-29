package httpapi

import (
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
)

func TestBackupMountPolicy(t *testing.T) {
	const dav = `{"address":"https://nas.example/dav","root_folder_path":"/Photos","password":"secret"}`
	registered := map[string]bool{
		"WebDav": true, "Crypt": true, "Quark": true, "QuarkTV": true,
		"189CloudPC": true, "Alias": true, "SMB": true, "FTP": true,
		"SFTP": true, "Virtual": true, "Local": true, "OpenList": true,
	}
	for _, tc := range []struct {
		name     string
		mount    openlist.BackupMount
		wantCode string
	}{
		{"https webdav", openlist.BackupMount{Driver: "WebDav", Mount: "/家庭/相册", Addition: dav}, ""},
		{"system local path", openlist.BackupMount{Driver: "WebDav", Mount: "/本机文件/照片", Addition: dav}, ReasonDataSafetyRisk},
		{"path traversal", openlist.BackupMount{Driver: "WebDav", Mount: "/相册/../文件", Addition: dav}, ReasonInvalidConfig},
		{"public http blocked", openlist.BackupMount{Driver: "WebDav", Mount: "/相册", Addition: `{"address":"http://nas.example"}`}, ReasonInvalidConfig},
		{"public http blocked even with lan flag", openlist.BackupMount{Driver: "WebDav", Mount: "/相册", Addition: `{"address":"http://nas.example"}`, AllowLanHTTP: true}, ReasonInvalidConfig},
		{"lan http blocked without confirm", openlist.BackupMount{Driver: "WebDav", Mount: "/相册", Addition: `{"address":"http://192.168.1.10:5244/dav"}`}, ReasonInvalidConfig},
		{"lan http allowed with confirm", openlist.BackupMount{Driver: "WebDav", Mount: "/相册", Addition: `{"address":"http://192.168.1.10:5244/dav"}`, AllowLanHTTP: true}, ""},
		{"lan insecure tls allowed with confirm", openlist.BackupMount{Driver: "WebDav", Mount: "/相册", Addition: `{"address":"https://192.168.1.10:5244/dav","tls_insecure_skip_verify":true}`, AllowLanHTTP: true}, ""},
		{"public insecure tls blocked", openlist.BackupMount{Driver: "WebDav", Mount: "/相册", Addition: `{"address":"https://nas.example","tls_insecure_skip_verify":true}`, AllowLanHTTP: true}, ReasonInvalidConfig},
		{"local sandbox restricted", openlist.BackupMount{Driver: "Local", Mount: "/本地", Addition: `{"root_folder_path":"/"}`}, ReasonPlatformSandboxRestricted},
		{"unregistered driver", openlist.BackupMount{Driver: "UnknownV9", Mount: "/盘", Addition: dav}, ReasonDriverNotRegistered},
		{"crypt valid", openlist.BackupMount{Driver: "Crypt", Mount: "/照片", Addition: `{"remote_path":"/源/照片","password":"example"}`}, ""},
		{"crypt self cycle", openlist.BackupMount{Driver: "Crypt", Mount: "/照片", Addition: `{"remote_path":"/照片/循环","password":"example"}`}, ReasonInvalidConfig},
		{"formerly blocked quarktv", openlist.BackupMount{Driver: "QuarkTV", Mount: "/夸克TV", Addition: `{"refresh_token":"tok"}`}, ""},
		{"formerly blocked 189pc", openlist.BackupMount{Driver: "189CloudPC", Mount: "/天翼PC", Addition: `{"username":"u"}`}, ""},
		{"formerly blocked smb", openlist.BackupMount{Driver: "SMB", Mount: "/群晖SMB", Addition: `{"address":"192.168.1.5:445","share_name":"media"}`}, ""},
		{"formerly blocked alias", openlist.BackupMount{Driver: "Alias", Mount: "/聚合", Addition: `{"paths":"照片:/原盘/照片\n视频:/原盘/视频"}`}, ""},
		{"formerly blocked virtual empty addition", openlist.BackupMount{Driver: "Virtual", Mount: "/虚拟", Addition: `{}`}, ""},
		{"null addition invalid", openlist.BackupMount{Driver: "Quark", Mount: "/网盘", Addition: `null`}, ReasonInvalidConfig},
	} {
		if got := validateBackupMountReason(tc.mount, registered); got != tc.wantCode {
			t.Errorf("%s: got reason %q, want %q", tc.name, got, tc.wantCode)
		}
	}
}

func TestCryptAndAliasDependencies(t *testing.T) {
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

	alias := openlist.BackupMount{Driver: "Alias", Mount: "/聚合", Addition: `{"paths":"相册:/原盘/a\n备份:/二盘/b"}`}
	if sourceReady(alias, []openlist.Storage{{Mount: "/原盘", Enabled: true, Status: "loaded"}}) {
		t.Fatal("alias accepted missing second source")
	}
	if !sourceReady(alias, []openlist.Storage{
		{Mount: "/原盘", Enabled: true, Status: "loaded"},
		{Mount: "/二盘", Enabled: true, Status: "loaded"},
	}) {
		t.Fatal("alias rejected when all sources loaded")
	}
	disabledAlias := alias
	disabledAlias.Disabled = true
	if !sourceReady(disabledAlias, nil) {
		t.Fatal("disabled mount should be restorable without loaded source")
	}
}
