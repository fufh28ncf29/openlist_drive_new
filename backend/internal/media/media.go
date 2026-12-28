package media

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
)

type Request struct {
	File   string `json:"fileId"`
	Action string `json:"action"`
	At     int64  `json:"atMs,omitempty"`
	Edge   int    `json:"edge,omitempty"`
}

func (r Request) Valid() bool {
	if r.File == "" || r.At < 0 || r.At > 864000000 || r.At != 0 && r.Action != "frame" {
		return false
	}
	if r.Action == "probe" || r.Action == "compatible" {
		return r.Edge == 0
	}
	return (r.Action == "thumbnail" || r.Action == "frame") && (r.Edge == 0 || r.Edge >= 64 && r.Edge <= 2048)
}

type Metadata struct {
	tools.Info
	Exif tools.Exif `json:"exif"`
}
type Sidecar struct {
	Kind string `json:"kind"`
	File string `json:"fileId"`
}
type Tags struct {
	Values []string `json:"values"`
	Rev    string   `json:"rev,omitempty"`
}
type Detail struct {
	File store.File `json:"file"`
	tools.Info
	Sidecars []Sidecar `json:"sidecars"`
	Tags     Tags      `json:"tags"`
}

func Describe(f store.File, m Metadata, neighbors []store.File, audio, sub string) Detail {
	files.Describe(&f)
	d := Detail{f, m.Info, []Sidecar{}, Tags{Values: []string{}}}
	d.Info.Identifier = ""
	d.Info.Taken = ""
	d.Tracks = append([]tools.Track{}, d.Tracks...)
	base := strings.ToLower(strings.TrimSuffix(f.Name, path.Ext(f.Name)))
	for _, n := range neighbors {
		if n.ID == f.ID || n.Kind == "folder" {
			continue
		}
		ext := strings.ToLower(path.Ext(n.Name))
		stem := strings.ToLower(strings.TrimSuffix(n.Name, path.Ext(n.Name)))
		kind := ""
		switch ext {
		case ".srt", ".ass", ".ssa", ".vtt":
			if stem == base || strings.HasPrefix(stem, base+".") {
				kind = "subtitle"
				lang := strings.TrimPrefix(strings.TrimPrefix(stem, base), ".")
				d.Tracks = append(d.Tracks, tools.Track{ID: n.ID, Kind: kind, Codec: ext[1:], Language: lang, File: n.ID})
			}
		case ".nfo":
			if stem == base {
				kind = "nfo"
			}
		case ".lrc":
			if stem == base {
				kind = "lyrics"
			}
		case ".jpg", ".jpeg", ".webp", ".png":
			switch stem {
			case base, base + "-poster", "poster":
				kind = "poster"
			case base + "-thumb", "thumb":
				kind = "thumb"
			}
		}
		if kind != "" {
			d.Sidecars = append(d.Sidecars, Sidecar{kind, n.ID})
		}
	}
	for k, lang := range map[string]string{"audio": audio, "subtitle": sub, "video": ""} {
		chosen := -1
		for i, t := range d.Tracks {
			if t.Kind == k {
				if chosen < 0 {
					chosen = i
				}
				if lang != "" && strings.EqualFold(lang, t.Language) {
					chosen = i
					break
				}
			}
		}
		if chosen >= 0 {
			d.Tracks[chosen].Recommended = true
		}
	}
	return d
}

// A scan never stages a full movie. Explicit operations may spool seekable input.
func Process(ctx context.Context, c openlist.Client, dir string, f store.File, r Request) (Metadata, []byte, error) {
	var m Metadata
	resp, err := c.Stream(ctx, f.Path, "")
	if err != nil {
		return m, nil, err
	}
	defer resp.Body.Close()
	if f.Kind == "photo" && r.Action != "frame" {
		const maxImage = 40 << 20
		if resp.ContentLength > maxImage {
			return m, nil, os.ErrInvalid
		}
		b, e := io.ReadAll(io.LimitReader(resp.Body, maxImage+1))
		if e != nil {
			return m, nil, e
		}
		if len(b) > maxImage {
			return m, nil, os.ErrInvalid
		}
		m.Info, m.Exif, e = tools.Inspect(b)
		if e != nil {
			return m, nil, e
		}
		if r.Action == "thumbnail" {
			jpg, e := tools.Thumbnail(b, r.Edge)
			return m, jpg, e
		}
	} else {
		name, e := stage(dir, resp.Body, resp.ContentLength)
		if e != nil {
			return m, nil, e
		}
		defer os.Remove(name)
		m.Info, e = tools.Probe(ctx, name)
		if r.Action != "probe" {
			jpg, e := tools.Frame(ctx, name, r.At, r.Edge)
			return m, jpg, e
		}
		if e != nil {
			return m, nil, e
		}
	}
	b, e := json.Marshal(m)
	return m, b, e
}

func stage(dir string, src io.Reader, length int64) (name string, err error) {
	const maxInput = 2 << 30
	if length > maxInput {
		return "", os.ErrInvalid
	}
	tmp, e := os.CreateTemp(dir, "media-*")
	if e != nil {
		return "", e
	}
	defer func() {
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()
	n, e := io.Copy(tmp, io.LimitReader(src, maxInput+1))
	closeErr := tmp.Close()
	if e != nil {
		return "", e
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > maxInput {
		return "", os.ErrInvalid
	}

	if length >= 0 && n != length {
		return "", io.ErrUnexpectedEOF
	}
	return tmp.Name(), nil
}

func Compatible(ctx context.Context, c openlist.Client, dir string, f store.File, dest string) error {
	if f.Kind != "video" {
		return os.ErrInvalid
	}
	resp, err := c.Stream(ctx, f.Path, "")
	if err != nil {
		return err
	}
	src, err := stage(dir, resp.Body, resp.ContentLength)
	resp.Body.Close()
	if err != nil {
		return err
	}
	defer os.Remove(src)
	tmp, err := os.CreateTemp(dir, "media-convert-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = tools.Compatible(ctx, src, tmp.Name()); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return os.Rename(tmp.Name(), dest)
}
