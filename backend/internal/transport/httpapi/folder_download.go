package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

type folderRequest struct {
	ID  string `json:"fileId"`
	Rev string `json:"rev"`
}

type folderTask struct {
	ID, Rev, Name, Label string
	Desktop              bool
}

func downloadName(name string) bool {
	return name != "." && !strings.Contains(name, "/") && transfer.ValidLocal(transfer.Local{Root: "download", Relative: name})
}

// Never accept a destination path from the webview. Re-resolve the sandbox
// on launch, since iOS may relocate it between sessions.
func (s *server) folderTarget(f store.File) (folderTask, error) {
	v := folderTask{ID: f.ID, Rev: f.Rev, Name: f.Name + " - " + events.ID()[:10]}
	v.Desktop = s.LocalKernel && (runtime.GOOS == "windows" || runtime.GOOS == "darwin")
	v.Label = "/本机文件/下载/" + v.Name
	if v.Desktop {
		v.Label = "~/Downloads/OpenList Drive/" + v.Name
	}
	if !downloadName(v.Name) {
		return v, os.ErrInvalid
	}
	return v, nil
}

func (s *server) downloadFolder(ctx context.Context, env transfer.Env, t jobs.Task, report jobs.Report) error {
	var v folderTask
	if json.Unmarshal(t.Input, &v) != nil || !downloadName(v.Name) {
		return os.ErrInvalid
	}
	f, err := s.Store.File(ctx, v.ID)
	if err != nil {
		return err
	}
	if f.Kind != "folder" || f.Site != t.Job.Site || f.Rev != v.Rev {
		return store.ErrRevision
	}
	base := filepath.Join(s.DataDir, "OpenList", "Files", "下载")
	if v.Desktop {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		base = filepath.Join(home, "Downloads", "OpenList Drive")
	} else if s.LocalKernel {
		if err := s.writable(ctx, "local", v.Label); err != nil {
			return err
		}
	}
	client := env.Clients[f.Site]
	dirs := []string{""}
	type entry struct {
		rel  string
		size int64
	}
	var files []entry
	// Enumerate first, so the output can never feed back into this walk.
	for i := 0; i < len(dirs); i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		children, err := client.List(ctx, path.Join(f.Path, dirs[i]), true)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, child := range children {
			name := child.Name
			key := strings.ToLower(name)
			if !downloadName(name) || seen[key] || len(dirs)+len(files) > 100000 || strings.Count(dirs[i], "/") >= 64 {
				return os.ErrInvalid
			}
			seen[key] = true
			rel := path.Join(dirs[i], name)
			if child.Directory {
				dirs = append(dirs, rel)
			} else {
				files = append(files, entry{rel, child.Size})
			}
		}
		if err := report("enumerate", int64(i+1), -1, "items", nil); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return err
	}
	dest := filepath.Join(base, v.Name)
	if err := os.Mkdir(dest, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if st, err := os.Lstat(dest); err != nil || !st.IsDir() {
		return os.ErrPermission
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	env.Roots = map[string]transfer.Root{"download": {Path: dest, Writable: true}}
	for _, rel := range dirs[1:] {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := root.Mkdir(rel, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if st, err := root.Lstat(rel); err != nil || !st.IsDir() {
			return os.ErrPermission
		}
	}
	total := int64(len(files))
	for i, item := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Copy publishes complete files atomically. Paused/retried jobs
		// reuse their private destination and never replace changed files.
		if st, err := root.Lstat(item.rel); err == nil {
			if !st.Mode().IsRegular() || st.Size() != item.size {
				return jobs.Conflict
			}
		} else if errors.Is(err, os.ErrNotExist) {
			req := transfer.Request{
				Source:      transfer.Target{Remote: &transfer.Path{Site: f.Site, Path: path.Join(f.Path, item.rel)}},
				Destination: transfer.Target{Local: &transfer.Local{Root: "download", Relative: item.rel}},
				Engine:      "go", Collision: "fail",
			}
			if err := env.Copy(ctx, req, nil); err != nil {
				return err
			}
		} else {
			return err
		}
		if err := report("download", int64(i+1), total, "items", nil); err != nil {
			return err
		}
	}
	if !v.Desktop && s.LocalKernel {
		if _, a, err := s.lookup(ctx, "local"); err == nil && a != nil {
			for _, dir := range []string{"/本机文件", "/本机文件/下载", v.Label} {
				_ = s.refresh(ctx, a.client, "local", dir, t.Job.ID)
			}
			_ = s.Bus.Publish("files.changed", t.Job.ID, map[string]string{"siteId": "local"})
		}
	}
	return report("download", total, total, "items", nil)
}
