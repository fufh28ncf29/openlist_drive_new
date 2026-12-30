// Package nas implements the four typed NAS transports. Credentials stay in
// a per-login session, never in the device document or task payload.
package nas

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

type Input struct {
	Name     string    `json:"name"`
	Services []Service `json:"services"`
	Mappings []Mapping `json:"mappings"`
}
type Device struct {
	ID  string `json:"id"`
	Rev string `json:"rev"`
	Input
	Routes []Route `json:"routes"`
}
type Service struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Endpoints   []Endpoint `json:"endpoints"`
	InsecureTLS bool       `json:"insecureTls,omitempty"`
}
type Endpoint struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	URL      string `json:"url"`
	Priority int    `json:"priority"`
}
type Mapping struct {
	Container string        `json:"containerPath"`
	Share     string        `json:"sharePath"`
	Remote    transfer.Path `json:"remote"`
}
type Route struct {
	Service       string     `json:"serviceId"`
	Endpoint      *string    `json:"endpointId"`
	Online        bool       `json:"online"`
	Latency       int64      `json:"latencyMs,omitempty"`
	Retry         *time.Time `json:"retryAt,omitempty"`
	Authenticated bool       `json:"authenticated,omitempty"`
	Username      string     `json:"username,omitempty"`
	HasSavedCreds bool       `json:"hasSavedCreds,omitempty"`
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}$`)

func (in Input) Valid(others []Device, except string) bool {
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 256 || len(in.Services) == 0 || len(in.Services) > 32 || in.Mappings == nil {
		return false
	}
	ids := map[string]bool{}
	for _, d := range others {
		if d.ID != except {
			for _, s := range d.Services {
				ids[s.ID] = true
				for _, e := range s.Endpoints {
					ids[e.ID] = true
				}
			}
		}
	}
	for _, s := range in.Services {
		if !identifier.MatchString(s.ID) || ids[s.ID] || !slices.Contains([]string{"openlist", "qbittorrent", "tailscale", "dsm"}, s.Kind) || len(s.Endpoints) == 0 || len(s.Endpoints) > 8 {
			return false
		}
		ids[s.ID] = true
		for _, e := range s.Endpoints {
			if !identifier.MatchString(e.ID) || ids[e.ID] || !slices.Contains([]string{"lan", "tailscale", "wan"}, e.Kind) {
				return false
			}
			ids[e.ID] = true
			u, err := url.Parse(e.URL)
			if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(e.URL, "#%\\") || u.Path != "" && !files.Path(u.Path) {
				return false
			}
			ip := net.ParseIP(u.Hostname())
			if u.Scheme != "https" && !(u.Scheme == "http" && (ip.IsLoopback() || e.Kind == "lan" && ip.IsPrivate() || e.Kind == "tailscale" && tailnet(ip))) {
				return false
			}
		}
	}
	paths := map[transfer.Path]bool{}
	for _, m := range in.Mappings {
		if !transfer.ValidPath(m.Remote) || !files.Path(m.Share) || !files.Path(m.Container) || paths[m.Remote] {
			return false
		}
		paths[m.Remote] = true
	}
	return true
}
func tailnet(ip net.IP) bool {
	v := ip.To4()
	return len(v) == 4 && v[0] == 100 && v[1] >= 64 && v[1] < 128 || strings.HasPrefix(ip.String(), "fd7a:115c:a1e0:")
}
func allowInsecureTLS(e Endpoint, requested bool) bool {
	if !requested || e.Kind == "wan" {
		return false
	}
	u, err := url.Parse(e.URL)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || (e.Kind == "lan" && ip.IsPrivate()) || (e.Kind == "tailscale" && tailnet(ip))
	}
	low := strings.ToLower(host)
	return e.Kind == "lan" && (low == "localhost" || strings.HasSuffix(low, ".local") || strings.HasSuffix(low, ".lan"))
}
func (d Device) Destination(p transfer.Path) (string, error) {
	if !transfer.ValidPath(p) {
		return "", os.ErrInvalid
	}
	best, dest := 0, ""
	for _, m := range d.Mappings {
		root := m.Remote.Path
		if p.Site == m.Remote.Site && len(root) > best && (p.Path == root || strings.HasPrefix(p.Path, strings.TrimSuffix(root, "/")+"/")) {
			best, dest = len(root), path.Join(m.Container, strings.TrimPrefix(p.Path, root))
		}
	}
	if best == 0 {
		return "", os.ErrPermission
	}
	return dest, nil
}
func fingerprint(v any) string { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }

// ServiceFingerprint returns a stable digest of a service's configuration for vault scoping.
func ServiceFingerprint(s Service) string { return fingerprint(s) }
