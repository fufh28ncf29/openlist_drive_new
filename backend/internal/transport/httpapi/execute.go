package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
	"io"
	"os"
	"path"
	"strconv"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/index"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type scan struct {
	Site      string `json:"siteId"`
	Path      string `json:"path"`
	Recursive bool   `json:"recursive"`
	Mode      string `json:"mode"`
}
type operation struct {
	Action    string   `json:"action"`
	Items     []opItem `json:"items"`
	Collision string   `json:"collision"`
	Confirm   bool     `json:"confirmPermanent"`
}
type opItem struct {
	Source struct {
		ID  string `json:"id"`
		Rev string `json:"rev"`
	} `json:"source"`
	Destination *transfer.Path `json:"destination,omitempty"`
}

func (s *server) writable(ctx context.Context, site, p string) error {
	v, _, err := s.lookup(ctx, site)
	if err != nil {
		return err
	}
	if (openlist.Client{Locked: v.Locked}).Blocks(p) {
		return os.ErrPermission
	}
	return nil
}

func (s *server) prepare(ctx context.Context, parts []string, raw []byte) (jobs.Task, string, error) {
	bad := func(err error) (jobs.Task, string, error) { return jobs.Task{}, "", err }
	var kind string
	var ids []string
	var input any
	switch parts[0] {
	case "cloud-files":
		return s.prepareCloud(ctx, raw)
	case "folder-downloads":
		var v folderRequest
		if wire.Object(raw, &v) != nil || v.ID == "" || v.Rev == "" {
			return bad(os.ErrInvalid)
		}
		f, err := s.Store.File(ctx, v.ID)
		if err != nil {
			return bad(err)
		}
		if f.Rev != v.Rev {
			return bad(store.ErrRevision)
		}
		if f.Kind != "folder" || !downloadName(f.Name) || f.Site == "local" && (f.Path == "/本机文件" || f.Path == "/本机文件/下载") {
			return bad(os.ErrInvalid)
		}
		owners, err := s.owners(ctx, []string{f.Site})
		if err != nil {
			return bad(err)
		}
		in, err := s.folderTarget(f)
		if err != nil {
			return bad(err)
		}
		task, state, err := jobs.Create("folder.download", f.Site, in, owners)
		task.Job.Folder = in.Label
		return task, state, err
	case "index":
		var v scan
		if wire.Object(raw, &v) != nil || v.Site == "" || !files.Path(v.Path) || !allowed("full, incremental", v.Mode) {
			return bad(os.ErrInvalid)
		}
		kind, ids, input = "index.scan", []string{v.Site}, v
	case "transfers":
		var v transfer.Request
		if wire.Object(raw, &v) != nil || !v.Valid() {
			return bad(os.ErrInvalid)
		}
		if d := v.Destination.Remote; d != nil {
			if err := s.writable(ctx, d.Site, d.Path); err != nil {
				return bad(err)
			}
		}
		if v.Engine == "rclone" && !tools.Has("rclone") {
			return bad(tools.ErrUnavailable)
		}
		for _, t := range []transfer.Target{v.Source, v.Destination} {
			if t.Remote != nil {
				ids = append(ids, t.Remote.Site)
			}
		}
		kind, input = "transfer", v
	case "uploads":
		var v struct {
			Size     string `json:"size"`
			Checksum string `json:"checksum"`
		}
		var u transfer.Session
		if wire.Object(raw, &v) != nil {
			return bad(os.ErrInvalid)
		}
		if err := s.Store.Load(ctx, "uploads", parts[1], &u); err != nil {
			return bad(err)
		}
		if err := s.writable(ctx, u.Input.Destination.Site, u.Input.Destination.Path); err != nil {
			return bad(err)
		}
		if u.Sealed || time.Now().After(u.Upload.Expiry) || v.Size != u.Upload.Size || v.Size != u.Upload.Offset {
			return bad(jobs.Conflict)
		}
		if err := u.VerifyPrefix(s.work.temp); err != nil {
			return bad(err)
		}
		if v.Checksum != "" {
			if !transfer.HashOK(v.Checksum) || u.Input.Checksum != "" && u.Input.Checksum != v.Checksum {
				return bad(os.ErrInvalid)
			}
			u.Input.Checksum = v.Checksum
		}
		u.Sealed = true
		site := u.Input.Destination.Site
		t, state, err := jobs.Create("upload", site, u, map[string]string{site: u.Owner})
		t.CommitWith(u.Change())
		return t, state, err
	case "files":
		var v operation
		if wire.Object(raw, &v) != nil || !allowed("rename, copy, move, delete", v.Action) || len(v.Items) == 0 || len(v.Items) > 1000 || !transfer.Policy(v.Collision) {
			return bad(os.ErrInvalid)
		}
		for _, it := range v.Items {
			f, err := s.Store.File(ctx, it.Source.ID)
			if err != nil {
				return bad(err)
			}
			if f.Rev != it.Source.Rev {
				return bad(store.ErrRevision)
			}
			if v.Action != "copy" {
				if err := s.writable(ctx, f.Site, f.Path); err != nil {
					return bad(err)
				}
			}
			ids = append(ids, f.Site)
			if v.Action == "delete" {
				if !v.Confirm || it.Destination != nil {
					return bad(os.ErrPermission)
				}
			} else {
				d := it.Destination
				if d == nil || !transfer.ValidPath(*d) || d.Path == "/" || d.Site == f.Site && d.Path == f.Path {
					return bad(os.ErrInvalid)
				}
				if v.Action == "rename" && (d.Site != f.Site || path.Dir(d.Path) != path.Dir(f.Path)) {
					return bad(os.ErrInvalid)
				}
				if err := s.writable(ctx, d.Site, d.Path); err != nil {
					return bad(err)
				}
				ids = append(ids, d.Site)
			}
		}
		kind, input = "files."+v.Action, v
	default:
		return bad(os.ErrInvalid)
	}
	owners, err := s.owners(ctx, ids)
	if err != nil {
		return bad(err)
	}
	return jobs.Create(kind, ids[0], input, owners)
}

