package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

type Path struct {
	Site string `json:"siteId"`
	Path string `json:"path"`
}
type Local struct {
	Root     string `json:"rootId"`
	Relative string `json:"relative"`
}
type Target struct {
	Remote *Path  `json:"remote,omitempty"`
	Local  *Local `json:"local,omitempty"`
}
type Request struct {
	Source      Target `json:"source"`
	Destination Target `json:"destination"`
	Engine      string `json:"engine"`
	Collision   string `json:"collision"`
	Checksum    string `json:"checksum,omitempty"`
}
type Root struct {
	Path     string
	Writable bool
}
type Env struct {
	Roots   map[string]Root
	Clients map[string]openlist.Client
	Temp    string
	Verify  bool
	Store   *store.Store
	Owners  map[string]string
}

func ValidLocal(l Local) bool {
	return l.Root != "" && fs.ValidPath(l.Relative) && filepath.IsLocal(l.Relative) && !strings.ContainsAny(l.Relative, "\\:\x00")
}
func ValidPath(p Path) bool { return p.Site != "" && files.Path(p.Path) }
func (t Target) Valid() bool {
	if (t.Local == nil) == (t.Remote == nil) {
		return false
	}
	if t.Local != nil {
		return ValidLocal(*t.Local) && t.Local.Relative != "."
	}
	return ValidPath(*t.Remote) && t.Remote.Path != "/"
}
func HashOK(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && strings.ToLower(s) == s
}
func Policy(s string) bool { return s == "fail" || s == "replace" || s == "keepBoth" }
func (r Request) Valid() bool {
	return r.Source.Valid() && r.Destination.Valid() && (r.Source.Remote != nil || r.Destination.Remote != nil) && (r.Engine == "auto" || r.Engine == "go" || r.Engine == "rclone") && Policy(r.Collision) && (r.Checksum == "" || HashOK(r.Checksum))
}
func (e Env) Open(l Local, write bool) (*os.Root, error) {
	r, ok := e.Roots[l.Root]
	if !ok || !ValidLocal(l) || write && !r.Writable {
		return nil, os.ErrPermission
	}
	return os.OpenRoot(r.Path)
}
func Keep(name string, n int) string {
	ext := path.Ext(name)
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), n, ext)
}
func (e Env) Read(ctx context.Context, t Target) (io.ReadCloser, int64, error) {
	if t.Local != nil {
		r, err := e.Open(*t.Local, false)
		if err != nil {
			return nil, 0, err
		}
		defer r.Close()
		f, err := r.Open(t.Local.Relative)
		if err != nil {
			return nil, 0, err
		}
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			f.Close()
			return nil, 0, os.ErrInvalid
		}
		return f, st.Size(), nil
	}
	c, ok := e.Clients[t.Remote.Site]
	if !ok {
		return nil, 0, jobs.Offline
	}
	resp, err := c.Stream(ctx, t.Remote.Path, "")
	if err != nil {
		return nil, 0, err
	}
	tag := resp.Header.Get("ETag")
	if resp.ContentLength > 0 && strongETag(tag) {
		return &resumable{body: resp.Body, size: resp.ContentLength, tag: tag, ctx: ctx, open: func(span string) (*http.Response, error) {
			return c.Stream(ctx, t.Remote.Path, span)
		}}, resp.ContentLength, nil
	}
	return resp.Body, resp.ContentLength, nil
}

type reader struct {
	ctx         context.Context
	src         io.Reader
	done, total int64
	report      jobs.Report
}

func (r *reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.src.Read(p)
	r.done += int64(n)
	if n > 0 && r.report != nil {
		if e := r.report("copy", r.done, r.total, "bytes", nil); e != nil {
			return n, e
		}
	}
	return n, err
}

// Stage locally so no destination becomes visible before length/hash checks.
func (e Env) Copy(ctx context.Context, req Request, report jobs.Report) error {
	if !req.Valid() {
		return os.ErrInvalid
	}
	if req.Source.Remote != nil && req.Destination.Local != nil && req.Engine != "rclone" && e.Store != nil {
		return e.copyResumable(ctx, req, report)
	}
	src, size, err := e.Read(ctx, req.Source)
	if err != nil {
		return err
	}
	defer src.Close()
	if req.Engine == "rclone" {
		staged, err := tools.Receive(ctx, e.Temp, src, size)
		if err != nil {
			return err
		}
		defer os.Remove(staged.Name())
		defer staged.Close()
		src = staged
	}
	return e.Write(ctx, req.Destination, src, size, req.Checksum, req.Collision, report)
}

func (e Env) Write(ctx context.Context, d Target, src io.Reader, size int64, checksum, collision string, report jobs.Report) error {
	if !d.Valid() || !Policy(collision) {
		return os.ErrInvalid
	}
	var r *os.Root
	var f *os.File
	var err error
	temp := ".drive-" + events.ID() + ".part"
	if d.Local != nil {
		r, err = e.Open(*d.Local, true)
		if err != nil {
			return err
		}
		defer r.Close()
		dir := path.Dir(d.Local.Relative)
		if err = r.MkdirAll(dir, 0700); err != nil {
			return err
		}
		temp = path.Join(dir, temp)
		f, err = r.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err == nil {
			defer r.Remove(temp)
		}
	} else {
		f, err = os.CreateTemp(e.Temp, "drive-*")
		if err == nil {
			defer os.Remove(f.Name())
		}
	}
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), &reader{ctx: ctx, src: src, total: size, report: report})
	if err != nil {
		return err
	}
	if size >= 0 && n != size || checksum != "" && checksum != hex.EncodeToString(h.Sum(nil)) {
		return errors.New("verification failed")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if d.Local != nil {
		if err = f.Close(); err != nil {
			return err
		}
		dst := d.Local.Relative
		if collision == "replace" {
			return r.Rename(temp, dst)
		}
		for i := 1; i <= 1000; i++ {
			err = r.Link(temp, dst)
			if !errors.Is(err, fs.ErrExist) || collision != "keepBoth" {
				return err
			}
			dst = Keep(d.Local.Relative, i)
		}
		return jobs.Conflict
	}
	c, ok := e.Clients[d.Remote.Site]
	if !ok {
		return jobs.Offline
	}
	dst := d.Remote.Path
	list, err := c.List(ctx, path.Dir(dst), true)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for _, v := range list {
		used[v.Name] = true
		if v.Name == path.Base(dst) && v.Directory {
			return jobs.Conflict
		}
	}
	if used[path.Base(dst)] {
		switch collision {
		case "fail":
			return jobs.Conflict
		case "keepBoth":
			for i := 1; used[path.Base(dst)]; i++ {
				dst = Keep(d.Remote.Path, i)
			}
		}
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err = c.Put(ctx, dst, io.LimitReader(f, n), n); err != nil {
		return err
	}
	info, found, err := c.Find(ctx, dst)
	if err != nil || !found || info.Size != n {
		return openlist.ErrUpstream
	}
	if e.Verify {
		res, err := c.Stream(ctx, dst, "")
		if err != nil {
			return err
		}
		defer res.Body.Close()
		check := sha256.New()
		got, err := io.Copy(check, res.Body)
		if err != nil || got != n || hex.EncodeToString(check.Sum(nil)) != hex.EncodeToString(h.Sum(nil)) {
			return openlist.ErrUpstream
		}
	}
	return nil
}
