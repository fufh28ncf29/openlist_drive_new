package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/index"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

const (
	scanWorkers      = 2
	streamBatchSize  = 32
	streamFlushEvery = 450 * time.Millisecond
)

type libraryScan struct {
	Mode    string `json:"mode"`
	Refresh bool   `json:"refreshMetadata"`
}

func (s *server) flushPhotoStream(ctx context.Context, l photos.Library, jobID string, batch []photos.Asset, totalCount int) error {
	if len(batch) == 0 {
		return nil
	}
	s.work.mu.Lock()
	current, err := s.library(ctx, l.ID)
	if err != nil {
		s.work.mu.Unlock()
		return err
	}
	if current.Rev != l.Rev {
		s.work.mu.Unlock()
		return jobs.Conflict
	}
	changes := make([]store.Change, 0, len(batch)+1)
	for _, a := range batch {
		changes = append(changes, store.Change{Bucket: assets(l), ID: a.ID, Value: a})
	}
	if totalCount > 0 {
		current.Count = strconv.Itoa(totalCount)
		changes = append(changes, store.Change{Bucket: libBucket(l.Root.Site), ID: current.ID, Value: current})
	}
	err = s.Store.Batch(ctx, changes...)
	if err == nil {
		s.work.album.stage(l.ID, batch)
	}
	s.work.mu.Unlock()
	if err != nil {
		return err
	}
	if totalCount > 0 {
		s.libraryChanged(jobID, current, "upsert")
	}
	s.notifyPhotos(jobID, current)
	return nil
}

