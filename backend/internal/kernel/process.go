package kernel

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/kernel/ios"
)

// ResolveBinary finds the unmodified official OpenList executable via
// DRIVE_OPENLIST or adjacent to the current executable (Tauri externalBin).
func ResolveBinary() string {
	exeName := "openlist"
	if runtime.GOOS == "windows" {
		exeName = "openlist.exe"
	}
	if p := strings.TrimSpace(os.Getenv("DRIVE_OPENLIST")); filepath.IsAbs(p) {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	if self, err := os.Executable(); err == nil {
		dir := filepath.Dir(self)
		candidates := []string{filepath.Join(dir, exeName)}
		if runtime.GOOS == "darwin" {
			arch := runtime.GOARCH
			if arch == "amd64" {
				arch = "x86_64"
			}
			candidates = append(candidates, filepath.Join(dir, "..", "Resources", "DriveMedia", arch, exeName))
		} else {
			candidates = append(candidates, filepath.Join(dir, "DriveMedia", exeName))
		}
		for _, candidate := range candidates {
			if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
				return candidate
			}
		}
	}
	return ""
}

// Only package-defined stages are safe to expose. Never forward CLI output,
// response bodies, command arguments or local paths to diagnostics.
type startupFailure string

func (s startupFailure) Error() string { return string(s) }

func FailureStage(err error) string {
	var failure startupFailure
	switch {
	case errors.Is(err, ios.ErrPrepare):
		return "profile_preflight"
	case errors.As(err, &failure):
		return string(failure)
	default:
		return "initialization_failed"
	}
}

const startupTimeout = 90 * time.Second

// OpenList mounts all API routes under site_url's path. Never send the admin
// credential to the origin in a profile, even if the URL is absolute.
func localEndpoint(dir string, port int) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	var cfg struct {
		SiteURL string `json:"site_url"`
	}
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		return "", startupFailure("profile_preflight")
	}
	u, err := url.Parse(cfg.SiteURL)
	if err != nil || strings.Contains(u.Path, "\\") {
		return "", startupFailure("site_path_invalid")
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	return strings.TrimRight(base+(&url.URL{Path: "/" + strings.TrimLeft(u.Path, "/")}).EscapedPath(), "/"), nil
}

// ProcessHost supervises an unmodified official OpenList binary on 127.0.0.1.
type ProcessHost struct {
	binary   string
	mu       sync.Mutex
	cmd      *exec.Cmd
	done     chan struct{}
	endpoint string
	token    string
	stopping atomic.Bool
}

func NewProcess(binary string) *ProcessHost {
	return &ProcessHost{binary: binary}
}

func (p *ProcessHost) Connection() (string, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.endpoint, p.token
}

func (p *ProcessHost) Start(ctx context.Context, dir string, report func(Health)) error {
	report(Health{State: "starting", Stage: "configure"})
	bin := p.binary
	if bin == "" {
		bin = ResolveBinary()
	}
	if bin == "" {
		return startupFailure("binary_missing")
	}
	if info, err := os.Stat(bin); err != nil || !info.Mode().IsRegular() {
		return startupFailure("binary_missing")
	}
	report(Health{State: "starting", Stage: "profile_preflight"})
	if err := ios.PrepareDir(dir); err != nil {
		return err
	}
	backupDatabaseOnce(dir)
	port, err := pickFreeLoopbackPort()
	if err != nil {
		return err
	}
	if err := writeLoopbackConfig(dir, port); err != nil {
		return err
	}

	report(Health{State: "starting", Stage: "admin_token"})
	token, err := ensureAdminToken(ctx, bin, dir)
	if err != nil {
		return err
	}
	endpoint, err := localEndpoint(dir, port)
	if err != nil {
		return err
	}
	report(Health{State: "starting", Stage: "server_start"})
	version := probeVersion(ctx, bin)
	if err := ctx.Err(); err != nil {
		return err
	}

	cmd := exec.Command(bin, "server", "--data", dir)
	configureSubprocess(cmd)
	cmd.Env = cleanChildEnv()
	if err := cmd.Start(); err != nil {
		return startupFailure("server_start_failed")
	}

	done := make(chan struct{})
	p.mu.Lock()
	p.stopping.Store(false)
	p.cmd = cmd
	p.done = done
	p.endpoint = endpoint
	p.token = token
	p.mu.Unlock()

	// Serialize process-exit reporting after the final startup callback.
	bootComplete := make(chan struct{})
	defer close(bootComplete)
	go func() {
		_ = cmd.Wait()
		close(done)
		<-bootComplete
		if !p.stopping.Load() {
			report(Health{State: "failed", Stage: "process_exit"})
		}
	}()

	client := &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	report(Health{State: "starting", Stage: "server_wait"})
	wait, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	if err := waitUntilAuthenticated(wait, client, endpoint, token, done); err != nil {
		_ = p.Stop(context.Background())
		return err
	}
	report(Health{State: "starting", Stage: "storage_check"})
	client.Timeout = 20 * time.Second
	if err := ensurePrivateStorageHTTP(ctx, client, endpoint, token, dir); err != nil {
		select {
		case <-done:
			_ = p.Stop(context.Background())
			return startupFailure("process_exit")
		default:
		}
		_ = p.Stop(context.Background())
		return startupFailure("storage_failed")
	}
	report(Health{State: "ready", Stage: "authenticated", Version: version})
	return nil
}

