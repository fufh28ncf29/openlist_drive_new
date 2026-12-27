package httpapi

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	c "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/cinema"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
)

func (x cinemaRun) apply(plan c.Plan, a c.Apply, full bool) error {
	if x.l.Kind == "personal" || !plan.Safe() || plan.Library != x.l.ID || plan.Rev != a.Rev || plan.LibraryRev != x.l.Rev || plan.SettingsRev != x.cfg.Rev || time.Now().After(plan.Expires) {
		return stalePlan
	}
	videos, err := x.selected(plan.Files)
	if err != nil {
		return err
	}
	// Rebuild against fresh remote listings, including subtitle and poster revisions.
	latest, err := x.preview(videos)
	if err != nil {
		return err
	}
	if !latest.Safe() || latest.Snapshot != plan.Snapshot || len(latest.Rows) != len(plan.Rows) {
		return stalePlan
	}
	for i, row := range latest.Rows {
		if row != plan.Rows[i] {
			return stalePlan
		}
	}
	if err = x.rename(plan); err != nil {
		return err
	}
	videos, err = x.selected(plan.Files)
	if err != nil {
		return err
	}
	req := c.Scrape{}
	if a.Scrape {
		req.Providers = x.cfg.Providers
	}
	if err = x.catalog(videos, req, full); err != nil {
		return err
	}
	if a.Write {
		return x.write(videos, c.Writeback{Kinds: []string{"nfo", "poster"}})
	}
	return nil
}
func (x cinemaRun) rename(plan c.Plan) (err error) {
	s := x.s
	ctx := x.ctx
	site := x.l.Root.Site
	client := x.env.Clients[site]
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	lib, err := s.library(ctx, x.l.ID)
	if err != nil {
		return err
	}
	cfg, err := s.policy(ctx, site)
	if err != nil {
		return err
	}
	if cfg.Rev != plan.SettingsRev || lib.Rev != plan.LibraryRev {
		return stalePlan
	}
	done := []c.Rename{}
	dirs := map[string]bool{}
	defer func() {
		// Cloud drivers do not expose a multi-file transaction. Only reverse a
		// confirmed rename if its original name is still free.
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		if err != nil {
			for i := len(done) - 1; i >= 0; i-- {
				row := done[i]
				outcome := "failed"
				_, busy, e := client.Find(clean, row.From.Path)
				f, localErr := s.Store.File(clean, row.Source.ID)
				if e == nil && !busy && localErr == nil && (f.Path == row.From.Path || f.Path == row.To.Path) {
					if e = client.Mutate(clean, "rename", row.To.Path, row.From.Path); e == nil {
						if f.Path == row.To.Path {
							e = s.Store.Renamed(clean, f, row.From.Path)
						}
						if e == nil {
							outcome = "rolledBack"
						}
					}
				}
				_ = x.report("rollback", int64(len(done)-i), int64(len(done)), "items", &jobs.Result{ID: row.Source.ID, Label: "补偿改名", Before: row.To.Path, After: row.From.Path, Outcome: outcome})
			}
		}
		for dir := range dirs {
			if e := s.refresh(clean, client, site, dir, x.task.Job.ID); e != nil && err == nil {
				err = e
			}
		}
		if len(dirs) > 0 {
			_ = s.Bus.Publish("files.changed", x.task.Job.ID, map[string]string{"siteId": site})
		}
	}()
	for i, row := range plan.Rows {
		if row.From.Path == row.To.Path {
			continue
		}
		f, e := s.Store.File(ctx, row.Source.ID)
		if e != nil || f.Site != site || f.Path != row.From.Path || f.Rev != row.Source.Rev || path.Dir(f.Path) != path.Dir(row.To.Path) {
			return stalePlan
		}
		if _, found, e := client.Find(ctx, row.To.Path); e != nil {
			return e
		} else if found {
			return stalePlan
		}
		result := jobs.Result{ID: f.ID, File: f.ID, Label: f.Name, Before: f.Path, After: row.To.Path, Outcome: "ok"}
		dirs[path.Dir(f.Path)] = true
		if e = client.Mutate(ctx, "rename", f.Path, row.To.Path); e == nil {
			done = append(done, row)
			e = s.Store.Renamed(ctx, f, row.To.Path)
		}
		if e != nil {
			result.Outcome = "failed"
			_ = x.report("rename", int64(i), int64(len(plan.Rows)), "items", &result)
			return e
		}
		if e = x.report("rename", int64(i+1), int64(len(plan.Rows)), "items", &result); e != nil {
			return e
		}
	}
	return nil
}
func (x cinemaRun) artwork(v c.Record, f store.File, kind string) ([]byte, error) {
	if kind == "poster" {
		var b []byte
		var err error
		if v.Poster != nil {
			img, e := x.s.Store.File(x.ctx, *v.Poster)
			if e != nil {
				return nil, e
			}
			if img.Site != f.Site || img.Kind != "photo" {
				return nil, os.ErrPermission
			}
			b, err = x.read(img, 20<<20)
		} else if v.Image != "" {
			b, err = c.Image(x.ctx, v.Image)
		}
		if err != nil {
			return nil, err
		}
		if len(b) > 0 {
			return tools.Thumbnail(b, 1440)
		}
	}
	if !tools.Has("ffmpeg") {
		return nil, tools.ErrUnavailable
	}
	edge := 640
	if kind == "poster" {
		edge = 1080
	}
	_, b, e := media.Process(x.ctx, x.env.Clients[f.Site], x.env.Temp, f, media.Request{Action: "frame", File: f.ID, Edge: edge})
	return b, e
}
func (x cinemaRun) write(videos []store.File, req c.Writeback) error {
	if x.l.Kind == "personal" {
		return os.ErrPermission
	}
	ctx := x.ctx
	s := x.s
	site := x.l.Root.Site
	client := x.env.Clients[site]
	list, err := store.All[c.Record](ctx, s.Store, titles(x.l))
	if err != nil {
		return err
	}
	byFile := map[string]c.Record{}
	for _, v := range list {
		for _, id := range v.Files {
			byFile[id] = v
		}
	}
	var failed error
	for i, f := range videos {
		v, found := byFile[f.ID]
		if !found {
			return os.ErrInvalid
		}
		dir := path.Dir(f.Path)
		changed := false
		for _, kind := range req.Kinds {
			suffix := map[string]string{"nfo": ".nfo", "poster": "-poster.jpg", "thumb": "-thumb.jpg"}[kind]
			if suffix == "" {
				return os.ErrInvalid
			}
			dst := path.Join(dir, c.Stem(f.Name)+suffix)
			if x.l.Skip(store.File{Path: dst, Name: path.Base(dst)}) {
				return os.ErrPermission
			}
			result := jobs.Result{ID: f.ID + "-" + kind, File: f.ID, Label: path.Base(dst), After: dst, Outcome: "ok"}
			put := func() error {
				if _, exists, e := client.Find(ctx, dst); e != nil {
					return e
				} else if exists && !req.Overwrite {
					result.Outcome = "skipped"
					return nil
				}
				var b []byte
				var e error
				if kind == "nfo" {
					b, e = v.Encode(f.ID)
				} else {
					b, e = x.artwork(v, f, kind)
				}
				if e != nil {
					return e
				}
				current, e := s.library(ctx, x.l.ID)
				if e != nil {
					return e
				}
				if current.Root != x.l.Root || current.Kind != x.l.Kind || !inScope(current, f) {
					return stalePlan
				}
				var record c.Record
				if e = s.Store.Load(ctx, titles(current), v.ID, &record); e != nil || record.Rev != v.Rev {
					return stalePlan
				}
				peers, e := client.List(ctx, dir, true)
				if e != nil {
					return e
				}
				present := false
				for _, file := range peers {
					if file.Name == f.Name {
						present = true
					}
					if strings.EqualFold(file.Name, path.Base(dst)) && (!req.Overwrite || file.Directory || file.Name != path.Base(dst)) {
						result.Outcome = "skipped"
						return nil
					}
				}
				if !present {
					return stalePlan
				}
				return client.Put(ctx, dst, bytes.NewReader(b), int64(len(b)))
			}
			if e := put(); e != nil {
				if errors.Is(e, tools.ErrUnavailable) {
					result.Outcome = "skipped"
					result.Problem = &jobs.Problem{Code: "capability_unavailable", Message: "缺少封面或抽帧工具"}
				} else {
					failed = e
					result.Outcome = "failed"
					result.Problem = &jobs.Problem{Code: "upstream_failed", Message: "旁车写入失败"}
				}
			} else if result.Outcome == "ok" {
				changed = true
			}
			if err = x.report("writeback", int64(i+1), int64(len(videos)), "items", &result); err != nil {
				return err
			}
		}
		if changed {
			if err = s.refresh(ctx, client, site, dir, x.task.Job.ID); err != nil {
				return err
			}
			_ = s.Bus.Publish("files.changed", x.task.Job.ID, map[string]string{"siteId": site})
		}
	}
	if failed != nil {
		return failed
	}
	return x.catalog(videos, c.Scrape{}, false)
}
