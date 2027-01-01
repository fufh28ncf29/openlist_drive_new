package httpapi

import (
	"io"
	"os"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	c "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/cinema"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func (x cinemaRun) read(f store.File, limit int64) ([]byte, error) {
	if f.Site != x.l.Root.Site {
		return nil, os.ErrPermission
	}
	res, err := x.env.Clients[f.Site].Stream(x.ctx, f.Path, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, os.ErrInvalid
	}
	return b, err
}

type sidecarIndex struct {
	files  map[string]*store.File
	videos int
}

func (x cinemaRun) companions(peers []store.File) sidecarIndex {
	idx := sidecarIndex{files: map[string]*store.File{}}
	for i := range peers {
		v := &peers[i]
		if v.Kind == "video" {
			idx.videos++
		} else if v.Kind != "folder" && !x.l.Skip(*v) {
			idx.files[strings.ToLower(v.Name)] = v
		}
	}
	return idx
}

func (x cinemaRun) localPoster(f store.File, idx sidecarIndex) *store.File {
	stem := strings.ToLower(c.Stem(f.Name))
	hasNFO := idx.files[stem+".nfo"] != nil || (idx.videos == 1 && x.l.Kind != "personal" && idx.files["movie.nfo"] != nil)
	keys := store.ArtworkKeys(stem, hasNFO, idx.videos == 1)
	if !hasNFO {
		keys = append(keys, stem)
	}
	for _, key := range keys {
		for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".avif"} {
			if image := idx.files[key+ext]; image != nil {
				return image
			}
		}
	}
	return nil
}

func (x cinemaRun) flushPreview(batch []c.Record, totalCount int) error {
	if len(batch) == 0 {
		return nil
	}
	s := x.s
	s.work.mu.Lock()
	fresh, err := s.library(x.ctx, x.l.ID)
	if err != nil {
		s.work.mu.Unlock()
		return err
	}
	if fresh.Rev != x.l.Rev {
		s.work.mu.Unlock()
		return stalePlan
	}
	changes := make([]store.Change, 0, len(batch)+1)
	for _, rec := range batch {
		changes = append(changes, store.Change{Bucket: titles(x.l), ID: rec.ID, Value: rec})
	}
	if totalCount > 0 {
		fresh.Count = strconv.Itoa(totalCount)
		changes = append(changes, store.Change{Bucket: libBucket(x.l.Root.Site), ID: fresh.ID, Value: fresh})
	}
	err = s.Store.Batch(x.ctx, changes...)
	s.work.mu.Unlock()
	if err != nil {
		return err
	}
	if totalCount > 0 {
		s.libraryChanged(x.task.Job.ID, fresh, "upsert")
	}
	s.cinemaChanged(x.task.Job.ID, x.l.Root.Site, x.l.ID)
	return nil
}

func (x cinemaRun) local(f store.File, idx sidecarIndex) (c.NFO, *store.File, error) {
	var n c.NFO
	stem := strings.ToLower(c.Stem(f.Name))
	nfo := idx.files[stem+".nfo"]
	if nfo == nil && idx.videos == 1 && x.l.Kind != "personal" {
		nfo = idx.files["movie.nfo"]
	}
	poster := x.localPoster(f, idx)
	if nfo == nil {
		return n, poster, nil
	}
	data, e := x.read(*nfo, 2<<20)
	if e != nil {
		return n, poster, e
	}
	n, e = c.Decode(data)
	return n, poster, e
}
func (x cinemaRun) mergeMatch(v *c.Record, m c.Match, overwrite bool) {
	cfg := c.ProviderConfig{TmdbAPIKey: x.cfg.TmdbKey, TmdbAPIBase: x.cfg.TmdbBase}
	n := c.DetailWith(x.ctx, cfg, m, x.cfg.Language)
	if v.External == nil {
		v.External = map[string]string{}
	}
	v.Merge(n, nil, overwrite)
	if m.Image != "" && (v.Image == "" || overwrite) && !slices.Contains(v.Locked, "posterId") {
		v.Image = m.Image
	}
}

