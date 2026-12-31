package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/cloudfiles"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type cloudRegistry struct {
	mu    sync.Mutex
	roots map[string]cloudfiles.Root
}

type cloudMount struct {
	ID, Site, Owner, Path, File string
	Paused, Incomplete          bool
}

type cloudRequest struct {
	ID      string `json:"fileId"`
	Rev     string `json:"rev"`
	Action  string `json:"action"`
	Confirm bool   `json:"confirm"`
}

type cloudView struct {
	cloudfiles.Info
	Root  string `json:"rootId,omitempty"`
	File  string `json:"fileId,omitempty"`
	Rev   string `json:"rev,omitempty"`
	Path  string `json:"path,omitempty"`
	State string `json:"state"`
}

func cloudBucket(site string) string { return "data:" + site + ":cloud-roots" }

func cloudID(site, owner, dir string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(site+"\x00"+owner+"\x00"+dir)))
}

func (m cloudMount) contains(f store.File) bool {
	return m.Site == f.Site && (m.Path == f.Path || strings.HasPrefix(f.Path, m.Path+"/"))
}

func (m cloudMount) relative(f store.File) string {
	return strings.TrimPrefix(f.Path, m.Path+"/")
}

func (m cloudMount) token(f store.File) string {
	return f.ID + ":" + f.Rev + ":" + cloudID(m.ID, f.Site, f.Path)
}

func cloudSize(f store.File) (int64, error) {
	if f.Size != nil {
		if n, err := strconv.ParseInt(*f.Size, 10, 64); err == nil && n >= 0 {
			return n, nil
		}
	}
	return 0, jobs.Conflict
}

func (s *server) cloudMounts(ctx context.Context, site, owner string) ([]cloudMount, error) {
	all, err := store.All[cloudMount](ctx, s.Store, cloudBucket(site))
	if err != nil {
		return nil, err
	}
	list := all[:0]
	for _, m := range all {
		if m.Site == site && m.Owner == owner && m.ID == cloudID(site, owner, m.Path) {
			list = append(list, m)
		}
	}
	return list, nil
}

func (s *server) restoreCloud() {
	if !cloudfiles.Available() {
		return
	}
	ctx := context.Background()
	sites, _ := s.Store.Sites(ctx)
	for _, site := range sites {
		mounts, _ := s.cloudMounts(ctx, site.ID, site.Base+"\x00"+site.Account)
		for _, m := range mounts {
			if !m.Paused {
				_, _ = s.connectCloud(m, false)
			}
		}
	}
}

func (s *server) connectCloud(m cloudMount, create bool) (cloudfiles.Root, error) {
	reg := &s.work.cloud
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if r := reg.roots[m.ID]; r != nil {
		return r, nil
	}
	if m.ID != cloudID(m.Site, m.Owner, m.Path) {
		return nil, os.ErrPermission
	}
	dir := filepath.Join(s.DataDir, "CloudFiles", m.ID)
	r, err := cloudfiles.Connect(dir, m.ID, create, func(ctx context.Context, token string, offset, length int64) (io.ReadCloser, error) {
		return s.fetchCloud(ctx, m, token, offset, length)
	})
	if err != nil {
		return nil, err
	}
	if err = r.Watch(func(ctx context.Context, rel, action string) {
		s.shellCloudChange(ctx, m, r, rel, action)
	}); err != nil {
		r.Close()
		return nil, err
	}
	if reg.roots == nil {
		reg.roots = make(map[string]cloudfiles.Root)
	}
	reg.roots[m.ID] = r
	return r, nil
}

func (reg *cloudRegistry) close(id string) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	for key, r := range reg.roots {
		if key == id || id == "" {
			r.Close()
			delete(reg.roots, key)
		}
	}
}

func (reg *cloudRegistry) get(id string) cloudfiles.Root {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return reg.roots[id]
}

func verifyCloud(ctx context.Context, client openlist.Client, f store.File, size int64) error {
	item, ok, err := client.Find(ctx, f.Path)
	if err != nil {
		return err
	}
	if !ok || item.Directory || item.Size != size || f.Modified == nil || item.Modified == nil || item.Modified.UTC().Format("2006-01-02T15:04:05.000000000Z") != *f.Modified {
		return jobs.Conflict
	}
	return nil
}

