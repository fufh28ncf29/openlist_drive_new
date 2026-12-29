package httpapi

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

// Six structured failure reason codes required across backend & UI so
// platform restrictions, invalid configs, missing auth, and safety guards
// are never disguised as "kernel does not support this driver".
const (
	ReasonDriverNotRegistered       = "driver_not_registered"
	ReasonPlatformSandboxRestricted = "platform_sandbox_restricted"
	ReasonAuthRequired              = "auth_required"
	ReasonInvalidConfig             = "invalid_config"
	ReasonClientFeaturePending      = "client_feature_pending"
	ReasonDataSafetyRisk            = "data_safety_risk"
)

// Only host filesystem Local mounts are blocked from arbitrary admin/backup creation
// to preserve OS sandbox boundaries. All other drivers come dynamically from OpenList.
func sandboxRestrictedDriver(driver string) bool {
	return driver == "Local"
}

func isLanHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".lan") || strings.HasSuffix(h, ".home.arpa") {
		return true
	}
	addr, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast()
}

func aliasTargets(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		target := line
		if idx := strings.Index(line, ":"); idx >= 0 {
			right := strings.TrimSpace(line[idx+1:])
			if strings.HasPrefix(right, "/") {
				target = right
			}
		}
		out = append(out, target)
	}
	return out
}

func sourceDeps(in openlist.BackupMount) []string {
	var values map[string]any
	if json.Unmarshal([]byte(in.Addition), &values) != nil || values == nil {
		return nil
	}
	switch in.Driver {
	case "Crypt", "Chunk", "Strm":
		if p, _ := values["remote_path"].(string); strings.TrimSpace(p) != "" {
			return []string{strings.TrimSpace(p)}
		}
	case "Alias":
		if raw, _ := values["paths"].(string); strings.TrimSpace(raw) != "" {
			return aliasTargets(raw)
		}
	}
	return nil
}

func selfContainment(mount, target string) bool {
	return target == mount || strings.HasPrefix(target, mount+"/") || strings.HasPrefix(mount, target+"/")
}

func validateEndpointURL(raw string, allowLanHTTP bool) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		strings.ContainsAny(raw, "#\\") || u.RawPath != "" || strings.Contains(u.Path, "..") {
		return "", false
	}
	host := u.Hostname()
	if u.Scheme == "https" {
		return host, true
	}
	if u.Scheme == "http" && allowLanHTTP && isLanHost(host) {
		return host, true
	}
	return "", false
}

func validateBackupMountReason(in openlist.BackupMount, registered map[string]bool) string {
	if strings.TrimSpace(in.Driver) == "" {
		return ReasonInvalidConfig
	}
	if sandboxRestrictedDriver(in.Driver) {
		return ReasonPlatformSandboxRestricted
	}
	if registered != nil && !registered[in.Driver] {
		return ReasonDriverNotRegistered
	}
	if len(in.Mount) > 1024 || !files.Path(in.Mount) || strings.TrimSpace(in.Mount) != in.Mount || len(in.Addition) > 512<<10 {
		return ReasonInvalidConfig
	}
	if in.Mount == "/本机文件" || strings.HasPrefix(in.Mount, "/本机文件/") {
		return ReasonDataSafetyRisk
	}
	var values map[string]any
	if json.Unmarshal([]byte(in.Addition), &values) != nil || values == nil {
		return ReasonInvalidConfig
	}
	urlHost := ""
	switch in.Driver {
	case "WebDav", "OpenList", "AList V3":
		key := "url"
		if in.Driver == "WebDav" {
			key = "address"
		}
		raw, _ := values[key].(string)
		host, ok := validateEndpointURL(raw, in.AllowLanHTTP)
		if !ok {
			return ReasonInvalidConfig
		}
		urlHost = host
	case "Crypt":
		target, _ := values["remote_path"].(string)
		password, _ := values["password"].(string)
		if password == "" || !files.Path(target) || target == "/" || in.Mount == "/" || selfContainment(in.Mount, target) {
			return ReasonInvalidConfig
		}
	case "Chunk", "Strm":
		if target, _ := values["remote_path"].(string); target != "" {
			if !files.Path(target) || in.Mount == "/" || selfContainment(in.Mount, target) {
				return ReasonInvalidConfig
			}
		}
	case "Alias":
		targets := sourceDeps(in)
		if len(targets) == 0 {
			return ReasonInvalidConfig
		}
		for _, target := range targets {
			if !files.Path(target) || selfContainment(in.Mount, target) {
				return ReasonInvalidConfig
			}
		}
	}
	for key, value := range values {
		lower := strings.ToLower(key)
		if strings.Contains(lower, "insecure") && value != false && value != nil && value != "" {
			if !(in.AllowLanHTTP && (urlHost == "" || isLanHost(urlHost))) {
				return ReasonInvalidConfig
			}
		}
		if key != lower && (in.Driver == "WebDav" || in.Driver == "OpenList" || in.Driver == "Crypt") {
			return ReasonInvalidConfig
		}
	}
	if in.DownProxyURL != "" {
		if _, ok := validateEndpointURL(in.DownProxyURL, in.AllowLanHTTP); !ok {
			return ReasonInvalidConfig
		}
	}
	return ""
}

func validBackupMount(in openlist.BackupMount) bool {
	return validateBackupMountReason(in, nil) == ""
}

// OpenList selects the deepest mount, including a disabled child of a
// working parent. Never resolve a failed dependency through the parent.
func sourceReady(in openlist.BackupMount, mounts []openlist.Storage) bool {
	if in.Disabled {
		return true
	}
	deps := sourceDeps(in)
	if len(deps) == 0 {
		return true
	}
	for _, dep := range deps {
		length, ready := 0, false
		for _, m := range mounts {
			if len(m.Mount) > length && (m.Mount == "/" || dep == m.Mount || strings.HasPrefix(dep, m.Mount+"/")) {
				length = len(m.Mount)
				ready = m.Enabled && m.Status == "loaded" && m.Mount != in.Mount
			}
		}
		if !ready {
			return false
		}
	}
	return true
}

func restoreMount(w response, r *http.Request, c openlist.Client, list []openlist.Storage, raw []byte) (int, any) {
	var in openlist.BackupMount
	if wire.Object(raw, &in) != nil {
		w.fail(422, ReasonInvalidConfig)
		return 0, nil
	}
	ctx := r.Context()
	names, err := c.Drivers(ctx)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	registered := make(map[string]bool, len(names))
	for _, n := range names {
		registered[n] = true
	}
	if reason := validateBackupMountReason(in, registered); reason != "" {
		w.fail(422, reason)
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
	if !slices.Contains(names, in.Driver) {
		w.fail(422, ReasonDriverNotRegistered)
		return 0, nil
	}
	saved, err := c.Restore(ctx, in)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	return 201, saved
}
