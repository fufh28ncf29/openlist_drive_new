package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

// Keep this positive list independent of future upstream driver registration.
// Local filesystem and process-backed drivers must never be restorable.
func restorable(driver string) bool {
	switch driver {
	case "WebDav", "Crypt", "OpenList", "115 Cloud", "115 Open", "123Pan", "123 Open", "139Yun", "189Cloud",
		"Aliyundrive", "AliyundriveOpen", "BaiduNetdisk", "Dropbox", "GoogleDrive", "Onedrive", "PikPak",
		"Quark", "QuarkOpen", "UC", "S3", "Doge":
		return true
	}
	return false
}

func validBackupMount(in openlist.BackupMount) bool {
	if !restorable(in.Driver) || len(in.Mount) > 1024 || !files.Path(in.Mount) || strings.TrimSpace(in.Mount) != in.Mount ||
		in.Mount == "/本机文件" || strings.HasPrefix(in.Mount, "/本机文件/") || len(in.Addition) > 512<<10 {
		return false
	}
	var values map[string]any
	if json.Unmarshal([]byte(in.Addition), &values) != nil || len(values) == 0 {
		return false
	}
	for key, value := range values {
		lower := strings.ToLower(key)
		if strings.Contains(lower, "insecure") && value != false {
			return false
		}
		if key != lower && (in.Driver == "WebDav" || in.Driver == "OpenList" || in.Driver == "Crypt") {
			return false
		}
	}
	switch in.Driver {
	case "WebDav", "OpenList":
		key := "address"
		if in.Driver == "OpenList" {
			key = "url"
		}
		raw, _ := values[key].(string)
		address, err := openlist.Base(raw)
		return err == nil && strings.HasPrefix(address, "https://")
	case "Crypt":
		target, _ := values["remote_path"].(string)
		password, _ := values["password"].(string)
		return password != "" && files.Path(target) && target != "/" && in.Mount != "/" &&
			target != in.Mount && !strings.HasPrefix(target, in.Mount+"/") && !strings.HasPrefix(in.Mount, target+"/")
	}
	return true
}

// OpenList selects the deepest mount, including a disabled child of a
// working parent. Never resolve a failed dependency through the parent.
func sourceReady(in openlist.BackupMount, mounts []openlist.Storage) bool {
	if in.Driver != "Crypt" {
		return true
	}
	var src struct {
		Path string `json:"remote_path"`
	}
	if json.Unmarshal([]byte(in.Addition), &src) != nil || src.Path == "" {
		return false
	}
	length, ready := 0, false
	for _, m := range mounts {
		if len(m.Mount) > length && (m.Mount == "/" || src.Path == m.Mount || strings.HasPrefix(src.Path, m.Mount+"/")) {
			length = len(m.Mount)
			ready = m.Enabled && m.Status == "loaded" && m.Mount != in.Mount
		}
	}
	return ready
}

func restoreMount(w response, r *http.Request, c openlist.Client, list []openlist.Storage, raw []byte) (int, any) {
	var in openlist.BackupMount
	if wire.Object(raw, &in) != nil || !validBackupMount(in) {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	for _, existing := range list {
		if existing.Mount == in.Mount {
			w.fail(409, "conflict")
			return 0, nil
		}
	}
	if !sourceReady(in, list) {
		w.fail(409, "source_unavailable")
		return 0, nil
	}
	ctx := r.Context()
	names, err := c.Drivers(ctx)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	if !slices.Contains(names, in.Driver) {
		w.fail(422, "capability_unavailable")
		return 0, nil
	}
	saved, err := c.Restore(ctx, in)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	return 201, saved
}