func (s *server) refresh(ctx context.Context, c openlist.Client, site, dir, req string) error {
	v, a, err := s.lookup(ctx, site)
	if err != nil {
		return err
	}
	if a == nil || a.client != c {
		return jobs.Offline
	}
	catalog := index.Catalog{DB: s.Store, Bus: s.Bus}
	return catalog.Refresh(ctx, v, c, dir, req, true)
}
func (s *server) mkdir(ctx context.Context, p transfer.Path, req string) (store.File, error) {
	_, a, err := s.lookup(ctx, p.Site)
	if err != nil {
		return store.File{}, err
	}
	if a == nil {
		return store.File{}, jobs.Offline
	}
	if err = a.client.Mutate(ctx, "mkdir", "", p.Path); err != nil {
		return store.File{}, err
	}
	if err = s.refresh(ctx, a.client, p.Site, path.Dir(p.Path), req); err != nil {
		return store.File{}, err
	}
	f, err := s.Store.ByPath(ctx, p.Site, p.Path)
	files.Describe(&f)
	return f, err
}

func (s *server) dispatch(parent context.Context, t jobs.Task, report jobs.Report) error {
	if s.Suspended != nil && s.Suspended() {
		return jobs.Offline
	}
	env, ctx, done, err := s.environment(parent, t.Owners)
	defer done()
	if err != nil {
		return err
	}
	updated := func(p transfer.Path) {
		_ = s.refresh(ctx, env.Clients[p.Site], p.Site, path.Dir(p.Path), t.Job.ID)
		_ = s.Bus.Publish("files.changed", t.Job.ID, map[string]string{"siteId": p.Site})
	}
	switch t.Job.Kind {
	case "cloud.register", "cloud.pause", "cloud.pin", "cloud.release", "cloud.copy":
		return cloudProblem(s.runCloud(ctx, env.Clients[t.Job.Site], t, report))
	case "folder.download":
		return s.downloadFolder(ctx, env, t, report)
	case "nas.container":
		return s.runContainer(ctx, t)
	case "download.add", "download.action":
		return s.runDownload(ctx, env, t)
	case "cache.clear", "diagnostics.export":
		return s.runDiagnostics(ctx, env, t)
	case "collection.scan":
		return s.collectionScan(ctx, env, t, report)
	case "source.import", "source.subscribe":
		return s.executeSource(ctx, env, t, report)
	case "cinema.plan", "cinema.apply", "cinema.scan", "cinema.scrape", "cinema.writeback":
		return s.executeCinema(ctx, env, t, report)
	case "library.scan", "photos.metadata":
		return s.executePhotos(ctx, env, t, report)
	case "tools.media":
		return s.executeMedia(ctx, env, t)
	case "sync.folder", "sync.metadata":
		return s.executeSync(ctx, env, t, report)
	case "index.scan":
		var v scan
		if err = json.Unmarshal(t.Input, &v); err != nil {
			return err
		}
		dirs := []string{v.Path}
		for i := 0; i < len(dirs); i++ {
			if len(dirs) > 100000 {
				return os.ErrInvalid
			}
			dir := dirs[i]
			if err = s.refresh(ctx, env.Clients[v.Site], v.Site, dir, t.Job.ID); err != nil {
				return err
			}
			if v.Recursive {
				for offset := 0; ; offset += 200 {
					entries, _, err := s.Store.Query(ctx, store.Query{Site: v.Site, Dir: dir, Limit: 200, Offset: offset})
					if err != nil {
						return err
					}
					for _, f := range entries[:min(len(entries), 200)] {
						if f.Kind == "folder" {
							dirs = append(dirs, f.Path)
						}
					}
					if len(entries) <= 200 {
						break
					}
				}
			}
			if err = report("scan", int64(i+1), int64(len(dirs)), "items", nil); err != nil {
				return err
			}
		}
		return nil
	case "transfer":
		var v transfer.Request
		if err = json.Unmarshal(t.Input, &v); err != nil {
			return err
		}
		if err = env.Copy(ctx, v, report); err != nil {
			return err
		}
		if v.Destination.Remote != nil {
			updated(*v.Destination.Remote)
		}
		return nil
	case "upload":
		var u transfer.Session
		if err = json.Unmarshal(t.Input, &u); err != nil {
			return err
		}
		n, parseErr := strconv.ParseInt(u.Upload.Size, 10, 64)
		if parseErr != nil || n < 0 || u.Upload.Offset != u.Upload.Size {
			return jobs.Conflict
		}
		if err = u.VerifyPrefix(env.Temp); err != nil {
			return err
		}
		flags := os.O_RDONLY
		if n == 0 {
			flags |= os.O_CREATE
		}
		f, err := os.OpenFile(u.File(env.Temp), flags, 0600)
		if err != nil {
			return err
		}
		if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() || st.Size() < n {
			f.Close()
			return jobs.Conflict
		}
		err = env.Write(ctx, transfer.Target{Remote: &u.Input.Destination}, io.LimitReader(f, n), n, u.Input.Checksum, u.Input.Collision, report)
		f.Close()
		if err != nil {
			return err
		}
		s.work.mu.Lock()
		delete(s.work.verifiedUploads, u.Upload.ID)
		s.work.mu.Unlock()
		_ = os.Remove(u.File(env.Temp))
		updated(u.Input.Destination)
		return nil
	}
	var v operation
	if err = json.Unmarshal(t.Input, &v); err != nil || len(v.Items) == 0 {
		return os.ErrInvalid
	}
	completed := map[string]bool{}
	for _, r := range t.Results {
		if r.Outcome == "ok" {
			completed[r.ID] = true
		}
	}
	failed := false
	for i, item := range v.Items {
		id := strconv.Itoa(i)
		if completed[id] {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f, e := s.Store.File(ctx, item.Source.ID)
		if e == nil && f.Rev != item.Source.Rev {
			e = store.ErrRevision
		}
		if e == nil {
			e = s.executeFile(ctx, env, f, item, v)
		}
		result := jobs.Result{ID: id, Label: f.Name, Outcome: "ok"}
		if e != nil {
			failed = true
			result.Outcome = "failed"
			result.Problem = &jobs.Problem{Code: "operation_failed", Message: "Verify source revision, destination and permissions."}
		}
		if err = report("files", int64(i+1), int64(len(v.Items)), "items", &result); err != nil {
			return err
		}
		if e == nil {
			if item.Destination != nil {
				updated(*item.Destination)
			}
			if v.Action != "copy" {
				updated(transfer.Path{Site: f.Site, Path: f.Path})
			}
		}
	}
	if failed {
		return errors.New("one or more items failed")
	}
	return nil
}

func (s *server) executeFile(ctx context.Context, env transfer.Env, f store.File, it opItem, v operation) error {
	c := env.Clients[f.Site]
	before, ok, err := c.Find(ctx, f.Path)
	if err != nil || !ok || before.Directory != (f.Kind == "folder") {
		return store.ErrRevision
	}
	if f.Size != nil && strconv.FormatInt(before.Size, 10) != *f.Size {
		return store.ErrRevision
	}
	if f.Modified != nil && (before.Modified == nil || before.Modified.UTC().Format("2006-01-02T15:04:05.000000000Z") != *f.Modified) {
		return store.ErrRevision
	}
	if v.Action == "delete" && v.Confirm {
		return c.Mutate(ctx, "remove", f.Path, "")
	}
	d := it.Destination
	if d == nil {
		return os.ErrInvalid
	}
	_, exists, err := env.Clients[d.Site].Find(ctx, d.Path)
	if err != nil {
		return err
	}
	if exists && v.Collision == "fail" {
		return jobs.Conflict
	}
	if f.Site == d.Site && !exists {
		if v.Action == "rename" || v.Action == "move" && path.Dir(f.Path) == path.Dir(d.Path) {
			if err := c.Mutate(ctx, "rename", f.Path, d.Path); err != nil {
				return err
			}
			return s.Store.Renamed(ctx, f, d.Path)
		}
		if path.Base(f.Path) == path.Base(d.Path) {
			return c.Mutate(ctx, v.Action, f.Path, d.Path)
		}
	}
	if before.Directory {
		return jobs.Conflict
	}
	req := transfer.Request{Source: transfer.Target{Remote: &transfer.Path{Site: f.Site, Path: f.Path}}, Destination: transfer.Target{Remote: d}, Engine: "go", Collision: v.Collision}
	env.Verify = v.Action != "copy"
	if err = env.Copy(ctx, req, nil); err != nil {
		return err
	}
	if v.Action == "copy" {
		return nil
	}
	after, ok, err := c.Find(ctx, f.Path)
	if err != nil || !ok || after.Size != before.Size || before.Modified == nil || after.Modified == nil || !after.Modified.Equal(*before.Modified) {
		return store.ErrRevision
	}
	return c.Mutate(ctx, "remove", f.Path, "")
}
