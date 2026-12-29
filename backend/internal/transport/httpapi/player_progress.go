package httpapi

import (
	"bufio"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

type sample struct {
	ms, duration int64
	end          int // 0 tick, 1 close, 2 EOF, 3 error
}

var mobilePlayers sync.Map

// NativeProgress is called from the platform UI thread. Never wait for SQLite.
func NativeProgress(url string, ms, duration int64, end int) {
	value, ok := mobilePlayers.Load(url)
	if !ok {
		return
	}
	t := value.(*playTicket)
	select {
	case t.updates <- sample{ms, duration, end}:
	default:
		if end != 0 {
			go func() {
				select {
				case t.updates <- sample{ms, duration, end}:
				case <-t.ctx.Done():
				}
			}()
		}
	}
}

func (s *server) consume(t *playTicket) {
	for {
		select {
		case v := <-t.updates:
			s.record(t, v)
		case <-t.ctx.Done():
			return
		}
	}
}

func (s *server) record(t *playTicket, v sample) {
	s.player.Lock()
	defer s.player.Unlock()
	if t != s.player.current || t.ctx.Err() != nil {
		return
	}
	if v.end != 0 {
		defer t.cancel()
	}
	if v.end == 3 {
		t.issue = "playback"
		return
	}
	if v.ms < 0 || v.duration <= 0 || v.ms > v.duration+1000 || v.duration > 1e10 {
		return
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	f, err := s.Store.File(t.ctx, t.file)
	if err != nil || f.Rev != t.rev || f.Kind != "video" {
		t.issue = "changed"
		t.cancel()
		return
	}
	var old struct {
		Rev string `json:"rev"`
	}
	if err = s.Store.Load(t.ctx, "media:progress", f.ID, &old); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.issue = "save"
		return
	}
	n, _ := strconv.Atoi(old.Rev)
	rev := strconv.Itoa(n + 1)
	progress := map[string]any{"positionMs": min(v.ms, v.duration), "durationMs": v.duration, "completed": v.end == 2, "rev": rev, "updatedAt": time.Now().UTC()}
	if v.end != 0 || time.Since(t.lastPush) >= time.Minute {
		err = s.Store.Batch(t.ctx, store.Change{Bucket: "media:progress", ID: f.ID, Value: progress})
		if err == nil {
			t.lastPush = time.Now()
		}
	} else {
		err = s.Store.LocalProgress(t.ctx, f.ID, progress)
	}
	if err != nil {
		t.issue = "save"
		return
	}
	t.issue = ""
	s.publishChange("progress.changed", t.id, f.Site, f.ID, rev, "upsert")
}

// A per-launch, private one-way channel avoids exposing mpv's command socket.
//
//go:embed position.lua
var monitorLua string

func (s *server) startMPV(t *playTicket, cmd *exec.Cmd) bool {
	dir, err := os.MkdirTemp("", "drive-player-")
	if err != nil {
		return false
	}
	script, state := filepath.Join(dir, "position.lua"), filepath.Join(dir, "state")
	if os.WriteFile(script, []byte(monitorLua), 0600) != nil || os.WriteFile(state, nil, 0600) != nil {
		os.RemoveAll(dir)
		return false
	}
	cmd.Args = append(cmd.Args, "--script="+script)
	cmd.Env = append(os.Environ(), "DRIVE_PLAYBACK_STATE="+state)
	if cmd.Start() != nil {
		os.RemoveAll(dir)
		return false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	go func() {
		defer os.RemoveAll(dir)
		defer t.cancel()
		timer := time.NewTicker(time.Second)
		defer timer.Stop()
		var offset int64
		for {
			finished := false
			var failure error
			select {
			case failure = <-done:
				finished = true
			case <-timer.C:
			}
			if f, err := os.Open(state); err == nil {
				_, _ = f.Seek(offset, 0)
				lines := bufio.NewReader(f)
				for {
					line, err := lines.ReadString('\n')
					if err != nil {
						break
					}
					offset += int64(len(line))
					var v sample
					if n, _ := fmt.Sscan(line, &v.ms, &v.duration, &v.end); n == 3 {
						s.record(t, v)
					}
				}
				f.Close()
			}
			if finished {
				if failure != nil {
					s.record(t, sample{end: 3})
				} else if offset == 0 {
					s.record(t, sample{ms: -1, end: 1})
				}
				return
			}
		}
	}()
	return true
}
