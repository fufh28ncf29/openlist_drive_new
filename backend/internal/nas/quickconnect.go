package nas

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// QuickConnectEndpoint represents a verified Synology QuickConnect route candidate.
type QuickConnectEndpoint struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Kind    string `json:"kind"` // "lan" | "wan" | "relay"
	BaseURL string `json:"baseUrl"`
}

// QuickConnectResult summarizes the resolved endpoints and preferred route note.
type QuickConnectResult struct {
	ID        string                 `json:"quickConnectId"`
	Endpoints []QuickConnectEndpoint `json:"endpoints"`
	RouteNote string                 `json:"routeNote"`
}

// QuickConnectError carries a machine-readable reason code matching Glass/LanStash.
type QuickConnectError struct {
	Code    string
	Message string
}

func (e *QuickConnectError) Error() string { return e.Message }

var defaultQuickConnectControls = []string{
	"https://global.quickconnect.to/Serv.php",
	"https://global.quickconnect.cn/Serv.php",
}

// QuickConnectResolver ports LanStashQuickConnectResolver (`get_server_info`, regional `sites`,
// `request_tunnel`, trusted domain checks, and `pingpong.cgi` `ezid` MD5 verification).
type QuickConnectResolver struct {
	Client       *http.Client
	ControlURLs  []string
	RelayBaseFn  func(host, pingPongPath string) string
	TrustAllHost bool // only for local httptest unit tests
}

