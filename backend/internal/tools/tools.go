// Package tools runs only administrator-selected binaries with fixed argument sets.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Tool struct {
	Name       string   `json:"name"`
	Available  bool     `json:"available"`
	Version    string   `json:"version,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	HWEncoders []string `json:"hwEncoders,omitempty"`
}

var ErrUnavailable = errors.New("tool unavailable")
var hwEncoders = sync.OnceValue(func() []string {
	if exe("ffmpeg") == "" {
		return nil
	}
	raw, err := run(context.Background(), "ffmpeg", 5*time.Second, 512<<10, nil, "-hide_banner", "-encoders")
	if err != nil {
		return nil
	}
	return parseHWEncoders(string(raw), runtime.GOOS)
})

func parseHWEncoders(output, goos string) []string {
	var order []string
	switch goos {
	case "darwin":
		order = []string{"h264_videotoolbox"}
	case "windows":
		order = []string{"h264_nvenc", "h264_qsv", "h264_amf", "h264_mf"}
	default:
		order = []string{"h264_nvenc", "h264_qsv", "h264_vaapi"}
	}
	found := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			found[fields[1]] = true
		}
	}
	var out []string
	for _, enc := range order {
		if found[enc] {
			out = append(out, enc)
		}
	}
	return out
}

// HWEncoders returns detected platform-compatible FFmpeg H.264 hardware encoders in priority order.
func HWEncoders() []string { return append([]string(nil), hwEncoders()...) }

var inventory = sync.OnceValue(func() []Tool {
	out := []Tool{}
	for _, name := range []string{"ffmpeg", "ffprobe", "rclone"} {
		t := Tool{Name: name, Reason: "not_configured"}
		arg := "-version"
		if name == "rclone" {
			arg = "version"
		}
		if exe(name) != "" {
			t.Reason = "probe_failed"
			if raw, err := run(context.Background(), name, 4*time.Second, 64<<10, nil, arg); err == nil {
				line, _, _ := strings.Cut(string(raw), "\n")
				if strings.HasPrefix(line, name+" ") {
					t.Available = true
					t.Version = strings.TrimSpace(line)
					t.Reason = ""
					if name == "ffmpeg" {
						t.HWEncoders = HWEncoders()
					}
				}
			}
		}
		out = append(out, t)
	}
	return out
})
var paths = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, n := range []string{"ffmpeg", "ffprobe", "rclone"} {
		p := os.Getenv("DRIVE_" + strings.ToUpper(n))
		if filepath.IsAbs(p) {
			if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
				m[n] = p
			}
		}
	}
	return m
})

func exe(name string) string { return paths()[name] }
func List() []Tool           { return append([]Tool(nil), inventory()...) }
func Has(name string) bool {
	for _, t := range inventory() {
		if t.Name == name {
			return t.Available
		}
	}
	return false
}

type limitBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitBuffer) Write(data []byte) (int, error) {
	if len(data) > b.max-b.Len() {
		return 0, io.ErrShortWrite
	}
	return b.Buffer.Write(data)
}

// Hide bytes.Buffer.ReadFrom so os/exec cannot bypass Write.
type sink struct{ io.Writer }

var slots = make(chan struct{}, 2)

func run(parent context.Context, name string, timeout time.Duration, limit int, in io.Reader, args ...string) ([]byte, error) {
	if exe(name) == "" {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	cmd := exec.CommandContext(ctx, exe(name), args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = []string{"LANG=C"}
	for _, key := range []string{"SYSTEMROOT", "TEMP", "TMP", "TMPDIR", "WINDIR"} {
		if v := os.Getenv(key); v != "" {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	out := &limitBuffer{max: limit}
	cmd.Stdout = sink{out}
	cmd.Stdin = in
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type Tune struct {
	Memory    string `json:"memoryBytes"`
	CPU       int    `json:"cpuCount"`
	Bandwidth string `json:"bandwidthBytesPerSec,omitempty"`
}
type Plan struct {
	Transfers int    `json:"transfers"`
	Checkers  int    `json:"checkers"`
	Buffer    string `json:"bufferBytes"`
}

func (t Tune) Plan() (Plan, error) {
	m, err := strconv.ParseUint(t.Memory, 10, 64)
	if err != nil || m < 8<<20 || t.CPU < 1 || t.CPU > 4096 {
		return Plan{}, os.ErrInvalid
	}
	n := min(t.CPU, 8, int(min(m>>25, 8)))
	n = max(1, n)
	if t.Bandwidth != "" {
		b, err := strconv.ParseUint(t.Bandwidth, 10, 64)
		if err != nil {
			return Plan{}, os.ErrInvalid
		}
		if b > 0 {
			n = min(n, 1+int(min(7, b>>22)))
		}
	}
	return Plan{n, 2 * n, strconv.FormatUint(min(16<<20, m/uint64(n*8)), 10)}, nil
}

// Receive into a private local spool. No remote spec, token or caller path is passed to rclone.
func Receive(ctx context.Context, dir string, in io.Reader, size int64) (*os.File, error) {
	if !Has("rclone") {
		return nil, ErrUnavailable
	}
	f, err := os.CreateTemp(dir, "rcat-*")
	if err != nil {
		return nil, err
	}
	name := f.Name()
	f.Close()
	_, err = run(ctx, "rclone", 6*time.Hour, 4096, in, "rcat", "--config", os.DevNull, "--buffer-size", "1M", "--size", strconv.FormatInt(size, 10), name)
	if err == nil {
		f, err = os.Open(name)
		if err == nil {
			st, e := f.Stat()
			if e == nil && st.Size() == size {
				return f, nil
			}
			f.Close()
			err = io.ErrUnexpectedEOF
		}
	}
	os.Remove(name)
	return nil, err
}

type Track struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Language    string `json:"language,omitempty"`
	Codec       string `json:"codec"`
	Recommended bool   `json:"recommended"`
	File        string `json:"fileId,omitempty"`
}
type Info struct {
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	Duration   int64   `json:"durationMs,omitempty"`
	Tracks     []Track `json:"tracks"`
	Taken      string  `json:"takenAt,omitempty"`
	Identifier string  `json:"contentIdentifier,omitempty"`
}

func input(file string) []string {
	return []string{"-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,mpegts,flv,asf,rm,flac,mp3,wav,aac,ogg,heif,jpeg_pipe,png_pipe,webp_pipe,gif", "-i", file}
}
func Probe(ctx context.Context, file string) (Info, error) {
	raw, err := run(ctx, "ffprobe", 20*time.Second, 1<<20, nil, append(input(file), "-show_streams", "-show_format", "-of", "json")...)
	if err != nil {
		return Info{}, err
	}
	var data struct {
		Streams []struct {
			Index, Width, Height int
			Kind                 string `json:"codec_type"`
			Codec                string `json:"codec_name"`
			Tags                 map[string]string
			Side                 []struct{ Rotation int } `json:"side_data_list"`
		}
		Format struct {
			Duration string
			Tags     map[string]string
		}
	}
	if err = json.Unmarshal(raw, &data); err != nil {
		return Info{}, err
	}
	tags := data.Format.Tags
	v := Info{Tracks: []Track{}, Taken: tags["creation_time"], Identifier: tags["com.apple.quicktime.content.identifier"]}
	if t := tags["com.apple.quicktime.creationdate"]; t != "" {
		v.Taken = t
	}
	if d, e := strconv.ParseFloat(data.Format.Duration, 64); e == nil && d > 0 && d < 1e10 {
		v.Duration = int64(d*1000 + 0.5)
	}
	for _, s := range data.Streams {
		if s.Kind != "video" && s.Kind != "audio" && s.Kind != "subtitle" {
			continue
		}
		if s.Kind == "video" && v.Width == 0 {
			v.Width, v.Height = s.Width, s.Height
			for _, a := range s.Side {
				if a.Rotation%180 != 0 {
					v.Width, v.Height = v.Height, v.Width
					break
				}
			}
		}
		v.Tracks = append(v.Tracks, Track{ID: strconv.Itoa(s.Index), Kind: s.Kind, Codec: s.Codec, Language: s.Tags["language"]})
	}
	if len(v.Tracks) == 0 {
		return Info{}, os.ErrInvalid
	}
	return v, nil
}
func Frame(ctx context.Context, file string, at int64, edge int) ([]byte, error) {
	if at < 0 || edge < 32 || edge > 2048 {
		return nil, os.ErrInvalid
	}
	args := append([]string{"-nostdin", "-threads", "1"}, input(file)...)
	args = append(args, "-ss", fmt.Sprintf("%.3f", float64(at)/1000), "-frames:v", "1", "-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", edge, edge), "-threads", "1", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
	b, err := run(ctx, "ffmpeg", 40*time.Second, 12<<20, nil, args...)
	if err == nil && len(b) == 0 {
		err = io.ErrUnexpectedEOF
	}
	return b, err
}

// Compatible writes a seekable MP4 directly to a private file. Attempts a probed
// hardware H.264 encoder first (VideoToolbox / NVENC / QSV / AMF / MediaFoundation)
// and falls back seamlessly to libx264 when hardware initialization fails.
func Compatible(ctx context.Context, file, dest string) error {
	const maxBytes = 2 << 30
	buildArgs := func(encoder string) []string {
		args := append(input(file), "-nostdin", "-y", "-map", "0:v:0", "-map", "0:a:0?",
			"-map_metadata", "-1", "-map_chapters", "-1", "-sn", "-dn",
			"-vf", "scale=w='min(iw,1920)':h='min(ih,1080)':force_original_aspect_ratio=decrease:force_divisible_by=2")
		switch encoder {
		case "h264_videotoolbox", "h264_mf", "h264_nvenc", "h264_qsv", "h264_amf":
			args = append(args, "-c:v", encoder, "-b:v", "6M", "-pix_fmt", "yuv420p")
		default:
			args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-threads", "2")
		}
		return append(args, "-c:a", "aac", "-ac", "2", "-b:a", "160k", "-fs", strconv.FormatInt(maxBytes-(1<<20), 10), "-movflags", "+faststart", "-f", "mp4", dest)
	}
	var err error
	triedHW := false
	for _, hw := range HWEncoders() {
		if hw == "h264_vaapi" {
			// VAAPI requires an explicit DRM render device; skip automatic attempt.
			continue
		}
		triedHW = true
		if _, err = run(ctx, "ffmpeg", 45*time.Minute, 4096, nil, buildArgs(hw)...); err == nil {
			break
		}
		_ = os.Remove(dest)
	}
	if !triedHW || err != nil {
		if _, err = run(ctx, "ffmpeg", 45*time.Minute, 4096, nil, buildArgs("libx264")...); err != nil {
			return err
		}
	}
	st, err := os.Stat(dest)
	if err != nil {
		return err
	}
	if st.Size() <= 0 || st.Size() >= maxBytes-(2<<20) {
		return os.ErrInvalid
	}
	return nil
}
