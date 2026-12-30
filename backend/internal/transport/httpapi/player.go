package httpapi

import (
	"context"
	"crypto/subtle"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

// Only the compiled mobile host registers a launcher, before runtime startup.
var NativeLaunch func(string, int64) bool

// PlayerSessionTTL caps the lifetime of a single loopback native-playback stream.
var PlayerSessionTTL = 6 * time.Hour

type playTicket struct {
	path, file, rev string
	id              string
	issue           string
	lastPush        time.Time
	updates         chan sample
	session         *session
	ctx             context.Context
	cancel          context.CancelFunc
}

type playerState struct {
	sync.Mutex
	current *playTicket
}

func (p *playerState) replace(t *playTicket) {
	p.Lock()
	defer p.Unlock()
	if p.current != nil {
		p.current.cancel()
	}
	p.current = t
}

func mpvPath() string {
	p := os.Getenv("DRIVE_MPV")
	if filepath.IsAbs(p) {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func mpvConfigDir() string {
	p := os.Getenv("DRIVE_MPV_CONFIG")
	if filepath.IsAbs(p) {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return ""
}

func (s *server) play(w response, r *http.Request) {
	if r.Method != "POST" {
		s.player.Lock()
		defer s.player.Unlock()
		t := s.player.current
		if r.Method == "DELETE" {
			if t != nil && r.Header.Get("If-Match") == strconv.Quote(t.id) {
				t.cancel()
			} else if t != nil {
				w.fail(412, "revision_mismatch")
				return
			}
			w.send(200, "data", true)
			return
		}
		state := map[string]any{"active": false}
		if t != nil {
			state["id"] = t.id
			state["active"] = t.ctx.Err() == nil
			state["issue"] = t.issue
			if t.ctx.Err() == context.DeadlineExceeded {
				state["issue"] = "expired"
			}
		}
		w.send(200, "data", state)
		return
	}
	var in struct {
		ID string `json:"fileId"`
		Ms int64  `json:"positionMs"`
	}
	raw, ok := read(w, r)
	if !ok {
		return
	}
	if wire.Object(raw, &in) != nil || in.ID == "" || in.Ms < 0 || in.Ms > 1e10 {
		w.fail(400, "invalid_request")
		return
	}
	f, err := s.Store.File(r.Context(), in.ID)
	if err != nil {
		remoteError(w, err)
		return
	}
	_, a, err := s.lookup(r.Context(), f.Site)
	if err != nil || a == nil || f.Kind != "video" {
		w.fail(403, "forbidden")
		return
	}
	ttl := PlayerSessionTTL
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	ctx, cancel := context.WithTimeout(a.ctx, ttl)
	t := &playTicket{path: "/stream/" + events.ID() + "/video" + strings.ToLower(path.Ext(f.Name)), file: in.ID, rev: f.Rev, id: events.ID(), session: a, ctx: ctx, cancel: cancel, updates: make(chan sample, 8)}
	s.player.replace(t)
	address := "http://" + s.Host + t.path
	started := false
	if NativeLaunch != nil {
		mobilePlayers.Store(address, t)
		context.AfterFunc(ctx, func() { mobilePlayers.Delete(address) })
		go s.consume(t)
		started = NativeLaunch(address, in.Ms)
	} else if exe := mpvPath(); exe != "" {
		mpvArgs := []string{}
		if cfgDir := mpvConfigDir(); cfgDir != "" {
			mpvArgs = append(mpvArgs, "--config=yes", "--config-dir="+cfgDir, "--osc=no", "--osd-bar=no")
		} else {
			mpvArgs = append(mpvArgs, "--no-config")
		}
		mpvArgs = append(mpvArgs, "--no-terminal", "--no-ytdl", "--no-resume-playback",
			"--player-operation-mode=cplayer", "--idle=no", "--keep-open=no", "--force-window=yes", "--hwdec=auto-safe", "--cache=yes", "--demuxer-max-bytes=96MiB",
			"--demuxer-max-back-bytes=24MiB", "--network-timeout=20", "--title=OpenList Drive",
			"--start="+strconv.FormatFloat(float64(in.Ms)/1000, 'f', 3, 64), "--playlist=-")
		cmd := exec.CommandContext(ctx, exe, mpvArgs...)
		cmd.Stdin = strings.NewReader("#EXTM3U\n" + address + "\n")
		started = s.startMPV(t, cmd)
	}
	if !started {
		cancel()
		w.fail(422, "capability_unavailable")
		return
	}
	w.send(200, "data", map[string]string{"id": t.id})
}

// A single short-lived, file-specific loopback capability. No redirects,
// bearer tokens or signed upstream URLs ever leave the Go process here.
func (s *server) playStream(w response, r *http.Request) {
	s.player.Lock()
	t := s.player.current
	s.player.Unlock()
	if t == nil || t.ctx.Err() != nil || r.URL.RawQuery != "" || r.URL.EscapedPath() != r.URL.Path ||
		subtle.ConstantTimeCompare([]byte(t.path), []byte(r.URL.Path)) != 1 ||
		(r.Method != "GET" && r.Method != "HEAD") || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
		w.fail(403, "forbidden")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(t.ctx, cancel)
	defer stop()
	f, err := s.Store.File(ctx, t.file)
	if err != nil || f.Kind != "video" || f.Rev != t.rev {
		w.fail(410, "expired")
		return
	}
	_, a, err := s.lookup(ctx, f.Site)
	if err != nil || a != t.session || t.ctx.Err() != nil {
		w.fail(403, "forbidden")
		return
	}
	files.Describe(&f)
	if r.Method == "HEAD" {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", f.Mime)
		if f.Size != nil {
			w.Header().Set("Content-Length", *f.Size)
		}
		w.WriteHeader(200)
		return
	}
	s.content(ctx, w, r, nil, f, a)
}
