package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	c "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/cinema"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type cinemaTask struct {
	Library, Rev, Plan string
	Payload            json.RawMessage
}

func inScope(l photos.Library, f store.File) bool {
	if f.Site != l.Root.Site || f.Kind != "video" || l.Skip(f) {
		return false
	}
	for dir := path.Dir(f.Path); dir != l.Root.Path; dir = path.Dir(dir) {
		if !l.Recursive || dir == "/" || l.Skip(store.File{Path: dir, Name: path.Base(dir), Kind: "folder"}) {
			return false
		}
	}
	return true
}

// Requests with file IDs alone cannot select a library by accident.
func (s *server) scopeFor(ctx context.Context, ids []string) (photos.Library, error) {
	var lib photos.Library
	if len(ids) == 0 || len(ids) > 2000 {
		return lib, os.ErrInvalid
	}
	seen := map[string]bool{}
	var libs []photos.Library
	for _, id := range ids {
		if seen[id] {
			return lib, os.ErrInvalid
		}
		seen[id] = true
		f, e := s.Store.File(ctx, id)
		if e != nil {
			return lib, e
		}
		if libs == nil {
			libs, e = store.All[photos.Library](ctx, s.Store, libBucket(f.Site))
			if e != nil {
				return lib, e
			}
		}
		found := false
		for _, l := range libs {
			if cinemaLibrary(l) && inScope(l, f) {
				if found || lib.ID != "" && lib.ID != l.ID {
					return lib, jobs.Conflict
				}
				found = true
				lib = l
			}
		}
		if !found {
			return lib, os.ErrPermission
		}
	}
	return lib, nil
}
func (s *server) cinemaSubmit(w response, r *http.Request, p []string, key string, raw []byte) {
	ctx := r.Context()
	var l photos.Library
	var err error
	var plan c.Plan
	kind := "cinema." + p[1]
	bad := func() { workError(w, os.ErrInvalid) }
	switch p[1] {
	case "plans":
		if len(p) == 2 {
			var in c.Request
			if wire.Object(raw, &in) != nil || in.Library == "" || in.Files != nil && len(in.Files) == 0 {
				bad()
				return
			}
			l, err = s.library(ctx, in.Library)
			kind = "cinema.plan"
		} else {
			var in struct {
				MetadataOnly  bool   `json:"metadataOnly,omitempty"`
				SkipConflicts bool   `json:"skipConflicts,omitempty"`
				Rev           string `json:"rev"`
				Scrape        *bool  `json:"scrape"`
				Write         *bool  `json:"writeback"`
			}
			if wire.Object(raw, &in) != nil || in.Rev == "" || in.Scrape == nil || in.Write == nil || in.MetadataOnly && (!*in.Scrape || *in.Write || in.SkipConflicts) {
				bad()
				return
			}
			kind = "cinema.apply"
			if err = s.Store.Load(ctx, "cinema-plans", p[2], &plan); err == nil {
				l, err = s.library(ctx, plan.Library)
			}
		}
	case "scrape":
		var in c.Scrape
		if wire.Object(raw, &in) != nil || !c.Providers(in.Providers) || in.Match != nil && (len(in.Files) != 1 || !c.ValidID(in.Match.Provider, in.Match.External) || !slices.Contains(in.Providers, in.Match.Provider) || in.Match.Title == "") {
			bad()
			return
		}
		l, err = s.scopeFor(ctx, in.Files)
		if err == nil && l.Kind == "personal" && len(in.Providers) > 0 {
			workError(w, os.ErrPermission)
			return
		}
	case "writeback":
		var in c.Writeback
		if wire.Object(raw, &in) != nil || len(in.Kinds) == 0 {
			bad()
			return
		}
		for i, k := range in.Kinds {
			if !slices.Contains([]string{"nfo", "poster", "thumb"}, k) || slices.Contains(in.Kinds[:i], k) {
				bad()
				return
			}
		}
		l, err = s.scopeFor(ctx, in.Files)
	}
	if err != nil {
		cinemaError(w, err)
		return
	}
	if !cinemaLibrary(l) || l.Kind == "personal" && kind != "cinema.scrape" && kind != "cinema.writeback" {
		workError(w, os.ErrPermission)
		return
	}
	site := l.Root.Site
	owners, err := s.owners(ctx, []string{site})
	if err != nil {
		workError(w, err)
		return
	}
	j, err := s.work.engine.Apply(key+"\x00"+site+owners[site], raw, func() (jobs.Task, string, error) {
		t, state, e := jobs.Create(kind, site, cinemaTask{l.ID, l.Rev, plan.ID, raw}, owners)
		if e != nil || kind != "cinema.apply" {
			return t, state, e
		}
		fresh, current, e := s.loadPlan(ctx, p[2])
		if e != nil {
			return t, "", e
		}
		cfg, e := s.policy(ctx, site)
		if e != nil {
			return t, "", e
		}
		var a c.Apply
		if json.Unmarshal(raw, &a) != nil || fresh.Rev != a.Rev || current.Rev != fresh.LibraryRev || cfg.Rev != fresh.SettingsRev {
			return t, "", stalePlan
		}
		if fresh.Claim != "" || !a.MetadataOnly && !fresh.Ready(a.SkipConflicts).Safe() {
			return t, "", jobs.Conflict
		}
		for _, row := range fresh.Rows {
			f, e := s.Store.File(ctx, row.Source.ID)
			if e != nil || f.Rev != row.Source.Rev || f.Path != row.From.Path || f.Site != site {
				return t, "", stalePlan
			}
		}
		fresh.Claim = t.Job.ID
		t.CommitWith(store.Change{Bucket: "cinema-plans", ID: fresh.ID, Value: fresh})
		return t, state, nil
	})
	if err != nil {
		cinemaError(w, err)
		return
	}
	w.send(202, "data", j)
}