func (p *ProcessHost) Stop(ctx context.Context) error {
	p.stopping.Store(true)
	p.mu.Lock()
	cmd := p.cmd
	done := p.done
	p.cmd = nil
	p.done = nil
	p.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return terminateSubprocess(ctx, cmd, done)
}

func backupDatabaseOnce(dir string) {
	src := filepath.Join(dir, "data.db")
	dst := filepath.Join(dir, "data.db.pre-official.bak")
	if _, err := os.Stat(dst); err == nil {
		return
	}
	info, err := os.Stat(src)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return
	}
	in, err := os.Open(src)
	if err != nil {
		return
	}
	defer in.Close()
	tmp, err := os.CreateTemp(dir, ".data-bak-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	_, copyErr := io.Copy(tmp, in)
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil || os.Rename(name, dst) != nil {
		_ = os.Remove(name)
	}
}

func pickFreeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

func writeLoopbackConfig(dir string, port int) error {
	file := filepath.Join(dir, "config.json")
	cfg := map[string]any{}
	if raw, err := os.ReadFile(file); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	scheme, _ := cfg["scheme"].(map[string]any)
	if scheme == nil {
		scheme = map[string]any{}
	}
	scheme["address"] = "127.0.0.1"
	scheme["http_port"] = port
	scheme["https_port"] = -1
	scheme["force_https"] = false
	scheme["unix_file"] = ""
	cfg["scheme"] = scheme

	dbCfg, _ := cfg["database"].(map[string]any)
	if dbCfg == nil {
		dbCfg = map[string]any{}
	}
	if dbType, _ := dbCfg["type"].(string); dbType == "" || dbType == "sqlite3" {
		dbCfg["type"] = "sqlite3"
		dbCfg["db_file"] = filepath.Join(dir, "data.db")
	}
	cfg["database"] = dbCfg

	cfg["temp_dir"] = filepath.Join(dir, "temp")
	cfg["bleve_dir"] = filepath.Join(dir, "bleve")
	logCfg, _ := cfg["log"].(map[string]any)
	if logCfg == nil {
		logCfg = map[string]any{}
	}
	logCfg["enable"] = false
	logCfg["name"] = filepath.Join(dir, "log", "log.log")
	cfg["log"] = logCfg

	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(body)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Rename(name, file); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func ensureAdminToken(ctx context.Context, bin, dir string) (string, error) {
	pass, err := randomHex(24)
	if err != nil {
		return "", err
	}
	tctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, bin, "admin", "token", "--data", dir)
	configureSubprocess(cmd)
	// Pass random initial password strictly via child env, never argv or logs.
	// Existing databases ignore OPENLIST_ADMIN_PASSWORD and keep existing users.
	cmd.Env = append(cleanChildEnv(), "OPENLIST_ADMIN_PASSWORD="+pass)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(tctx.Err(), context.DeadlineExceeded) {
			return "", startupFailure("admin_token_timeout")
		}
		return "", startupFailure("admin_token_failed")
	}
	token := parseAdminToken(out)
	if token == "" {
		return "", startupFailure("admin_token_missing")
	}
	return token, nil
}

func cleanChildEnv() []string {
	env := []string{}
	for _, entry := range os.Environ() {
		if strings.HasPrefix(strings.ToUpper(entry), "OPENLIST_") {
			continue
		}
		env = append(env, entry)
	}
	return env
}

