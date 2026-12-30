package tools

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HardwareProfile describes host compute and cache storage capacity for Glass-ported RcloneAutoTuner.
type HardwareProfile struct {
	TotalRAMBytes  uint64 `json:"totalRamBytes"`
	CacheFreeBytes uint64 `json:"cacheFreeBytes"`
	CPUCount       int    `json:"cpuCount"`
}

// VFSPlan contains hardware-aware rclone VFS tuning parameters ported from OpenListDrive-Glass
// (`RcloneAutoTuner.cs` on Windows and `RcloneMountManager.swift` on macOS).
type VFSPlan struct {
	Preset                  string `json:"preset"`
	Engine                  string `json:"engine"`
	VFSCacheMode            string `json:"vfsCacheMode"`
	VFSCacheMaxSizeMB       int64  `json:"vfsCacheMaxSizeMb"`
	VFSReadChunkSizeMB      int    `json:"vfsReadChunkSizeMb"`
	VFSReadChunkSizeLimitMB int    `json:"vfsReadChunkSizeLimitMb"`
	VFSReadAheadMB          int    `json:"vfsReadAheadMb"`
	BufferSizeMB            int    `json:"bufferSizeMb"`
	MultiThreadStreams      int    `json:"multiThreadStreams"`
	MultiThreadCutoffMB     int    `json:"multiThreadCutoffMb"`
	Transfers               int    `json:"transfers"`
	DirCacheTime            string `json:"dirCacheTime"`
	AttrTimeout             string `json:"attrTimeout"`
	VFSWriteBack            string `json:"vfsWriteBack"`
	NetworkMode             bool   `json:"networkMode"`
	Summary                 string `json:"summary"`
}

// MountCapabilities reports which desktop filesystem mount engines are actually available on this host.
type MountCapabilities struct {
	Supported         bool   `json:"supported"`
	Platform          string `json:"platform"`
	RcloneAvailable   bool   `json:"rcloneAvailable"`
	RcloneVersion     string `json:"rcloneVersion,omitempty"`
	FinderWebDAV      bool   `json:"finderWebdav"`
	RcloneNFSMount    bool   `json:"rcloneNfsmount"`
	RcloneFuseT       bool   `json:"rcloneFuset"`
	RcloneWinFsp      bool   `json:"rcloneWinfsp"`
	RcloneLinuxFuse   bool   `json:"rcloneLinuxFuse"`
	RecommendedEngine string `json:"recommendedEngine,omitempty"`
}