func (s *server) executePhotos(ctx context.Context, env transfer.Env, t jobs.Task, report jobs.Report) error {
	var in struct {
		Library, Rev string
		Payload      json.RawMessage
	}
	if err := json.Unmarshal(t.Input, &in); err != nil {
		return err
	}
	l, err := s.library(ctx, in.Library)
	if err != nil {
		return err
	}
	if l.Root.Site != t.Job.Site || l.Rev != in.Rev {
		return jobs.Conflict
	}
	if t.Job.Kind == "photos.metadata" {
		var req metadataRequest
		if err = json.Unmarshal(in.Payload, &req); err != nil {
			return err
		}
		return s.updatePhotos(ctx, env, l, req, t.Job.ID, report)
	}
	var scan libraryScan
	if err = json.Unmarshal(in.Payload, &scan); err != nil {
		return err
	}
	site := l.Root.Site
	c := env.Clients[site]
	initialExisting, err := store.All[photos.Asset](ctx, s.Store, assets(l))
	if err != nil {
		return err
	}
	initialEmpty := len(initialExisting) == 0
	streamNew := initialEmpty || scan.Mode == "incremental"
	oldMap := make(map[string]photos.Asset, len(initialExisting))
	for _, a := range initialExisting {
		oldMap[a.ID] = a
	}

	var items []photos.Source
	var unflushed []photos.Source
	streamedCount := len(initialExisting)
	streamed := make(map[string]string)
	lastFlush := time.Now()
	err = s.walkLibraryDirs(ctx, env, l, t.Job.ID, report, func(_ string, dirFiles []store.File) error {
		for _, f := range dirFiles {
			if f.Kind == "photo" || f.Kind == "video" {
				src := photos.Source{File: f}
				items = append(items, src)
				if _, exists := oldMap[l.ID+"."+f.ID]; streamNew && !exists {
					unflushed = append(unflushed, src)
				}
			}
		}
		// Never replace an existing asset during enumeration. Only a successful
		// full walk may remove rows or reconcile a cross-page Live Photo pair.
		if streamNew && len(unflushed) > 0 && (streamedCount == len(initialExisting) || len(unflushed) >= streamBatchSize || time.Since(lastFlush) >= streamFlushEvery) {
			paired := photos.Pair(l.ID, unflushed, nil)
			for _, a := range paired {
				streamed[a.ID] = a.Kind
			}
			streamedCount += len(paired)
			if e := s.flushPhotoStream(ctx, l, t.Job.ID, paired, streamedCount); e != nil {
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

	// Preload cached probe metadata and identify items needing upstream reads.
	var toRead []int
	for i := range items {
		a := &items[i]
		f := a.File
		if !scan.Refresh && scan.Mode == "incremental" {
			if prior, ok := oldMap[l.ID+"."+f.ID]; !ok || prior.FileRev == f.Rev {
				continue
			}
		}
		k := f.ID + ":" + f.Rev
		e := s.Store.Load(ctx, "probe", k, &a.Metadata)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if scan.Refresh || scan.Mode == "full" {
			toRead = append(toRead, i)
		}
	}

	// Publish discovered items immediately after enumeration succeeds so the UI
	// shows photos right away while EXIF/ffprobe reads continue in the background.
	if len(toRead) > 0 && (len(unflushed) > 0 || !initialEmpty) {
		preview := photos.Pair(l.ID, items, oldMap)
		if e := s.flushPhotoStream(ctx, l, t.Job.ID, preview, len(preview)); e != nil {
			return e
		}
		unflushed = nil
		lastFlush = time.Now()
	}

	// Run metadata reads concurrently with bounded workers outside SQLite transactions.
	pending := []store.Change{}
	if len(toRead) > 0 {
		type probeResult struct {
			idx  int
			meta media.Metadata
			err  error
		}
		workCtx, cancelWork := context.WithCancel(ctx)
		defer cancelWork()
		jobsCh := make(chan int, scanWorkers*2)
		resCh := make(chan probeResult, scanWorkers*2)
		workers := scanWorkers
		if len(toRead) < workers {
			workers = len(toRead)
		}
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobsCh {
					if workCtx.Err() != nil {
						return
					}
					f := items[idx].File
					m, e := photos.Read(workCtx, c, f)
					select {
					case resCh <- probeResult{idx: idx, meta: m, err: e}:
					case <-workCtx.Done():
						return
					}
				}
			}()
		}
		go func() {
			defer close(jobsCh)
			for _, idx := range toRead {
				select {
				case jobsCh <- idx:
				case <-workCtx.Done():
					return
				}
			}
		}()
		go func() {
			wg.Wait()
			close(resCh)
		}()

		doneCount := int64(len(items) - len(toRead))
		totalCount := int64(len(items))
		dirtyIdx := make([]int, 0, streamBatchSize)
		for res := range resCh {
			doneCount++
			a := &items[res.idx]
			f := a.File
			if res.err != nil {
				if ctx.Err() != nil || errors.Is(res.err, jobs.Offline) {
					cancelWork()
					for range resCh {
					}
					if ctx.Err() != nil {
						return ctx.Err()
					}
					return res.err
				}
				if e := report("metadata", doneCount, totalCount, "items", &jobs.Result{
					ID:      f.ID,
					Label:   f.Name,
					Outcome: "skipped",
					Problem: &jobs.Problem{Code: "metadata_read_failed", Message: "单文件元数据读取失败，已保留基础信息"},
				}); e != nil {
					cancelWork()
					for range resCh {
					}
					return e
				}
				continue
			}
			m := res.meta
			mergeProbe(&m, a.Metadata)
			a.Metadata = m
			pending = append(pending, store.Change{Bucket: "probe", ID: f.ID + ":" + f.Rev, Value: m})
			dirtyIdx = append(dirtyIdx, res.idx)
			if len(pending) >= streamBatchSize || len(dirtyIdx) >= streamBatchSize || time.Since(lastFlush) >= streamFlushEvery {
				if len(pending) > 0 {
					if e := s.Store.Batch(ctx, pending...); e != nil {
						cancelWork()
						for range resCh {
						}
						return e
					}
					pending = pending[:0]
				}
				if len(dirtyIdx) > 0 {
					updated := make([]photos.Source, 0, len(dirtyIdx))
					for _, idx := range dirtyIdx {
						updated = append(updated, items[idx])
					}
					batch := photos.Pair(l.ID, updated, oldMap)
					if e := s.flushPhotoStream(ctx, l, t.Job.ID, batch, 0); e != nil {
						cancelWork()
						for range resCh {
						}
						return e
					}
					dirtyIdx = dirtyIdx[:0]
				}
				lastFlush = time.Now()
			}
			if e := report("metadata", doneCount, totalCount, "items", nil); e != nil {
				cancelWork()
				for range resCh {
				}
				return e
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	} else if len(items) > 0 {
		if err = report("metadata", int64(len(items)), int64(len(items)), "items", nil); err != nil {
			return err
		}
	}

	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	current, err := s.library(ctx, l.ID)
	if err != nil {
		return err
	}
	if current.Rev != l.Rev {
		return jobs.Conflict
	}
	fast := !scan.Refresh && scan.Mode == "incremental"
	old := oldMap
	if !fast || !initialEmpty {
		existing, e := store.All[photos.Asset](ctx, s.Store, assets(l))
		if e != nil {
			return e
		}
		old = make(map[string]photos.Asset, len(existing))
		for _, a := range existing {
			old[a.ID] = a
		}
	}
	out := photos.Pair(l.ID, items, old)
	for _, a := range out {
		prev, found := old[a.ID]
		delete(old, a.ID)
		kind, published := streamed[a.ID]
		delete(streamed, a.ID)
		if fast && (published && kind == a.Kind || found && prev.FileRev == a.FileRev && prev.Kind == a.Kind && prev.Folder == a.Folder && prev.FileName == a.FileName && prev.Motion == nil && a.Motion == nil) {
			continue
		}
		if fast && found && prev.FileRev == a.FileRev && prev.Kind == a.Kind {
			a.Taken, a.Exif, a.Width, a.Height, a.Duration = prev.Taken, prev.Exif, prev.Width, prev.Height, prev.Duration
		}
		pending = append(pending, store.Change{Bucket: assets(l), ID: a.ID, Value: a})
	}
	for id := range old {
		delete(streamed, id)
		pending = append(pending, store.Change{Bucket: assets(l), ID: id})
	}
	for id := range streamed {
		pending = append(pending, store.Change{Bucket: assets(l), ID: id})
	}
	now := time.Now().UTC()
	l.Last = &now
	l.Count = strconv.Itoa(len(out))
	l.Rev = photos.Next(l.Rev)
	pending = append(pending, store.Change{Bucket: libBucket(site), ID: l.ID, Value: l})
	if err = s.Store.Batch(ctx, pending...); err != nil {
		return err
	}
	s.libraryChanged(t.Job.ID, l, "upsert")
	s.photosChanged(t.Job.ID, l)
	return nil
}
func (s *server) updatePhotos(ctx context.Context, env transfer.Env, l photos.Library, req metadataRequest, job string, report jobs.Report) error {
	ids := req.ids()
	if len(ids) == 0 {
		return os.ErrInvalid
	}
	fresh := map[string]media.Metadata{}
	var changes []store.Change
	if req.Mode == "exif" {
		for i, id := range ids {
			var a photos.Asset
			if err := s.Store.Load(ctx, assets(l), id, &a); err != nil {
				return err
			}
			f, err := s.Store.File(ctx, a.File)
			if err != nil {
				return err
			}
			if f.Site != l.Root.Site {
				return os.ErrPermission
			}
			m, err := photos.Read(ctx, env.Clients[f.Site], f)
			if err != nil {
				return err
			}
			var prev media.Metadata
			k := f.ID + ":" + f.Rev
			if e := s.Store.Load(ctx, "probe", k, &prev); e == nil {
				mergeProbe(&m, prev)
			}
			fresh[id] = m
			changes = append(changes, store.Change{Bucket: "probe", ID: k, Value: m})
			if err = report("metadata", int64(i+1), int64(len(ids)), "items", nil); err != nil {
				return err
			}
		}
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	current, err := s.library(ctx, l.ID)
	if err != nil {
		return err
	}
	if current.Rev != l.Rev {
		return jobs.Conflict
	}
	for _, id := range ids {
		var a photos.Asset
		if err = s.Store.Load(ctx, assets(l), id, &a); err != nil {
			return err
		}
		if req.Mode == "tags" {
			a.Tags = req.Entries[id]
		} else {
			m := fresh[id]
			a.Exif = &m.Exif
			if m.Width > 0 {
				a.Width, a.Height = m.Width, m.Height
			}
			if m.Duration > 0 {
				a.Duration = m.Duration
			}
			if v, e := time.Parse(time.RFC3339Nano, m.Taken); e == nil && !a.Corrected {
				a.Taken = v
			}
		}
		a.Rev = photos.Next(a.Rev)
		changes = append(changes, store.Change{Bucket: assets(l), ID: a.ID, Value: a})
	}
	if err = s.Store.Batch(ctx, changes...); err != nil {
		return err
	}
	s.photosChanged(job, l)
	return nil
}

func mergeProbe(m *media.Metadata, prev media.Metadata) {
	if prev.Tracks != nil {
		m.Tracks = prev.Tracks
	}
	if m.Width == 0 {
		m.Width, m.Height = prev.Width, prev.Height
	}
	if m.Duration == 0 {
		m.Duration = prev.Duration
	}
	if m.Identifier == "" {
		m.Identifier = prev.Identifier
	}
	if m.Taken == "" {
		m.Taken = prev.Taken
	}
}

func (s *server) walkLibrary(ctx context.Context, env transfer.Env, l photos.Library, id string, report jobs.Report, visit func(store.File)) error {
	return s.walkLibraryDirs(ctx, env, l, id, report, func(_ string, files []store.File) error {
		for _, f := range files {
			visit(f)
		}
		return nil
	})
}

func (s *server) walkLibraryDirs(ctx context.Context, env transfer.Env, l photos.Library, id string, report jobs.Report, onDir func(dir string, files []store.File) error) error {
	site := l.Root.Site
	c := env.Clients[site]
	dirs := []string{l.Root.Path}
	seen := map[string]bool{l.Root.Path: true}

	for i := 0; i < len(dirs); i++ {
		if len(dirs) > 100000 {
			return os.ErrInvalid
		}
		dir := dirs[i]
		v, session, err := s.lookup(ctx, site)
		if err != nil {
			return err
		}
		if session == nil || session.client != c {
			return jobs.Offline
		}
		catalog := index.Catalog{DB: s.Store, Bus: s.Bus}
		visited := map[string]bool{}
		visit := func(files []store.File) error {
			kept := make([]store.File, 0, len(files))
			for _, f := range files {
				if l.Skip(f) || visited[f.ID] {
					continue
				}
				visited[f.ID] = true
				if f.Kind == "folder" && l.Recursive && !seen[f.Path] {
					seen[f.Path] = true
					dirs = append(dirs, f.Path)
				}
				kept = append(kept, f)
			}
			if len(kept) != 0 && onDir != nil {
				return onDir(dir, kept)
			}
			return nil
		}
		err = catalog.ScanPages(ctx, v, c, dir, id, visit)
		if errors.Is(err, store.ErrRevision) {
			err = s.refresh(ctx, c, site, dir, id)
			if err == nil {
				var current []store.File
				current, err = s.members(ctx, site, dir)
				if err == nil {
					err = visit(current)
				}
			}
		}
		if err != nil {
			_ = report("enumerate", int64(i), int64(len(dirs)), "items", &jobs.Result{ID: id, Label: dir, Outcome: "failed"})
			return err
		}
		if err = report("enumerate", int64(i+1), int64(len(dirs)), "items", nil); err != nil {
			return err
		}
	}
	return nil
}