func NewQuickConnectResolver() *QuickConnectResolver {
	return &QuickConnectResolver{
		Client: &http.Client{
			Timeout:       20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		ControlURLs: append([]string(nil), defaultQuickConnectControls...),
	}
}

// IsQuickConnectID validates a Synology QuickConnect ID format.
func IsQuickConnectID(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) < 2 || len(s) > 63 {
		return false
	}
	if strings.ContainsAny(s, ":/\\.") || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func isValidHostLabel(label string) bool {
	if len(label) < 1 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := 0; i < len(label); i++ {
		c := label[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func isTrustedControlHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if !strings.HasSuffix(h, ".quickconnect.to") && !strings.HasSuffix(h, ".quickconnect.cn") {
		return false
	}
	for _, lbl := range strings.Split(h, ".") {
		if !isValidHostLabel(lbl) {
			return false
		}
	}
	return true
}

func isTrustedDirectHost(host string) bool {
	labels := strings.Split(strings.ToLower(strings.TrimSpace(host)), ".")
	if len(labels) < 4 {
		return false
	}
	n := len(labels)
	if labels[n-3] != "direct" || labels[n-2] != "quickconnect" || (labels[n-1] != "to" && labels[n-1] != "cn") {
		return false
	}
	for _, lbl := range labels {
		if !isValidHostLabel(lbl) {
			return false
		}
	}
	return true
}

func isTrustedRelayHost(host string) bool {
	labels := strings.Split(strings.ToLower(strings.TrimSpace(host)), ".")
	if len(labels) != 4 || labels[2] != "quickconnect" || (labels[3] != "to" && labels[3] != "cn") {
		return false
	}
	return isValidHostLabel(labels[0]) && isValidHostLabel(labels[1])
}

type qcResponse struct {
	Errno  int      `json:"errno"`
	Sites  []string `json:"sites"`
	Server struct {
		DSState      string `json:"ds_state"`
		ServerID     string `json:"serverID"`
		PingPongPath string `json:"pingpong_path"`
	} `json:"server"`
	Service struct {
		Port      int    `json:"port"`
		RelayIP   string `json:"relay_ip"`
		RelayPort int    `json:"relay_port"`
	} `json:"service"`
	SmartDNS struct {
		Host string            `json:"host"`
		Lan  []json.RawMessage `json:"lan"`
	} `json:"smartdns"`
	Env struct {
		RelayRegion string `json:"relay_region"`
		ControlHost string `json:"control_host"`
	} `json:"env"`
}

func (r *QuickConnectResolver) send(ctx context.Context, command string, stopWhenSuccess bool, id, controlURL string) ([]qcResponse, error) {
	payload := []map[string]any{{
		"version":           1,
		"command":           command,
		"stop_when_error":   false,
		"stop_when_success": stopWhenSuccess,
		"id":                "mainapp_https",
		"serverID":          id,
		"is_gofile":         false,
		"path":              "",
	}}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	timeout := 15 * time.Second
	if command == "request_tunnel" {
		timeout = 30 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, "POST", controlURL, bytes.NewReader(body))
	if err != nil {
		return nil, &QuickConnectError{Code: "invalid_request", Message: "QuickConnect 地址无效"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OpenListDrive-LanStash/1.0")

	cli := r.Client
	if cli == nil {
		cli = NewQuickConnectResolver().Client
	}
	res, err := cli.Do(req)
	if err != nil {
		return nil, &QuickConnectError{Code: "service_unavailable", Message: "QuickConnect 网络不可达"}
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return nil, &QuickConnectError{Code: "service_unavailable", Message: fmt.Sprintf("QuickConnect 控制服务器返回 HTTP %d", res.StatusCode)}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		return nil, &QuickConnectError{Code: "invalid_response", Message: "QuickConnect 响应体异常"}
	}
	var out []qcResponse
	if json.Unmarshal(raw, &out) != nil {
		return nil, &QuickConnectError{Code: "invalid_response", Message: "QuickConnect 响应格式异常"}
	}
	return out, nil
}

func (r *QuickConnectResolver) queryServerInfo(ctx context.Context, id string) ([]qcResponse, error) {
	controls := r.ControlURLs
	if len(controls) == 0 {
		controls = defaultQuickConnectControls
	}
	pending := append([]string(nil), controls...)
	scheduled := map[string]bool{}
	for _, u := range pending {
		scheduled[u] = true
	}
	var lastErr error
	for len(pending) > 0 {
		target := pending[0]
		pending = pending[1:]
		responses, err := r.send(ctx, "get_server_info", false, id, target)
		if err != nil {
			lastErr = err
			continue
		}
		for _, item := range responses {
			if item.Errno == 0 {
				return responses, nil
			}
			for _, site := range item.Sites {
				host := strings.ToLower(strings.TrimSpace(site))
				if !r.TrustAllHost && !isTrustedControlHost(host) {
					return nil, &QuickConnectError{Code: "invalid_response", Message: "QuickConnect 返回了不受信任的站点域名"}
				}
				nextURL := "https://" + host + "/Serv.php"
				if len(scheduled) < 8 && !scheduled[nextURL] {
					scheduled[nextURL] = true
					pending = append(pending, nextURL)
				}
			}
		}
		lastErr = &QuickConnectError{Code: "not_found", Message: "未找到对应的 QuickConnect ID"}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, &QuickConnectError{Code: "service_unavailable", Message: "QuickConnect 服务暂不可用"}
}

func (r *QuickConnectResolver) decodeDirect(responses []qcResponse) ([]QuickConnectEndpoint, *qcResponse, error) {
	var okItem *qcResponse
	for i := range responses {
		if responses[i].Errno == 0 {
			okItem = &responses[i]
			break
		}
	}
	if okItem == nil {
		return nil, nil, &QuickConnectError{Code: "not_found", Message: "未找到对应的 QuickConnect ID"}
	}
	if !strings.EqualFold(okItem.Server.DSState, "CONNECTED") {
		return nil, okItem, &QuickConnectError{Code: "offline", Message: "群晖 NAS 当前在 QuickConnect 中显示为离线"}
	}
	port := okItem.Service.Port
	if port < 1 || port > 65535 {
		return nil, okItem, &QuickConnectError{Code: "no_direct_route", Message: "QuickConnect 无可用直连路线"}
	}
	seen := map[string]bool{}
	var endpoints []QuickConnectEndpoint
	addHost := func(rawHost, kind string) {
		h := strings.ToLower(strings.TrimSpace(rawHost))
		if h == "" || seen[h] {
			return
		}
		if !r.TrustAllHost && !isTrustedDirectHost(h) {
			return
		}
		seen[h] = true
		base := fmt.Sprintf("https://%s:%d", h, port)
		if port == 443 {
			base = "https://" + h
		}
		endpoints = append(endpoints, QuickConnectEndpoint{Host: h, Port: port, Kind: kind, BaseURL: base})
	}
	for _, raw := range okItem.SmartDNS.Lan {
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			addHost(s, "lan")
			continue
		}
		var obj struct {
			Host string `json:"host"`
		}
		if json.Unmarshal(raw, &obj) == nil && obj.Host != "" {
			addHost(obj.Host, "lan")
		}
	}
	addHost(okItem.SmartDNS.Host, "wan")
	if len(endpoints) == 0 {
		return nil, okItem, &QuickConnectError{Code: "no_direct_route", Message: "QuickConnect 无可用直连路线"}
	}
	return endpoints, okItem, nil
}

func (r *QuickConnectResolver) verifyRelay(ctx context.Context, host, serverID, pingPongPath string) error {
	if !strings.HasPrefix(pingPongPath, "/") || len(pingPongPath) > 2048 || strings.Contains(pingPongPath, "://") || strings.Contains(pingPongPath, "#") {
		return &QuickConnectError{Code: "invalid_response", Message: "QuickConnect 中继校验路径异常"}
	}
	sum := md5.Sum([]byte(serverID))
	expected := strings.ToLower(hex.EncodeToString(sum[:]))
	target := "https://" + host + pingPongPath
	if r.RelayBaseFn != nil {
		target = r.RelayBaseFn(host, pingPongPath)
	}
	cli := r.Client
	if cli == nil {
		cli = NewQuickConnectResolver().Client
	}
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
		if err != nil {
			return &QuickConnectError{Code: "invalid_response", Message: "QuickConnect 中继地址无效"}
		}
		req.Header.Set("Accept", "application/json")
		res, err := cli.Do(req)
		if err == nil {
			raw, readErr := io.ReadAll(io.LimitReader(res.Body, 1<<20))
			res.Body.Close()
			if readErr == nil && res.StatusCode/100 == 2 {
				var body struct {
					Ezid string `json:"ezid"`
				}
				if json.Unmarshal(raw, &body) == nil && body.Ezid != "" {
					if !strings.EqualFold(body.Ezid, expected) {
						return &QuickConnectError{Code: "identity_mismatch", Message: "QuickConnect 中继服务器身份校验失败，已禁止发送凭据"}
					}
					return nil
				}
			}
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
	return &QuickConnectError{Code: "relay_unavailable", Message: "QuickConnect 中继握手未就绪"}
}

// Resolve resolves a QuickConnect ID to verified direct endpoints and (optionally) official verified relay.
func (r *QuickConnectResolver) Resolve(ctx context.Context, id string, allowRelay bool) (QuickConnectResult, error) {
	cleanID := strings.TrimSpace(id)
	if !IsQuickConnectID(cleanID) {
		return QuickConnectResult{}, &QuickConnectError{Code: "invalid_id", Message: "无效的 QuickConnect ID"}
	}
	responses, err := r.queryServerInfo(ctx, cleanID)
	if err != nil {
		return QuickConnectResult{}, err
	}
	endpoints, okItem, err := r.decodeDirect(responses)
	if err == nil && len(endpoints) > 0 {
		note := "QuickConnect 外网直连"
		for _, ep := range endpoints {
			if ep.Kind == "lan" {
				note = "QuickConnect 局域网直连"
				break
			}
		}
		return QuickConnectResult{ID: cleanID, Endpoints: endpoints, RouteNote: note}, nil
	}
	var qcErr *QuickConnectError
	if !allowRelay || !errors.As(err, &qcErr) || qcErr.Code != "no_direct_route" || okItem == nil {
		return QuickConnectResult{}, err
	}
	controlHost := strings.ToLower(strings.TrimSpace(okItem.Env.ControlHost))
	if controlHost == "" || (!r.TrustAllHost && !isTrustedControlHost(controlHost)) {
		return QuickConnectResult{}, &QuickConnectError{Code: "invalid_response", Message: "QuickConnect 控制节点响应无效"}
	}
	controlURL := "https://" + controlHost + "/Serv.php"
	if r.TrustAllHost && len(r.ControlURLs) > 0 {
		controlURL = r.ControlURLs[0]
	}
	tunnelResps, err := r.send(ctx, "request_tunnel", true, cleanID, controlURL)
	if err != nil {
		return QuickConnectResult{}, err
	}
	for _, it := range tunnelResps {
		if it.Errno == 19 {
			return QuickConnectResult{}, &QuickConnectError{Code: "relay_disabled", Message: "NAS 未开启 QuickConnect 中继服务"}
		}
	}
	var relayItem *qcResponse
	for i := range tunnelResps {
		if tunnelResps[i].Errno == 0 {
			relayItem = &tunnelResps[i]
			break
		}
	}
	if relayItem == nil || relayItem.Service.RelayIP == "" || relayItem.Service.RelayPort < 1 || relayItem.Service.RelayPort > 65535 || relayItem.Server.ServerID == "" {
		return QuickConnectResult{}, &QuickConnectError{Code: "relay_unavailable", Message: "QuickConnect 中继信息不完整"}
	}
	region := strings.ToLower(strings.TrimSpace(relayItem.Env.RelayRegion))
	envControl := strings.ToLower(strings.TrimSpace(relayItem.Env.ControlHost))
	if !isValidHostLabel(region) || (!r.TrustAllHost && !isTrustedControlHost(envControl)) {
		return QuickConnectResult{}, &QuickConnectError{Code: "relay_unavailable", Message: "QuickConnect 中继区域信息无效"}
	}
	tld := "to"
	if strings.HasSuffix(envControl, ".quickconnect.cn") {
		tld = "cn"
	}
	relayHost := fmt.Sprintf("%s.%s.quickconnect.%s", strings.ToLower(cleanID), region, tld)
	if !r.TrustAllHost && !isTrustedRelayHost(relayHost) {
		return QuickConnectResult{}, &QuickConnectError{Code: "invalid_response", Message: "QuickConnect 中继域名不受信任"}
	}
	pingPath := relayItem.Server.PingPongPath
	if pingPath == "" {
		pingPath = "/webman/pingpong.cgi?action=cors&quickconnect=true"
	}
	if err := r.verifyRelay(ctx, relayHost, relayItem.Server.ServerID, pingPath); err != nil {
		return QuickConnectResult{}, err
	}
	ep := QuickConnectEndpoint{
		Host:    relayHost,
		Port:    443,
		Kind:    "wan",
		BaseURL: "https://" + relayHost,
	}
	return QuickConnectResult{
		ID:        cleanID,
		Endpoints: []QuickConnectEndpoint{ep},
		RouteNote: "QuickConnect 官方中继（已验证 ezid）",
	}, nil
}