type cloudStream struct {
	io.ReadCloser
	done func()
}

func (r cloudStream) Close() error {
	r.done()
	return r.ReadCloser.Close()
}

func (s *server) fetchCloud(parent context.Context, m cloudMount, token string, offset, length int64) (io.ReadCloser, error) {
	id, _, ok := strings.Cut(token, ":")
	if !ok {
		return nil, os.ErrPermission
	}
	f, err := s.Store.File(parent, id)
	if err != nil || !m.contains(f) || m.token(f) != token || f.Kind == "folder" {
		return nil, jobs.Conflict
	}
	size, err := cloudSize(f)
	if err != nil || offset < 0 || length <= 0 || length > size-offset {
		return nil, os.ErrInvalid
	}
	env, ctx, done, err := s.environment(parent, map[string]string{m.Site: m.Owner})
	if err != nil {
		return nil, err
	}
	client := env.Clients[m.Site]
	if err = verifyCloud(ctx, client, f, size); err != nil {
		done()
		return nil, err
	}
	span := ""
	if length != size {
		span = fmt.Sprintf("bytes=%d-%d", offset, offset+length-1)
	}
	res, err := client.Stream(ctx, f.Path, span)
	if err != nil {
		done()
		return nil, err
	}
	return cloudStream{res.Body, done}, nil
}

func (s *server) cloudView(ctx context.Context, m cloudMount, f store.File) cloudView {
	v := cloudView{Root: m.ID, File: m.File, Path: m.Path, State: "disconnected"}
	if m.Paused {
		v.State = "paused"
	}
	if folder, err := s.Store.File(ctx, m.File); err == nil && folder.Site == m.Site && folder.Path == m.Path {
		v.Rev = folder.Rev
	}
	r := s.work.cloud.get(m.ID)
	if r == nil || m.Paused {
		return v
	}
	if f.ID == "" || f.Path == m.Path {
		v.State = "connected"
		if m.Incomplete {
			v.State = "incomplete"
		}
		return v
	}
	v.State = "unverified"
	if f.Kind == "folder" {
		v.State = "nested"
		return v
	}
	size, err := cloudSize(f)
	if err != nil {
		return v
	}
	info, err := r.Inspect(m.relative(f), m.token(f))
	if err == nil {
		v.Info, v.State = info, info.State(size)
	}
	return v
}

func (s *server) cloudStatus(w response, r *http.Request) {
	if !cloudfiles.Available() {
		workError(w, tools.ErrUnavailable)
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	site := q.Get("siteId")
	if site == "" || !queryOK(q, "siteId, fileId") {
		w.fail(400, "invalid_request")
		return
	}
	owners, err := s.owners(ctx, []string{site})
	if err != nil {
		workError(w, err)
		return
	}
	all, err := s.cloudMounts(ctx, site, owners[site])
	if err != nil {
		workError(w, err)
		return
	}
	if id := q.Get("fileId"); id != "" {
		f, err := s.Store.File(ctx, id)
		if err != nil || f.Site != site {
			workError(w, os.ErrPermission)
			return
		}
		for _, m := range all {
			if m.contains(f) {
				w.send(200, "data", s.cloudView(ctx, m, f))
				return
			}
		}
		w.send(200, "data", cloudView{State: "unmanaged"})
		return
	}
	views := []cloudView{}
	for _, m := range all {
		views = append(views, s.cloudView(ctx, m, store.File{}))
	}
	w.send(200, "data", views)
}

func (s *server) prepareCloud(ctx context.Context, raw []byte) (jobs.Task, string, error) {
	if !cloudfiles.Available() {
		return jobs.Task{}, "", tools.ErrUnavailable
	}
	var v cloudRequest
	if wire.Object(raw, &v) != nil || !allowed("register, pause, pin, release, copy", v.Action) || !v.Confirm {
		return jobs.Task{}, "", os.ErrInvalid
	}
	f, err := s.Store.File(ctx, v.ID)
	if err != nil {
		return jobs.Task{}, "", err
	}
	if f.Rev != v.Rev || (f.Kind == "folder") != (v.Action == "register" || v.Action == "pause") {
		return jobs.Task{}, "", jobs.Conflict
	}
	owners, err := s.owners(ctx, []string{f.Site})
	if err != nil {
		return jobs.Task{}, "", err
	}
	return jobs.Create("cloud."+v.Action, f.Site, v, owners)
}

func cloudProblem(err error) error {
	var problem *jobs.Problem
	if errors.As(err, &problem) {
		return problem
	}
	switch {
	case err == nil, errors.Is(err, jobs.Offline), errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, cloudfiles.ErrDirty):
		return &jobs.Problem{Code: "cloud_dirty", Message: "本机有未同步的修改，已阻止操作。请先保存编辑副本。", Retryable: true}
	case errors.Is(err, cloudfiles.ErrUnconfirmed):
		return &jobs.Problem{Code: "cloud_unconfirmed", Message: "Windows 尚未确认磁盘状态，请刷新后再检查。", Retryable: true}
	case errors.Is(err, jobs.Conflict), errors.Is(err, cloudfiles.ErrConflict):
		return &jobs.Problem{Code: "cloud_conflict", Message: "无法核对文件名、版本或占位文件身份。请刷新目录并核对本机文件。", Retryable: true}
	case errors.Is(err, os.ErrPermission):
		return &jobs.Problem{Code: "cloud_permission", Message: "无法访问文件，请检查当前账号和目录的读写权限。", Retryable: true}
	default:
		return &jobs.Problem{Code: "cloud_failed", Message: "按需文件操作未完成。请检查站点连接、Windows 云文件支持和文件占用情况。", Retryable: true}
	}
}

