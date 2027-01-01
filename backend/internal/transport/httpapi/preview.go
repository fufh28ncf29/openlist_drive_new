package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/music"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
)

type previewPool struct {
	slots chan struct{}
	locks [32]chan struct{}
	once  sync.Once
	mu    sync.Mutex
	last  time.Time
}

func (p *previewPool) trim(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.last) < time.Minute {
		return
	}
	p.last = time.Now()
	files, _ := os.ReadDir(dir)
	var previews []os.FileInfo
	var bytes int64
	for _, f := range files {
		if strings.HasPrefix(f.Name(), "preview-") && len(f.Name()) == 76 && strings.HasSuffix(f.Name(), ".jpg") {
			if info, err := f.Info(); err == nil && info.Mode().IsRegular() {
				if _, err := hex.DecodeString(f.Name()[8:72]); err != nil {
					continue
				}
				previews = append(previews, info)
				bytes += info.Size()
			}
		}
	}
	if bytes <= 256<<20 {
		return
	}
	sort.Slice(previews, func(i, j int) bool { return previews[i].ModTime().Before(previews[j].ModTime()) })
	for _, f := range previews {
		if bytes <= 224<<20 {
			break
		}
		if os.Remove(filepath.Join(dir, f.Name())) == nil {
			bytes -= f.Size()
		}
	}
}

// Prefer the JPEG preview embedded in APP1. It is often available before
// 128 KiB, so the rest of a multi-megabyte original need not be read.
func jpegPreview(b []byte, edge int) []byte {
	if len(b) < 10 || b[0] != 255 || b[1] != 216 {
		return nil
	}
	i := bytes.Index(b[2:], []byte{255, 216, 255})
	if i < 0 {
		return nil
	}
	b = b[i+2:]
	end := bytes.Index(b, []byte{255, 217})
	if end < 0 {
		return nil
	}
	out, _ := tools.Thumbnail(b[:end+2], edge)
	return out
}

func (s *server) loadPreview(ctx context.Context, client openlist.Client, f store.File, edge int, lite bool) ([]byte, error) {
	if f.Kind == "audio" {
		raw, err := s.fileBytes(ctx, f, 4<<20, true)
		if err != nil {
			return nil, err
		}
		return tools.Thumbnail(music.Artwork(raw), edge)
	}
	res, err := client.Preview(ctx, f.Path, lite)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	const limit = 40 << 20
	prefix, err := io.ReadAll(io.LimitReader(res.Body, 128<<10))
	if err != nil {
		return nil, err
	}
	if lite || edge <= 320 {
		if jpeg := jpegPreview(prefix, edge); len(jpeg) > 0 {
			return jpeg, nil
		}
	}
	if lite {
		// A server may supply an ordinary small file or an embedded preview.
		// Never fall back to a larger read or a second request in this mode.
		return tools.Thumbnail(prefix, edge)
	}
	if res.ContentLength > limit {
		return nil, os.ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1-int64(len(prefix))))
	if err != nil || len(prefix)+len(b) > limit {
		return nil, os.ErrInvalid
	}
	return tools.Thumbnail(append(prefix, b...), edge)
}

func (s *server) visiblePreview(w response, r *http.Request, f store.File, edge int) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	owners, err := s.owners(ctx, []string{f.Site})
	if err != nil {
		workError(w, err)
		return
	}
	env, ctx, done, err := s.environment(ctx, owners)
	defer done()
	if err != nil {
		workError(w, err)
		return
	}
	p := &s.work.previews
	p.once.Do(func() {
		for i := range p.locks {
			p.locks[i] = make(chan struct{}, 1)
		}
	})
	prefix := f.Site + "\x00" + owners[f.Site] + "\x00"
	pathFor := func(size int) string {
		sum := sha256.Sum256([]byte(prefix + thumbKey(f, size)))
		return filepath.Join(s.work.temp, fmt.Sprintf("preview-%x.jpg", sum))
	}
	name := pathFor(edge)
	serve := func(data []byte) {
		if ctx.Err() == nil {
			w.Header().Set("Content-Type", "image/jpeg")
			http.ServeContent(w, r, "preview.jpg", time.Time{}, bytes.NewReader(data))
		}
	}
	// A cached tile need not queue behind a slow remote fetch on the same stripe.
	if data, err := os.ReadFile(name); err == nil {
		serve(data)
		return
	}
	sum := sha256.Sum256([]byte(prefix + f.ID + ":" + f.Rev))
	lock := p.locks[int(sum[0])%len(p.locks)]
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		return
	}
	data, err := os.ReadFile(name)
	if err != nil {
		select {
		case p.slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		// Zooming out reuses an existing larger JPEG for this exact owner
		// and revision. Never upscale an undersized tile for a larger request.
		for _, size := range [...]int{160, 256, 320, 512} {
			if size <= edge {
				continue
			}
			if raw, readErr := os.ReadFile(pathFor(size)); readErr == nil {
				data, err = tools.Thumbnail(raw, edge)
				if err == nil {
					break
				}
			}
		}
		if err != nil && ctx.Err() == nil {
			data, err = s.loadPreview(ctx, env.Clients[f.Site], f, edge, r.URL.Query().Get("load") == "lite")
		}
		<-p.slots
		if err != nil || ctx.Err() != nil {
			w.fail(404, "not_found")
			return
		}
		if tmp, err := os.CreateTemp(s.work.temp, "media-"); err == nil {
			_, err = tmp.Write(data)
			if tmp.Close() == nil && err == nil {
				_ = os.Rename(tmp.Name(), name)
			}
			_ = os.Remove(tmp.Name())
		}
		p.trim(s.work.temp)
	}
	serve(data)
}