func (x cinemaRun) online(v *c.Record, req c.Scrape, series bool) error {
	if x.l.Kind == "personal" || len(req.Providers) == 0 {
		return nil
	}
	for _, name := range req.Providers {
		query, year, external := v.Name, v.Year, v.External[name]
		if req.Match != nil {
			if req.Match.Provider != name {
				continue
			}
			query, year, external = req.Match.Title, req.Match.Year, req.Match.External
		}
		pcfg := c.ProviderConfig{TmdbAPIKey: x.cfg.TmdbKey, TmdbAPIBase: x.cfg.TmdbBase}
		candidates, e := c.SearchWith(x.ctx, pcfg, []string{name}, query, year, external)
		if e != nil {
			continue
		}
		m, _ := c.Pick(candidates, series, false)
		if m == nil {
			continue
		}
		x.mergeMatch(v, *m, req.Overwrite || len(v.External) == 0)
		return x.ctx.Err()
	}
	if req.Match != nil || x.task.Job.Kind == "cinema.scrape" {
		return c.ErrUnavailable
	}
	return x.ctx.Err()
}
func (x *cinemaRun) catalog(videos []store.File, req c.Scrape, full bool) error {
	ctx := x.ctx
	l := x.l
	s := x.s
	peers, err := x.directories(videos, false)
	if err != nil {
		return err
	}
	prior, err := store.All[c.Record](ctx, s.Store, titles(l))
	if err != nil {
		return err
	}
	old := map[string]c.Record{}
	ids := map[string]string{}
	for _, v := range prior {
		old[v.ID] = v
		for _, id := range v.Files {
			ids[id] = v.ID
		}
	}
	groups := map[string]string{}
	pending := map[string]*c.Record{}
	dirty := map[string]*c.Record{}
	art := map[string]sidecarIndex{}
	lastFlush := time.Now()
	flushDirty := func() error {
		if len(dirty) == 0 {
			return nil
		}
		s.work.mu.Lock()
		fresh, e := s.library(ctx, l.ID)
		if e != nil {
			s.work.mu.Unlock()
			return e
		}
		if fresh.Rev != l.Rev {
			s.work.mu.Unlock()
			return stalePlan
		}
		changes := make([]store.Change, 0, len(dirty)+1)
		for id, v := range dirty {
			if before, existed := old[id]; existed {
				var current c.Record
				if e = s.Store.Load(ctx, titles(l), id, &current); e != nil || current.Rev != before.Rev {
					s.work.mu.Unlock()
					return jobs.Conflict
				}
				if v.Rev == before.Rev {
					v.Rev = photos.Next(v.Rev)
				}
			}
			sort.SliceStable(v.Episodes, func(i, j int) bool {
				a, b := v.Episodes[i], v.Episodes[j]
				if a.Season != b.Season {
					return a.Season < b.Season
				}
				return a.Number < b.Number
			})
			changes = append(changes, store.Change{Bucket: titles(l), ID: id, Value: v})
			old[id] = *v
		}
		fresh.Count = strconv.Itoa(len(old))
		changes = append(changes, store.Change{Bucket: libBucket(l.Root.Site), ID: fresh.ID, Value: fresh})
		e = s.Store.Batch(ctx, changes...)
		s.work.mu.Unlock()
		if e != nil {
			return e
		}
		s.libraryChanged(x.task.Job.ID, fresh, "upsert")
		s.cinemaChanged(x.task.Job.ID, l.Root.Site, l.ID)
		clear(dirty)
		lastFlush = time.Now()
		return nil
	}
	for i, f := range videos {
		if !inScope(l, f) {
			return os.ErrPermission
		}
		parsed := c.Parse(f.Name)
		dir := path.Dir(f.Path)
		if _, ok := art[dir]; !ok {
			art[dir] = x.companions(peers[dir])
		}
		n, poster, e := x.local(f, art[dir])
		if e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e = x.report("nfo", int64(i), int64(len(videos)), "items", &jobs.Result{ID: f.ID, Label: f.Name, Outcome: "skipped", Problem: &jobs.Problem{Code: "invalid_nfo", Message: "旁车不可读，保留已有资料"}}); e != nil {
				return e
			}
		}
		if n.Number > 0 {
			parsed.Season = n.Season
			parsed.Number = n.Number
		}
		series := parsed.Number > 0 && l.Kind != "personal"
		id := ids[f.ID]
		if id == "" {
			id = l.ID + "." + f.ID
		}
		if series && full {
			group := strings.ToLower(parsed.Name) + "\x00" + strconv.Itoa(parsed.Year)
			if n.Show != "" {
				group = strings.ToLower(n.Show)
			}
			if groups[group] == "" {
				groups[group] = id
			}
			id = groups[group]
		}
		v := pending[id]
		first := v == nil
		if first {
			saved, ok := old[id]
			if !ok {
				saved.Title = c.Title{ID: id, Library: l.ID, Name: parsed.Name, Year: parsed.Year, Genres: []string{}, External: map[string]string{}, Locked: []string{}}
				if l.Kind == "personal" {
					saved.Name = c.Stem(f.Name)
					saved.Year = 0
				}
			}
			if full {
				saved.Files = []string{}
				saved.Episodes = []c.Episode{}
			}
			saved.Rev = photos.Next(saved.Rev)
			v = &saved
			pending[id] = v
			v.Merge(n, poster, !ok || req.Overwrite || full || x.plans[f.ID].Basis == "nfo")
			if hint, planned := x.plans[f.ID]; planned {
				if hint.Match != nil {
					x.mergeMatch(v, *hint.Match, true)
				} else if hint.Lookup != "" && hint.Lookup != "invalid_nfo" {
					if err = x.report("match", int64(i), int64(len(videos)), "items", &jobs.Result{ID: f.ID, Label: f.Name, Outcome: "skipped", Problem: &jobs.Problem{Code: hint.Lookup, Message: "无确定的在线匹配，保留已有资料"}}); err != nil {
						return err
					}
				}
			} else if req.Match != nil || n.Title == "" && n.Show == "" || req.Overwrite {
				if err = x.online(v, req, series || l.Kind == "series"); err != nil {
					return err
				}
			}
		} else if v.Poster == nil && poster != nil {
			v.Merge(c.NFO{}, poster, false)
		}
		if !slices.Contains(v.Files, f.ID) {
			v.Files = append(v.Files, f.ID)
		}
		if series {
			name := n.Title
			if name == "" {
				name = c.Stem(f.Name)
			}
			ep := c.Episode{ID: f.ID, File: f.ID, Title: name, Season: parsed.Season, Number: parsed.Number}
			j := slices.IndexFunc(v.Episodes, func(e c.Episode) bool { return e.File == f.ID })
			if j < 0 {
				v.Episodes = append(v.Episodes, ep)
			} else {
				v.Episodes[j] = ep
			}
		}
		dirty[id] = v
		if len(dirty) >= 16 || time.Since(lastFlush) >= streamFlushEvery {
			if err = flushDirty(); err != nil {
				return err
			}
		}
		if err = x.report("catalog", int64(i+1), int64(len(videos)), "items", nil); err != nil {
			return err
		}
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	fresh, err := s.library(ctx, l.ID)
	if err != nil {
		return err
	}
	if fresh.Rev != l.Rev {
		return stalePlan
	}
	changes := []store.Change{}
	for id, before := range old {
		if !full && pending[id] == nil {
			continue
		}
		var current c.Record
		if err = s.Store.Load(ctx, titles(l), id, &current); err != nil || current.Rev != before.Rev {
			return jobs.Conflict
		}
		if pending[id] == nil {
			changes = append(changes, store.Change{Bucket: titles(l), ID: id})
		}
	}
	count := len(old)
	if full {
		count = len(pending)
	}
	for id, v := range pending {
		if _, ok := old[id]; !ok && !full {
			count++
		}
		sort.SliceStable(v.Episodes, func(i, j int) bool {
			a, b := v.Episodes[i], v.Episodes[j]
			if a.Season != b.Season {
				return a.Season < b.Season
			}
			return a.Number < b.Number
		})
		changes = append(changes, store.Change{Bucket: titles(l), ID: id, Value: v})
	}
	if full || strconv.Itoa(count) != l.Count {
		if full {
			now := time.Now().UTC()
			l.Last = &now
		}
		l.Count = strconv.Itoa(count)
		l.Rev = photos.Next(l.Rev)
		changes = append(changes, store.Change{Bucket: libBucket(l.Root.Site), ID: l.ID, Value: l})
	}
	if err = s.Store.Batch(ctx, changes...); err != nil {
		return err
	}
	if fresh.Rev != l.Rev {
		s.libraryChanged(x.task.Job.ID, l, "upsert")
	}
	x.l = l
	s.cinemaChanged(x.task.Job.ID, l.Root.Site, l.ID)
	return nil
}