func (s *server) runCloud(ctx context.Context, client openlist.Client, t jobs.Task, report jobs.Report) error {
	var v cloudRequest
	if json.Unmarshal(t.Input, &v) != nil || !v.Confirm || t.Job.Kind != "cloud."+v.Action {
		return os.ErrInvalid
	}
	f, err := s.Store.File(ctx, v.ID)
	if err != nil || f.Site != t.Job.Site || f.Rev != v.Rev {
		return jobs.Conflict
	}
	owner := t.Owners[f.Site]
	list, err := s.cloudMounts(ctx, f.Site, owner)
	if err != nil {
		return err
	}
	var m cloudMount
	for _, old := range list {
		if old.contains(f) {
			m = old
		} else if v.Action == "register" && strings.HasPrefix(old.Path, f.Path+"/") {
			return jobs.Conflict
		}
	}
	if f.Kind == "folder" {
		if m.ID != "" && m.Path != f.Path {
			return jobs.Conflict
		}
		if v.Action == "pause" && m.ID != "" {
			m.Paused = true
			if err = s.Store.Batch(ctx, store.Change{Bucket: cloudBucket(f.Site), ID: m.ID, Value: m}); err != nil {
				return err
			}
			s.work.cloud.close(m.ID)
			return nil
		}
		if v.Action != "register" {
			return os.ErrInvalid
		}
		wasConnected := m.ID != "" && s.work.cloud.get(m.ID) != nil
		m = cloudMount{ID: cloudID(f.Site, owner, f.Path), Site: f.Site, Owner: owner, Path: f.Path, File: f.ID, Incomplete: true}
		root, err := s.connectCloud(m, true)
		if err != nil {
			return err
		}
		save := func() error {
			return s.Store.Batch(ctx, store.Change{Bucket: cloudBucket(f.Site), ID: m.ID, Value: m})
		}
		if err = save(); err != nil {
			if !wasConnected {
				s.work.cloud.close(m.ID)
			}
			return err
		}
		if err = s.populateCloud(ctx, client, t.Job.ID, m, root, report); err != nil {
			return err
		}
		m.Incomplete = false
		return save()
	}
	root := s.work.cloud.get(m.ID)
	if root == nil || m.Paused {
		return jobs.Conflict
	}
	if v.Action == "copy" {
		return s.copyCloudEdit(ctx, client, t.Job.ID, m, f, root)
	}
	size, err := cloudSize(f)
	if err != nil {
		return err
	}
	if err = verifyCloud(ctx, client, f, size); err != nil {
		return err
	}
	rel, token := m.relative(f), m.token(f)
	if err = root.Change(rel, token, v.Action, size); err != nil {
		return err
	}
	// Release the exclusive handle, then sample again through a fresh handle.
	info, err := root.Inspect(rel, token)
	if err != nil {
		return err
	}
	if v.Action == "release" && info.State(size) != "online" || v.Action == "pin" && info.State(size) != "pinned" {
		return cloudfiles.ErrUnconfirmed
	}
	return report("verified", 1, 1, "items", nil)
}