type cinemaRun struct {
	plans  map[string]c.Proposal
	s      *server
	ctx    context.Context
	env    transfer.Env
	l      photos.Library
	cfg    c.Settings
	task   jobs.Task
	report jobs.Report
}

func (s *server) executeCinema(ctx context.Context, env transfer.Env, t jobs.Task, report jobs.Report) error {
	var in cinemaTask
	if err := json.Unmarshal(t.Input, &in); err != nil {
		return err
	}
	l, err := s.library(ctx, in.Library)
	if err != nil {
		return err
	}
	if !cinemaLibrary(l) || l.Rev != in.Rev || l.Root.Site != t.Job.Site {
		return stalePlan
	}
	cfg, err := s.policy(ctx, t.Job.Site)
	if err != nil {
		return err
	}
	run := cinemaRun{s: s, ctx: ctx, env: env, l: l, cfg: cfg, task: t, report: report}
	switch t.Job.Kind {
	case "cinema.scan":
		prior, err := store.All[c.Record](ctx, s.Store, titles(l))
		if err != nil {
			return err
		}
		streamWalk := len(prior) == 0 && (!cfg.Auto || l.Kind == "personal")
		var videos []store.File
		var unflushed []c.Record
		streamedCount := 0
		lastFlush := time.Now()
		err = s.walkLibraryDirs(ctx, env, l, t.Job.ID, report, func(_ string, dirFiles []store.File) error {
			var dirVideos []store.File
			for _, f := range dirFiles {
				if f.Kind == "video" {
					videos = append(videos, f)
					dirVideos = append(dirVideos, f)
				}
			}
			if !streamWalk || len(dirVideos) == 0 {
				return nil
			}
			idx := run.companions(dirFiles)
			for _, f := range dirVideos {
				parsed := c.Parse(f.Name)
				rec := c.Record{
					Title: c.Title{
						ID:       l.ID + "." + f.ID,
						Rev:      "1",
						Library:  l.ID,
						Name:     parsed.Name,
						Year:     parsed.Year,
						Genres:   []string{},
						External: map[string]string{},
						Locked:   []string{},
						Files:    []string{f.ID},
					},
					Episodes: []c.Episode{},
				}
				if l.Kind == "personal" {
					rec.Name = c.Stem(f.Name)
					rec.Year = 0
				}
				if poster := run.localPoster(f, idx); poster != nil {
					rec.Merge(c.NFO{}, poster, true)
				}
				unflushed = append(unflushed, rec)
			}
			if streamedCount == 0 || len(unflushed) >= 16 || time.Since(lastFlush) >= streamFlushEvery {
				streamedCount += len(unflushed)
				if e := run.flushPreview(unflushed, streamedCount); e != nil {
					return e
				}
				unflushed = unflushed[:0]
				lastFlush = time.Now()
			}
			return nil
		})
		if err != nil {
			return err
		}
		if streamWalk && len(unflushed) > 0 {
			streamedCount += len(unflushed)
			if err = run.flushPreview(unflushed, streamedCount); err != nil {
				return err
			}
		}
		if (cfg.Auto || cfg.ScanFetch && len(cfg.Providers) > 0) && l.Kind != "personal" && len(videos) > 0 {
			plan, e := run.preview(videos, nil)
			if e != nil {
				return e
			}
			if !cfg.Auto {
				run.plans = plan.Proposals
				return run.catalog(videos, c.Scrape{Providers: cfg.Providers}, true)
			}
			if plan.Safe() {
				return run.apply(plan, c.Apply{Rev: plan.Rev, Scrape: true, Write: cfg.Write}, true)
			}
			run.plans = plan.Proposals
			if err = report("review", 0, 1, "items", &jobs.Result{ID: l.ID, Label: "改名有冲突，保留文件名并更新可匹配的资料", Outcome: "skipped"}); err != nil {
				return err
			}
			return run.catalog(videos, c.Scrape{Providers: cfg.Providers}, true)
		}
		return run.catalog(videos, c.Scrape{}, true)
	case "cinema.plan":
		var req c.Request
		if err = json.Unmarshal(in.Payload, &req); err != nil {
			return err
		}
		var videos []store.File
		if len(req.Files) == 0 {
			err = s.walkLibrary(ctx, env, l, t.Job.ID, report, func(f store.File) {
				if f.Kind == "video" {
					videos = append(videos, f)
				}
			})
		} else {
			videos, err = run.selected(req.Files)
		}
		if err != nil {
			return err
		}
		plan, e := run.preview(videos, nil)
		if e != nil {
			return e
		}
		for i, row := range plan.Rows {
			result := jobs.Result{ID: row.Source.ID, File: row.Source.ID, Label: path.Base(row.From.Path), Before: row.From.Path, After: row.To.Path, Outcome: "ok"}
			if row.Conflict != "" {
				result.Outcome = "skipped"
				result.Problem = &jobs.Problem{Code: "conflict", Message: row.Conflict}
			}
			if e = report("preview", int64(i+1), int64(len(plan.Rows)), "items", &result); e != nil {
				return e
			}
		}
		return s.Store.Batch(ctx, store.Change{Bucket: "cinema-plans", ID: plan.ID, Value: plan})
	case "cinema.apply":
		plan, _, e := s.loadPlan(ctx, in.Plan)
		if e != nil {
			return e
		}
		var a c.Apply
		if json.Unmarshal(in.Payload, &a) != nil || plan.Claim != t.Job.ID || plan.Rev != a.Rev {
			return stalePlan
		}
		return run.apply(plan, a, false)
	case "cinema.scrape":
		var req c.Scrape
		if err = json.Unmarshal(in.Payload, &req); err != nil {
			return err
		}
		videos, e := run.selected(req.Files)
		if e != nil {
			return e
		}
		if _, err = run.directories(videos, true); err != nil {
			return err
		}
		videos, err = run.selected(req.Files)
		if err != nil {
			return err
		}
		return run.catalog(videos, req, false)
	case "cinema.writeback":
		var req c.Writeback
		if err = json.Unmarshal(in.Payload, &req); err != nil {
			return err
		}
		videos, e := run.selected(req.Files)
		if e != nil {
			return e
		}
		return run.write(videos, req)
	}
	return os.ErrInvalid
}
func (x cinemaRun) selected(ids []string) ([]store.File, error) {
	seen := map[string]bool{}
	out := []store.File{}
	for _, id := range ids {
		f, err := x.s.Store.File(x.ctx, id)
		if err != nil {
			return nil, err
		}
		if seen[id] || !inScope(x.l, f) {
			return nil, os.ErrInvalid
		}
		seen[id] = true
		out = append(out, f)
	}
	return out, nil
}
func (x cinemaRun) directories(videos []store.File, refresh bool) (map[string][]store.File, error) {
	dirs := map[string][]store.File{}
	for _, v := range videos {
		d := path.Dir(v.Path)
		if _, ok := dirs[d]; ok {
			continue
		}
		if refresh {
			if err := x.s.refresh(x.ctx, x.env.Clients[v.Site], v.Site, d, x.task.Job.ID); err != nil {
				return nil, err
			}
		}
		rows, err := x.s.members(x.ctx, v.Site, d)
		if err != nil {
			return nil, err
		}
		dirs[d] = rows
	}
	return dirs, nil
}
func (x cinemaRun) preview(videos []store.File, frozen map[string]c.Proposal) (c.Plan, error) {
	dirs, err := x.directories(videos, true)
	if err != nil {
		return c.Plan{}, err
	}
	for _, v := range videos {
		fresh, e := x.s.Store.File(x.ctx, v.ID)
		if e != nil || fresh.Rev != v.Rev || v.Path != fresh.Path {
			return c.Plan{}, stalePlan
		}
	}
	libs, err := store.All[photos.Library](x.ctx, x.s.Store, libBucket(x.l.Root.Site))
	if err != nil {
		return c.Plan{}, err
	}
	for _, other := range libs {
		if other.Kind != "personal" {
			continue
		}
		for _, f := range videos {
			if inScope(other, f) {
				return c.Plan{}, os.ErrPermission
			}
		}
	}
	proposals, err := x.resolve(videos, dirs, frozen)
	if err != nil {
		return c.Plan{}, err
	}
	plan := c.PreviewWith(x.l.ID, x.l.Rev, x.cfg, videos, dirs, proposals)
	for i, r := range plan.Rows {
		if x.l.Skip(store.File{Path: r.From.Path, Name: path.Base(r.From.Path)}) || x.l.Skip(store.File{Path: r.To.Path, Name: path.Base(r.To.Path)}) || !strings.HasPrefix(r.To.Path, strings.TrimSuffix(x.l.Root.Path, "/")+"/") {
			plan.Rows[i].Conflict = "excluded"
		}
	}
	plan.ID = x.task.Job.ID
	plan.Rev = "1"
	plan.Owner = x.task.Owners[x.l.Root.Site]
	plan.Expires = time.Now().UTC().Add(30 * time.Minute)
	return plan, nil
}
