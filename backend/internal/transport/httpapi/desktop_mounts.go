package httpapi

import (
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

func desktopMountMethods(p []string) string {
	if len(p) == 2 && p[0] == "desktop" && p[1] == "mounts" {
		return "GET, POST"
	}
	if len(p) == 3 && p[0] == "desktop" && p[1] == "mounts" && p[2] == "plan" {
		return "POST"
	}
	if len(p) == 3 && p[0] == "desktop" && p[1] == "mounts" && p[2] != "" {
		return "DELETE"
	}
	return ""
}

func (s *server) desktopMountRequest(w response, r *http.Request, p []string) {
	ctx := r.Context()
	cacheDir := filepath.Join(s.DataDir, "rclone-cache")
	caps := tools.DetectMountCapabilities()
	hw := tools.DetectHardware(cacheDir)
	isMac := runtime.GOOS == "darwin"

	if r.Method == "GET" {
		engine := caps.RecommendedEngine
		if engine == "" {
			if isMac {
				engine = "finder_webdav"
			} else {
				engine = "rclone_mount"
			}
		}
		plans := map[string]tools.VFSPlan{
			"streaming":       tools.ComputeVFSPlan("streaming", engine, hw, isMac),
			"light":           tools.ComputeVFSPlan("light", engine, hw, isMac),
			"high_throughput": tools.ComputeVFSPlan("high_throughput", engine, hw, isMac),
		}
		w.send(200, "data", map[string]any{
			"supported":         caps.Supported,
			"capabilities":      caps,
			"hardware":          hw,
			"defaultMountPoint": tools.DefaultMountPoint(s.DataDir, "OpenListDrive"),
			"plans":             plans,
			"mounts":            s.work.mounts.List(),
		})
		return
	}

	if r.Method == "DELETE" && len(p) == 3 {
		if err := s.work.mounts.Unmount(ctx, p[2]); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				w.fail(404, "not_found")
				return
			}
			workError(w, err)
			return
		}
		_ = s.Store.Batch(ctx, audit(w.id, "desktop.mount.unmount", p[2]))
		_ = s.Bus.Publish("desktop.mounts.changed", w.id, map[string]string{"id": p[2], "action": "unmount"})
		w.send(200, "data", map[string]bool{"ok": true})
		return
	}

	raw, ok := read(w, r)
	if !ok {
		return
	}

	if len(p) == 3 && p[2] == "plan" {
		var in struct {
			Preset string `json:"preset"`
			Engine string `json:"engine"`
		}
		if wire.Object(raw, &in) != nil {
			w.fail(400, "invalid_request")
			return
		}
		eng := in.Engine
		if eng == "" {
			eng = caps.RecommendedEngine
		}
		w.send(200, "data", tools.ComputeVFSPlan(in.Preset, eng, hw, isMac))
		return
	}

	var in struct {
		SiteID     string `json:"siteId"`
		Engine     string `json:"engine"`
		Preset     string `json:"preset"`
		RemotePath string `json:"remotePath"`
		MountPoint string `json:"mountPoint"`
		Username   string `json:"username"`
		Password   string `json:"password"`
		BWLimit    string `json:"bwLimit"`
		ReadOnly   bool   `json:"readOnly"`
	}
	if wire.Object(raw, &in) != nil {
		w.fail(400, "invalid_request")
		return
	}
	if in.SiteID == "" {
		in.SiteID = "local"
	}
	if in.RemotePath == "" {
		in.RemotePath = "/"
	}
	if !files.Path(in.RemotePath) || !tools.ValidBWLimit(in.BWLimit) {
		w.fail(422, "validation_failed")
		return
	}
	if in.Engine != "" && !allowed("finder_webdav, rclone_nfsmount, rclone_mount", in.Engine) {
		w.fail(422, "validation_failed")
		return
	}
	if in.Preset != "" && !allowed("streaming, light, high_throughput", in.Preset) {
		w.fail(422, "validation_failed")
		return
	}
	site, sess, err := s.lookup(ctx, in.SiteID)
	if err != nil {
		remoteError(w, err)
		return
	}
	if sess == nil {
		w.fail(403, "forbidden")
		return
	}

	webdavURL := strings.TrimRight(sess.client.Base, "/")
	if site.Kind != "webdav" {
		webdavURL += "/dav"
	}
	mountPoint := strings.TrimSpace(in.MountPoint)
	if mountPoint == "" {
		mountPoint = tools.DefaultMountPoint(s.DataDir, site.Name)
	}
	if runtime.GOOS == "windows" {
		if len(mountPoint) != 2 || mountPoint[1] != ':' || (mountPoint[0] < 'D' || mountPoint[0] > 'Z') && (mountPoint[0] < 'd' || mountPoint[0] > 'z') {
			w.fail(422, "validation_failed")
			return
		}
		mountPoint = strings.ToUpper(mountPoint)
	} else if !filepath.IsAbs(mountPoint) {
		w.fail(422, "validation_failed")
		return
	}

	username, password := strings.TrimSpace(in.Username), in.Password
	if username == "" && site.Kind == "webdav" && sess.client.Token != "" {
		if raw, err := base64.StdEncoding.DecodeString(sess.client.Token); err == nil {
			if u, p, ok := strings.Cut(string(raw), ":"); ok {
				username, password = u, p
			}
		}
	}
	// If site has read-only path lock at "/", enforce mount read-only too.
	readOnly := in.ReadOnly || site.Locked == "/"

	mounted, err := s.work.mounts.Mount(ctx, tools.MountRequest{
		SiteID:     site.ID,
		Engine:     in.Engine,
		Preset:     in.Preset,
		WebDAVURL:  webdavURL,
		Username:   username,
		Password:   password,
		RemotePath: in.RemotePath,
		MountPoint: mountPoint,
		BWLimit:    in.BWLimit,
		ReadOnly:   readOnly,
		CacheDir:   cacheDir,
	})
	if err != nil {
		if errors.Is(err, tools.ErrDesktopMountUnsupported) || errors.Is(err, tools.ErrMountEngineUnavailable) {
			w.fail(422, "capability_unavailable")
			return
		}
		workError(w, err)
		return
	}
	_ = s.Store.Batch(ctx, audit(w.id, "desktop.mount.create", site.ID+" -> "+mounted.MountPoint+" ("+mounted.Engine+")"))
	_ = s.Bus.Publish("desktop.mounts.changed", w.id, map[string]string{"id": mounted.ID, "action": "mount"})
	w.send(201, "data", mounted)
}