func (s *server) populateCloud(ctx context.Context, c openlist.Client, req string, m cloudMount, root cloudfiles.Root, report jobs.Report) error {
	dirs := []string{m.Path}
	var count int64
	for i := 0; i < len(dirs); i++ {
		dir := dirs[i]
		if err := s.refresh(ctx, c, m.Site, dir, req); err != nil {
			return err
		}
		items, err := s.members(ctx, m.Site, dir)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, f := range items {
			if err := ctx.Err(); err != nil {
				return err
			}
			key := strings.ToLower(f.Name)
			if !m.contains(f) || !cloudfiles.ValidName(f.Name) || seen[key] || count >= 100000 || strings.Count(m.relative(f), "/") >= 64 {
				return jobs.Conflict
			}
			seen[key] = true
			size := int64(-1)
			if f.Kind == "folder" {
				dirs = append(dirs, f.Path)
			} else if size, err = cloudSize(f); err != nil || f.Modified == nil {
				return jobs.Conflict
			}
			if err = root.Create(m.relative(f), m.token(f), size); err != nil {
				return err
			}
			count++
			if err := report("placeholders", count, -1, "items", nil); err != nil {
				return err
			}
		}
	}
	return report("placeholders", count, count, "items", nil)
}

// Publish edits only as a separate object. The original and the dirty
// placeholder remain untouched until an explicit conflict resolution.
func (s *server) copyCloudEdit(ctx context.Context, c openlist.Client, req string, m cloudMount, f store.File, root cloudfiles.Root) error {
	ext := path.Ext(f.Name)
	dst := strings.TrimSuffix(f.Path, ext) + " (本地编辑-" + req + ")" + ext
	if err := s.writable(ctx, m.Site, dst); err != nil {
		return err
	}
	if _, exists, err := c.Find(ctx, dst); err != nil || exists {
		return jobs.Conflict
	}
	file, size, err := root.OpenEdits(m.relative(f), m.token(f))
	if err != nil {
		return &jobs.Problem{Code: "cloud_edit_open", Message: "无法锁定已修改的占位文件，请先关闭编辑器并确认文件身份。"}
	}
	defer file.Close()
	if err = c.Put(ctx, dst, io.LimitReader(file, size), size); err != nil {
		return &jobs.Problem{Code: "cloud_edit_upload", Message: "上传结果未知，请核对远端目录后再决定是否重试。"}
	}
	if item, exists, err := c.Find(ctx, dst); err != nil || !exists || item.Size != size {
		return &jobs.Problem{Code: "cloud_edit_verify", Message: "未能核实云端副本大小，请检查远端目录，避免重复上传。"}
	}
	if err := s.refresh(ctx, c, m.Site, path.Dir(dst), req); err != nil {
		return &jobs.Problem{Code: "cloud_edit_refresh", Message: "已确认远端副本大小，目录索引未刷新。请刷新目录，无需重新上传。"}
	}
	_ = s.Bus.Publish("files.changed", req, map[string]string{"siteId": m.Site})
	return nil
}

func (s *server) shellCloudChange(parent context.Context, m cloudMount, root cloudfiles.Root, rel, action string) {
	f, err := s.Store.ByPath(parent, m.Site, path.Join(m.Path, rel))
	if err != nil || f.Kind == "folder" || !m.contains(f) || m.relative(f) != rel {
		return
	}
	size, err := cloudSize(f)
	if err != nil {
		return
	}
	token := m.token(f)
	info, err := root.Inspect(rel, token)
	if err != nil || info.Dirty() || action == "release" && (!info.Unpinned || info.OnDisk == 0) || action == "pin" && (!info.Pinned || info.OnDisk >= size) {
		return
	}
	env, ctx, done, err := s.environment(parent, map[string]string{m.Site: m.Owner})
	if err != nil {
		return
	}
	defer done()
	if verifyCloud(ctx, env.Clients[m.Site], f, size) != nil || ctx.Err() != nil {
		return
	}
	if root.Change(rel, token, "shell."+action, size) == nil {
		_ = s.Bus.Publish("cloud.changed", "", map[string]string{"siteId": m.Site, "fileId": f.ID})
	}
}