// ActiveMount describes a live desktop mount managed by MountManager or detected from macOS Finder.
type ActiveMount struct {
	ID         string    `json:"id"`
	SiteID     string    `json:"siteId,omitempty"`
	Engine     string    `json:"engine"`
	Preset     string    `json:"preset,omitempty"`
	RemotePath string    `json:"remotePath"`
	MountPoint string    `json:"mountPoint"`
	SourceURL  string    `json:"sourceUrl,omitempty"`
	Status     string    `json:"status"`
	Summary    string    `json:"summary,omitempty"`
	BWLimit    string    `json:"bwLimit,omitempty"`
	RCAddr     string    `json:"rcAddr,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	Managed    bool      `json:"managed"`
}

// MountRequest specifies parameters to mount an OpenList / WebDAV endpoint onto the desktop OS.
type MountRequest struct {
	ID         string
	SiteID     string
	Engine     string // "finder_webdav" | "rclone_nfsmount" | "rclone_mount"
	Preset     string // "streaming" | "light" | "high_throughput"
	WebDAVURL  string // e.g. http://127.0.0.1:5244/dav or https://example.com/dav
	Username   string
	Password   string
	RemotePath string // e.g. "/" or "/Movies"
	MountPoint string // e.g. "Z:" on Windows or "/Users/.../OpenListDrive/mount" on macOS/Linux
	BWLimit    string // optional rclone --bwlimit value like "20M" or "500K"
	ReadOnly   bool
	CacheDir   string
}

var (
	ErrDesktopMountUnsupported = errors.New("desktop mount unsupported on this platform")
	ErrMountEngineUnavailable  = errors.New("requested mount engine unavailable")
)

// Standard rclone password obscure key (documented in rclone/fs/config/obscure).
// Obscuring in-process keeps plaintext WebDAV passwords out of process command-line arguments.
var rcloneCryptKey = []byte{
	0x9c, 0x93, 0x5b, 0x48, 0x73, 0x0a, 0x55, 0x43,
	0xbf, 0xd7, 0xfd, 0x63, 0xc8, 0x86, 0xa9, 0x2b,
	0xd3, 0x90, 0x19, 0x8e, 0xb8, 0x12, 0x8a, 0xfb,
	0xf4, 0xde, 0x16, 0x2b, 0x8b, 0x95, 0xf6, 0x38,
}

// ObscureRclonePassword encodes a password in rclone's native obscured format without spawning a process.
func ObscureRclonePassword(plain string) (string, error) {
	block, err := aes.NewCipher(rcloneCryptKey)
	if err != nil {
		return "", err
	}
	buf := make([]byte, aes.BlockSize+len(plain))
	iv := buf[:aes.BlockSize]
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", err
	}
	cipher.NewCTR(block, iv).XORKeyStream(buf[aes.BlockSize:], []byte(plain))
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// DetectHardware returns the host's RAM, CPU, and free disk capacity for the given cache directory.
func DetectHardware(cacheDir string) HardwareProfile {
	return detectHardware(cacheDir)
}

// ComputeVFSPlan computes hardware-aware VFS parameters ported from OpenListDrive-Glass.
func ComputeVFSPlan(preset, engine string, hw HardwareProfile, macOS bool) VFSPlan {
	switch preset {
	case "light", "high_throughput", "streaming":
	default:
		preset = "streaming"
	}
	ramGB := float64(hw.TotalRAMBytes) / float64(1<<30)
	freeDiskMB := int64(hw.CacheFreeBytes / (1 << 20))
	safeDiskCapMB := max(int64(2048), int64(float64(freeDiskMB)*0.20))

	var p VFSPlan
	p.Preset = preset
	p.Engine = engine
	p.AttrTimeout = "5m"
	p.VFSWriteBack = "5s"
	p.NetworkMode = !macOS

	var presetDiskCapMB int64
	if macOS {
		// Mirror Glass macOS Finder-safe adaptive profile: 1M initial chunk + 0 read-ahead
		// prevents Finder/QuickLook 4KB probes from causing multi-GB bandwidth storms.
		switch preset {
		case "light":
			p.VFSCacheMode = "writes"
			presetDiskCapMB = 4096
			p.VFSReadChunkSizeMB = 1
			p.VFSReadChunkSizeLimitMB = 32
			p.VFSReadAheadMB = 0
			p.BufferSizeMB = 4
			p.MultiThreadStreams = 1
			p.MultiThreadCutoffMB = 256
			p.Transfers = 2
			p.DirCacheTime = "24h"
		case "high_throughput":
			p.VFSCacheMode = "full"
			presetDiskCapMB = 30720
			p.VFSReadChunkSizeMB = 4
			p.VFSReadChunkSizeLimitMB = 128
			if ramGB <= 8 {
				p.VFSReadAheadMB, p.BufferSizeMB = 16, 16
			} else {
				p.VFSReadAheadMB, p.BufferSizeMB = 32, 32
			}
			if ramGB > 16 && hw.CPUCount >= 8 {
				p.MultiThreadStreams = 4
			} else {
				p.MultiThreadStreams = 3
			}
			p.MultiThreadCutoffMB = 64
			p.Transfers = 4
			p.DirCacheTime = "72h"
		default: // streaming
			p.VFSCacheMode = "full"
			presetDiskCapMB = 12288
			p.VFSReadChunkSizeMB = 1
			p.VFSReadChunkSizeLimitMB = 64
			p.VFSReadAheadMB = 0
			if ramGB <= 8 {
				p.BufferSizeMB, p.MultiThreadStreams = 8, 2
			} else {
				p.BufferSizeMB, p.MultiThreadStreams = 16, 3
			}
			p.MultiThreadCutoffMB = 128
			p.Transfers = 3
			p.DirCacheTime = "72h"
		}
	} else {
		// Mirror Glass Windows/Linux desktop RcloneAutoTuner.cs tiers.
		switch preset {
		case "light":
			p.VFSCacheMode = "writes"
			presetDiskCapMB = 5120
			p.VFSReadChunkSizeMB = 16
			p.VFSReadChunkSizeLimitMB = 256
			switch {
			case ramGB <= 8:
				p.VFSReadAheadMB, p.BufferSizeMB = 32, 16
			case ramGB <= 16:
				p.VFSReadAheadMB, p.BufferSizeMB = 64, 32
			default:
				p.VFSReadAheadMB, p.BufferSizeMB = 128, 32
			}
			p.MultiThreadStreams = 2
			p.MultiThreadCutoffMB = 128
			p.Transfers = 2
			p.DirCacheTime = "24h"
		case "high_throughput":
			p.VFSCacheMode = "full"
			presetDiskCapMB = 51200
			p.VFSReadChunkSizeMB = 32
			p.VFSReadChunkSizeLimitMB = 1024
			switch {
			case ramGB <= 8:
				p.VFSReadAheadMB, p.BufferSizeMB = 128, 32
			case ramGB <= 16:
				p.VFSReadAheadMB, p.BufferSizeMB = 256, 64
			default:
				p.VFSReadAheadMB, p.BufferSizeMB = 512, 64
			}
			if ramGB > 16 && hw.CPUCount >= 8 {
				p.MultiThreadStreams = 6
			} else {
				p.MultiThreadStreams = 4
			}
			p.MultiThreadCutoffMB = 32
			p.Transfers = 6
			p.DirCacheTime = "72h"
		default: // streaming
			p.VFSCacheMode = "full"
			presetDiskCapMB = 20480
			p.VFSReadChunkSizeMB = 16
			p.VFSReadChunkSizeLimitMB = 512
			switch {
			case ramGB <= 8:
				p.VFSReadAheadMB, p.BufferSizeMB, p.MultiThreadStreams = 64, 16, 2
			case ramGB <= 16:
				p.VFSReadAheadMB, p.BufferSizeMB, p.MultiThreadStreams = 128, 32, 4
			default:
				p.VFSReadAheadMB, p.BufferSizeMB, p.MultiThreadStreams = 256, 64, 4
			}
			p.MultiThreadCutoffMB = 64
			p.Transfers = 4
			p.DirCacheTime = "72h"
		}
	}

	p.VFSCacheMaxSizeMB = max(int64(1024), min(presetDiskCapMB, safeDiskCapMB))
	presetLabel := map[string]string{
		"light":           "轻量省空间",
		"streaming":       "影音流畅",
		"high_throughput": "高速大文件",
	}[preset]
	aheadLabel := "按需零预读"
	if p.VFSReadAheadMB > 0 {
		aheadLabel = fmt.Sprintf("预读 %dM", p.VFSReadAheadMB)
	}
	p.Summary = fmt.Sprintf("%s · cache=%s(%.1fG) · chunk=%dM→%dM · %s · 并发=%d",
		presetLabel, p.VFSCacheMode, float64(p.VFSCacheMaxSizeMB)/1024.0,
		p.VFSReadChunkSizeMB, p.VFSReadChunkSizeLimitMB, aheadLabel, p.Transfers)
	return p
}

// DetectMountCapabilities probes desktop filesystem mount capabilities without running untrusted commands.
func DetectMountCapabilities() MountCapabilities {
	c := MountCapabilities{Platform: runtime.GOOS}
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return c
	}
	c.Supported = true
	for _, t := range List() {
		if t.Name == "rclone" && t.Available {
			c.RcloneAvailable = true
			c.RcloneVersion = t.Version
		}
	}
	switch runtime.GOOS {
	case "darwin":
		if _, err := os.Stat("/usr/bin/osascript"); err == nil {
			if _, err := os.Stat("/usr/sbin/diskutil"); err == nil {
				c.FinderWebDAV = true
			}
		}
		if c.RcloneAvailable {
			c.RcloneNFSMount = true
			for _, p := range []string{"/usr/local/lib/libfuse-t.dylib", "/opt/homebrew/lib/libfuse-t.dylib", "/Library/Filesystems/macfuse.fs"} {
				if _, err := os.Stat(p); err == nil {
					c.RcloneFuseT = true
					break
				}
			}
		}
		switch {
		case c.RcloneNFSMount:
			c.RecommendedEngine = "rclone_nfsmount"
		case c.FinderWebDAV:
			c.RecommendedEngine = "finder_webdav"
		}
	case "windows":
		if c.RcloneAvailable {
			for _, p := range []string{
				`C:\Program Files (x86)\WinFsp\bin\winfsp-x64.dll`,
				`C:\Program Files\WinFsp\bin\winfsp-x64.dll`,
			} {
				if _, err := os.Stat(p); err == nil {
					c.RcloneWinFsp = true
					break
				}
			}
			if c.RcloneWinFsp {
				c.RecommendedEngine = "rclone_mount"
			}
		}
	case "linux":
		if c.RcloneAvailable {
			if _, err := os.Stat("/dev/fuse"); err == nil {
				c.RcloneLinuxFuse = true
				c.RecommendedEngine = "rclone_mount"
			}
		}
	}
	return c
}

// ParseDarwinWebDAVMounts parses macOS `/sbin/mount` output for active Finder WebDAV volumes.
func ParseDarwinWebDAVMounts(raw string) []ActiveMount {
	var out []ActiveMount
	for _, line := range strings.Split(raw, "\n") {
		if !strings.Contains(line, "webdav") {
			continue
		}
		parts := strings.SplitN(line, " on ", 2)
		if len(parts) != 2 {
			continue
		}
		source := strings.TrimSpace(parts[0])
		right := parts[1]
		mountPoint := strings.TrimSpace(strings.SplitN(right, " (", 2)[0])
		if mountPoint == "" {
			continue
		}
		// Never expose embedded credentials if /sbin/mount prints user:pass@host.
		if u, err := url.Parse(source); err == nil {
			u.User = nil
			source = u.String()
		}
		out = append(out, ActiveMount{
			ID:         "finder:" + mountPoint,
			Engine:     "finder_webdav",
			RemotePath: "/",
			MountPoint: mountPoint,
			SourceURL:  source,
			Status:     "mounted",
			Summary:    "macOS Finder 原生 WebDAV",
			Managed:    false,
		})
	}
	return out
}

// ValidBWLimit validates an optional rclone bandwidth limit expression (e.g. "20M", "500K", "10M:2M").
func ValidBWLimit(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 32 {
		return false
	}
	for _, part := range strings.Split(s, ":") {
		if len(part) < 1 || len(part) > 12 {
			return false
		}
		last := part[len(part)-1]
		num := part
		if strings.ContainsRune("KkMmGgBb", rune(last)) {
			num = part[:len(part)-1]
		}
		if num == "" {
			return false
		}
		v, err := strconv.ParseFloat(num, 64)
		if err != nil || v <= 0 || v > 1e9 {
			return false
		}
	}
	return true
}

// BuildRcloneMountCommand builds argv and environment variables for `rclone mount` / `rclone nfsmount`.
// Plaintext credentials are NEVER placed on the command line.
func BuildRcloneMountCommand(req MountRequest, plan VFSPlan, rcAddr, rcUser, rcPass string) ([]string, []string, error) {
	if req.WebDAVURL == "" || req.MountPoint == "" {
		return nil, nil, os.ErrInvalid
	}
	if !ValidBWLimit(req.BWLimit) {
		return nil, nil, os.ErrInvalid
	}
	subcmd := "mount"
	if req.Engine == "rclone_nfsmount" {
		subcmd = "nfsmount"
	}
	remoteRoot := path.Clean("/" + strings.TrimSpace(req.RemotePath))
	remoteSpec := "openlist:"
	if remoteRoot != "/" {
		remoteSpec = "openlist:" + strings.TrimPrefix(remoteRoot, "/")
	}

	args := []string{
		subcmd,
		remoteSpec,
		req.MountPoint,
		"--config", os.DevNull,
		"--vfs-cache-mode", plan.VFSCacheMode,
		"--vfs-cache-max-size", fmt.Sprintf("%dM", plan.VFSCacheMaxSizeMB),
		"--vfs-read-chunk-size", fmt.Sprintf("%dM", plan.VFSReadChunkSizeMB),
		"--vfs-read-chunk-size-limit", fmt.Sprintf("%dM", plan.VFSReadChunkSizeLimitMB),
		"--buffer-size", fmt.Sprintf("%dM", plan.BufferSizeMB),
		"--multi-thread-streams", strconv.Itoa(plan.MultiThreadStreams),
		"--multi-thread-cutoff", fmt.Sprintf("%dM", plan.MultiThreadCutoffMB),
		"--transfers", strconv.Itoa(plan.Transfers),
		"--dir-cache-time", plan.DirCacheTime,
		"--attr-timeout", plan.AttrTimeout,
		"--vfs-write-back", plan.VFSWriteBack,
		"--no-modtime",
	}
	if plan.VFSReadAheadMB > 0 {
		args = append(args, "--vfs-read-ahead", fmt.Sprintf("%dM", plan.VFSReadAheadMB))
	}
	if req.CacheDir != "" {
		args = append(args, "--cache-dir", req.CacheDir)
	}
	if req.ReadOnly {
		args = append(args, "--read-only")
	}
	if req.BWLimit != "" {
		args = append(args, "--bwlimit", req.BWLimit)
	}
	if plan.NetworkMode && runtime.GOOS == "windows" {
		args = append(args, "--network-mode")
	}
	if rcAddr != "" && rcUser != "" && rcPass != "" {
		args = append(args, "--rc", "--rc-addr", rcAddr, "--rc-user", rcUser, "--rc-pass", rcPass)
	}

	obscured := ""
	if req.Password != "" {
		var err error
		obscured, err = ObscureRclonePassword(req.Password)
		if err != nil {
			return nil, nil, err
		}
	}
	env := []string{
		"LANG=C",
		"RCLONE_CONFIG_OPENLIST_TYPE=webdav",
		"RCLONE_CONFIG_OPENLIST_URL=" + req.WebDAVURL,
		"RCLONE_CONFIG_OPENLIST_VENDOR=other",
	}
	if req.Username != "" {
		env = append(env, "RCLONE_CONFIG_OPENLIST_USER="+req.Username)
	}
	if obscured != "" {
		env = append(env, "RCLONE_CONFIG_OPENLIST_PASS="+obscured)
	}
	for _, key := range []string{"PATH", "HOME", "USERPROFILE", "SYSTEMROOT", "TEMP", "TMP", "TMPDIR", "WINDIR"} {
		if v := os.Getenv(key); v != "" {
			env = append(env, key+"="+v)
		}
	}
	return args, env, nil
}

type managedMount struct {
	info   ActiveMount
	cancel context.CancelFunc
	done   chan struct{}
	rcUser string
	rcPass string
}

// MountManager tracks desktop OS mounts (rclone mount/nfsmount and macOS Finder WebDAV) cleanly.
type MountManager struct {
	mu     sync.Mutex
	mounts map[string]*managedMount
}

func NewMountManager() *MountManager {
	return &MountManager{mounts: map[string]*managedMount{}}
}

func (m *MountManager) List() []ActiveMount {
	m.mu.Lock()
	out := make([]ActiveMount, 0, len(m.mounts))
	seenPoints := map[string]bool{}
	for _, item := range m.mounts {
		out = append(out, item.info)
		seenPoints[item.info.MountPoint] = true
	}
	m.mu.Unlock()

	if runtime.GOOS == "darwin" {
		if raw, err := exec.Command("/sbin/mount").Output(); err == nil {
			for _, v := range ParseDarwinWebDAVMounts(string(raw)) {
				if !seenPoints[v.MountPoint] {
					out = append(out, v)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MountPoint < out[j].MountPoint })
	return out
}

func (m *MountManager) Mount(ctx context.Context, req MountRequest) (ActiveMount, error) {
	caps := DetectMountCapabilities()
	if !caps.Supported {
		return ActiveMount{}, ErrDesktopMountUnsupported
	}
	if req.Engine == "" {
		req.Engine = caps.RecommendedEngine
	}
	if req.Engine == "" {
		return ActiveMount{}, ErrMountEngineUnavailable
	}
	if req.RemotePath == "" {
		req.RemotePath = "/"
	}
	if req.ID == "" {
		req.ID = fmt.Sprintf("mnt-%d", time.Now().UnixNano())
	}

	if req.Engine == "finder_webdav" {
		if runtime.GOOS != "darwin" || !caps.FinderWebDAV {
			return ActiveMount{}, ErrMountEngineUnavailable
		}
		return m.mountFinderWebDAV(ctx, req)
	}

	if !caps.RcloneAvailable || exe("rclone") == "" {
		return ActiveMount{}, ErrMountEngineUnavailable
	}
	if req.Engine == "rclone_nfsmount" && !caps.RcloneNFSMount {
		return ActiveMount{}, ErrMountEngineUnavailable
	}
	if req.Engine == "rclone_mount" && !caps.RcloneWinFsp && !caps.RcloneFuseT && !caps.RcloneLinuxFuse {
		return ActiveMount{}, ErrMountEngineUnavailable
	}

	if runtime.GOOS != "windows" {
		if err := os.MkdirAll(req.MountPoint, 0700); err != nil {
			return ActiveMount{}, err
		}
	}
	if req.CacheDir != "" {
		if err := os.MkdirAll(req.CacheDir, 0700); err != nil {
			return ActiveMount{}, err
		}
	}

	hw := DetectHardware(req.CacheDir)
	plan := ComputeVFSPlan(req.Preset, req.Engine, hw, runtime.GOOS == "darwin")
	rcAddr, rcUser, rcPass := pickLoopbackRC()
	args, env, err := BuildRcloneMountCommand(req, plan, rcAddr, rcUser, rcPass)
	if err != nil {
		return ActiveMount{}, err
	}

	runCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(runCtx, exe("rclone"), args...)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		cancel()
		return ActiveMount{}, err
	}

	done := make(chan struct{})
	entry := &managedMount{
		info: ActiveMount{
			ID:         req.ID,
			SiteID:     req.SiteID,
			Engine:     req.Engine,
			Preset:     plan.Preset,
			RemotePath: req.RemotePath,
			MountPoint: req.MountPoint,
			SourceURL:  stripURLUser(req.WebDAVURL),
			Status:     "mounted",
			Summary:    plan.Summary,
			BWLimit:    req.BWLimit,
			RCAddr:     rcAddr,
			StartedAt:  time.Now().UTC(),
			Managed:    true,
		},
		cancel: cancel,
		done:   done,
		rcUser: rcUser,
		rcPass: rcPass,
	}

	go func() {
		_ = cmd.Wait()
		close(done)
		m.mu.Lock()
		if cur, ok := m.mounts[req.ID]; ok && cur == entry {
			delete(m.mounts, req.ID)
		}
		m.mu.Unlock()
	}()

	// Wait briefly to detect immediate startup failure or confirm rclone RC responds.
	waitDeadline := time.NewTimer(1500 * time.Millisecond)
	defer waitDeadline.Stop()
	select {
	case <-done:
		cancel()
		return ActiveMount{}, errors.New("rclone mount exited immediately; verify WinFsp/FUSE/NFS and WebDAV credentials")
	case <-waitDeadline.C:
	case <-ctx.Done():
		cancel()
		return ActiveMount{}, ctx.Err()
	}

	m.mu.Lock()
	m.mounts[req.ID] = entry
	m.mu.Unlock()
	return entry.info, nil
}

func (m *MountManager) mountFinderWebDAV(ctx context.Context, req MountRequest) (ActiveMount, error) {
	u, err := url.Parse(req.WebDAVURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ActiveMount{}, os.ErrInvalid
	}
	if req.Username != "" {
		if req.Password != "" {
			u.User = url.UserPassword(req.Username, req.Password)
		} else {
			u.User = url.User(req.Username)
		}
	}
	escaped := strings.ReplaceAll(strings.ReplaceAll(u.String(), `\`, `\\`), `"`, `\"`)
	script := fmt.Sprintf(`tell application "Finder" to mount volume "%s"`, escaped)
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return ActiveMount{}, fmt.Errorf("finder mount failed: %s", strings.TrimSpace(string(out)))
	}
	// Find the newly mounted volume point if present.
	mountPoint := req.MountPoint
	if raw, err := exec.Command("/sbin/mount").Output(); err == nil {
		for _, v := range ParseDarwinWebDAVMounts(string(raw)) {
			if strings.HasPrefix(v.SourceURL, stripURLUser(req.WebDAVURL)) {
				mountPoint = v.MountPoint
			}
		}
	}
	if mountPoint == "" {
		mountPoint = "/Volumes/dav"
	}
	info := ActiveMount{
		ID:         "finder:" + mountPoint,
		SiteID:     req.SiteID,
		Engine:     "finder_webdav",
		RemotePath: req.RemotePath,
		MountPoint: mountPoint,
		SourceURL:  stripURLUser(req.WebDAVURL),
		Status:     "mounted",
		Summary:    "macOS Finder 原生 WebDAV",
		StartedAt:  time.Now().UTC(),
		Managed:    true,
	}
	m.mu.Lock()
	m.mounts[info.ID] = &managedMount{info: info}
	m.mu.Unlock()
	return info, nil
}

