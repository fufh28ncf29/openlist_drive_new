package photos

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
)

const sample = 1 << 20

// The first MiB covers EXIF in common stills. The MOV movie header can be at
// either end. Never fall back to a whole download when a tail range is refused.
func Read(ctx context.Context, c openlist.Client, f store.File) (media.Metadata, error) {
	var m media.Metadata
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	size := int64(-1)
	if f.Size != nil {
		size, _ = strconv.ParseInt(*f.Size, 10, 64)
	}
	span := ""
	if size > sample {
		span = "bytes=0-1048575"
	}
	resp, err := c.Stream(ctx, f.Path, span)
	if errors.Is(err, openlist.ErrRange) {
		resp, err = c.Stream(ctx, f.Path, "")
	}
	if err != nil {
		return m, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, sample))
	resp.Body.Close()
	if err != nil {
		return m, err
	}
	if f.Kind == "photo" {
		m.Info, m.Exif, _ = tools.Inspect(raw)
		if m.Width == 0 && len(raw) > 12 && string(raw[4:8]) == "ftyp" {
			m.Width, m.Height = spatial(raw)
		}
		m.Identifier = identifier(raw, "Apple iOS")
	} else {
		movie(raw, &m)
		if size > sample && !bytes.Contains(raw, []byte("moov")) {
			tail, e := c.Stream(ctx, f.Path, fmt.Sprintf("bytes=%d-%d", max(size-sample, sample), size-1))
			if e == nil {
				b, e := io.ReadAll(io.LimitReader(tail.Body, sample))
				tail.Body.Close()
				if e == nil {
					movie(b, &m)
				}
			}
		}
	}
	return m, ctx.Err()
}

var uuid = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

func identifier(b []byte, marker string) string {
	i := bytes.Index(b, []byte(marker))
	if i < 0 {
		return ""
	}
	ids := uuid.FindAll(b[i:min(len(b), i+8192)], 2)
	if len(ids) == 1 {
		return string(ids[0])
	}
	return ""
}
func spatial(b []byte) (int, int) {
	w, h := 0, 0
	for len(b) >= 16 {
		i := bytes.Index(b, []byte("ispe"))
		if i < 0 || i+16 > len(b) {
			break
		}
		x, y := binary.BigEndian.Uint32(b[i+8:]), binary.BigEndian.Uint32(b[i+12:])
		if x > 0 && y > 0 && x <= 65535 && y <= 65535 && uint64(x)*uint64(y) > uint64(w)*uint64(h) {
			w, h = int(x), int(y)
		}
		b = b[i+16:]
	}
	return w, h
}
func movie(b []byte, m *media.Metadata) {
	if id := identifier(b, "com.apple.quicktime.content.identifier"); id != "" {
		m.Identifier = id
	}
	be := binary.BigEndian
	for _, name := range []string{"mvhd", "tkhd"} {
		i := bytes.Index(b, []byte(name))
		if i < 4 {
			continue
		}
		n := int(be.Uint32(b[i-4:]))
		if n < 32 || n > len(b)-i+4 {
			continue
		}
		p := b[i+4 : i-4+n]
		if name == "tkhd" {
			if len(p) < 84 {
				continue
			}
			w, h := int(be.Uint32(p[len(p)-8:])>>16), int(be.Uint32(p[len(p)-4:])>>16)
			if be.Uint32(p[len(p)-44:]) == 0 {
				w, h = h, w
			}
			if w > 0 && h > 0 {
				m.Width, m.Height = w, h
			}
			continue
		}
		var created, scale, duration uint64
		if p[0] == 0 {
			created = uint64(be.Uint32(p[4:]))
			scale = uint64(be.Uint32(p[12:]))
			duration = uint64(be.Uint32(p[16:]))
		} else if p[0] == 1 && len(p) >= 32 {
			created = be.Uint64(p[4:])
			scale = uint64(be.Uint32(p[20:]))
			duration = be.Uint64(p[24:])
		}
		if created > 2082844800 && created < 8000000000 {
			m.Taken = time.Unix(int64(created)-2082844800, 0).UTC().Format(time.RFC3339)
		}
		if scale > 0 && duration < 1<<52 {
			m.Duration = int64(duration * 1000 / scale)
		}
	}
}