func parseAdminToken(out []byte) string {
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if after, ok := strings.CutPrefix(line, "Admin token:"); ok {
			if tok := strings.TrimSpace(after); tok != "" {
				return tok
			}
		}
	}
	return ""
}

func probeVersion(ctx context.Context, bin string) string {
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, bin, "version")
	configureSubprocess(cmd)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "official"
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if after, ok := strings.CutPrefix(line, "Version:"); ok {
			if v := strings.TrimSpace(after); v != "" {
				return v
			}
		}
	}
	return "official"
}

func waitUntilAuthenticated(ctx context.Context, client *http.Client, endpoint, token string, done <-chan struct{}) error {
	retry := time.NewTimer(0)
	defer retry.Stop()
	interval := 150 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return startupFailure("server_timeout")
			}
			return ctx.Err()
		case <-done:
			return startupFailure("process_exit")
		case <-retry.C:
		}
		req, err := http.NewRequestWithContext(ctx, "GET", endpoint+"/api/me", nil)
		if err != nil {
			return startupFailure("site_path_invalid")
		}
		req.Header.Set("Authorization", token)
		resp, err := client.Do(req)
		if err == nil {
			var res struct {
				Code int `json:"code"`
			}
			decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res)
			_ = resp.Body.Close()
			switch {
			case resp.StatusCode == 200 && decodeErr == nil && res.Code == 200:
				return nil
			case resp.StatusCode == 401 || resp.StatusCode == 403 || res.Code == 401 || res.Code == 403:
				return startupFailure("admin_auth_failed")
			case resp.StatusCode == 404 || resp.StatusCode/100 == 3:
				return startupFailure("site_path_invalid")
			}
		}
		retry.Reset(interval)
		interval = min(2*interval, time.Second)
	}
}

func openlistAPICall(ctx context.Context, client *http.Client, endpoint, token, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("openlist status %d", resp.StatusCode)
	}
	var env struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return err
	}
	if env.Code != 200 {
		return fmt.Errorf("openlist api code %d", env.Code)
	}
	if out != nil && len(env.Data) > 0 {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

func ensurePrivateStorageHTTP(ctx context.Context, client *http.Client, endpoint, token, dir string) error {
	const mount = "/本机文件"
	const marker = "drive-managed-v1"
	filesDir := filepath.Join(dir, "Files")
	if err := os.MkdirAll(filesDir, 0700); err != nil {
		return err
	}
	if st, err := os.Lstat(filesDir); err != nil || !st.IsDir() {
		return errors.New("invalid private storage")
	}
	data, err := json.Marshal(map[string]string{"root_folder_path": filesDir, "mkdir_perm": "700"})
	if err != nil {
		return err
	}
	var list struct {
		Total   int `json:"total"`
		Content []struct {
			ID       uint64 `json:"id"`
			Mount    string `json:"mount_path"`
			Driver   string `json:"driver"`
			Remark   string `json:"remark"`
			Disabled bool   `json:"disabled"`
			Addition string `json:"addition"`
		} `json:"content"`
	}
	if err := openlistAPICall(ctx, client, endpoint, token, "GET", "/api/admin/storage/list?page=1&per_page=100", nil, &list); err != nil {
		return err
	}
	if list.Total == 0 {
		return openlistAPICall(ctx, client, endpoint, token, "POST", "/api/admin/storage/create", map[string]any{
			"mount_path": mount,
			"remark":     marker,
			"driver":     "Local",
			"addition":   string(data),
		}, nil)
	}
	for _, s := range list.Content {
		if s.Mount != mount {
			continue
		}
		if s.Driver != "Local" || s.Remark != marker || s.Disabled {
			return nil
		}
		var current map[string]any
		if json.Unmarshal([]byte(s.Addition), &current) == nil {
			if p, _ := current["root_folder_path"].(string); p == filesDir {
				return nil
			}
		}
		var full map[string]any
		if err := openlistAPICall(ctx, client, endpoint, token, "GET", "/api/admin/storage/get?id="+strconv.FormatUint(s.ID, 10), nil, &full); err != nil {
			return err
		}
		full["addition"] = string(data)
		return openlistAPICall(ctx, client, endpoint, token, "POST", "/api/admin/storage/update", full, nil)
	}
	return nil
}