func (m *MountManager) Unmount(ctx context.Context, id string) error {
	m.mu.Lock()
	entry := m.mounts[id]
	if entry != nil {
		delete(m.mounts, id)
	}
	m.mu.Unlock()

	if entry == nil {
		// Allow unmounting an externally discovered macOS Finder WebDAV volume by its "finder:/Volumes/..." ID.
		if runtime.GOOS == "darwin" && strings.HasPrefix(id, "finder:/Volumes/") {
			mp := strings.TrimPrefix(id, "finder:")
			return exec.CommandContext(ctx, "/usr/sbin/diskutil", "unmount", mp).Run()
		}
		return os.ErrNotExist
	}

	if entry.info.Engine == "finder_webdav" && runtime.GOOS == "darwin" {
		return exec.CommandContext(ctx, "/usr/sbin/diskutil", "unmount", entry.info.MountPoint).Run()
	}

	// Best-effort graceful RC quit, then unmount OS volume, then cancel process.
	if entry.info.RCAddr != "" && entry.rcUser != "" {
		req, err := http.NewRequestWithContext(ctx, "POST", "http://"+entry.info.RCAddr+"/core/quit", nil)
		if err == nil {
			req.SetBasicAuth(entry.rcUser, entry.rcPass)
			cli := &http.Client{Timeout: 2 * time.Second}
			if res, err := cli.Do(req); err == nil {
				res.Body.Close()
			}
		}
	}
	if runtime.GOOS == "darwin" {
		_ = exec.CommandContext(ctx, "/usr/sbin/diskutil", "unmount", entry.info.MountPoint).Run()
	} else if runtime.GOOS == "linux" {
		_ = exec.CommandContext(ctx, "fusermount", "-u", entry.info.MountPoint).Run()
	}
	if entry.cancel != nil {
		entry.cancel()
	}
	if entry.done != nil {
		select {
		case <-entry.done:
		case <-time.After(4 * time.Second):
		}
	}
	return nil
}

func (m *MountManager) Close() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.mounts))
	for id, item := range m.mounts {
		if item.cancel != nil {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, id := range ids {
		_ = m.Unmount(ctx, id)
	}
}

func stripURLUser(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	return u.String()
}

func pickLoopbackRC() (addr, user, pass string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", ""
	}
	addr = ln.Addr().String()
	_ = ln.Close()
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return addr, "drive", base64.RawURLEncoding.EncodeToString(buf)
}

// DefaultMountPoint returns a safe default mount target for the active desktop platform.
func DefaultMountPoint(dataDir, name string) string {
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, strings.TrimSpace(name))
	if safe == "" {
		safe = "OpenListDrive"
	}
	if runtime.GOOS == "windows" {
		return "O:"
	}
	return filepath.Join(dataDir, "mounts", safe)
}
