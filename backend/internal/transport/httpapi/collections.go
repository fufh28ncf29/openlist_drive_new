package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	b "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	m "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/music"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

func collectionMethods(p []string) string {
	for _, v := range p {
		if v == "" {
			return ""
		}
	}
	switch strings.Join(p, "/") {
	case "music/tracks", "music/queue", "books", "book-sources":
		return "GET"
	case "music/playlists":
		return "GET, POST"
	case "music/queue/actions", "music/queue/events", "book-sources/import", "book-sources/preview":
		return "POST"
	}
	if len(p) < 2 {
		return ""
	}
	switch p[0] {
	case "music":
		if len(p) == 3 && p[1] == "playlists" {
			return "GET, PUT, DELETE"
		}
		if len(p) == 4 && p[1] == "tracks" && p[3] == "lyrics" {
			return "GET, PUT"
		}
	case "books":
		if len(p) == 2 {
			return "GET"
		}
		if len(p) == 3 {
			switch p[2] {
			case "progress":
				return "GET, PUT"
			case "chapters":
				return "GET"
			case "highlights":
				return "GET, POST"
			}
		}
		if len(p) == 4 {
			switch p[2] {
			case "chapters":
				return "GET"
			case "highlights":
				return "PUT, DELETE"
			}
		}
	case "book-sources":
		if len(p) == 2 {
			return "PUT, DELETE"
		}
		if len(p) == 3 {
			switch p[2] {
			case "test", "subscribe", "sample":
				return "POST"
			case "search":
				return "GET"
			}
		}
	}
	return ""
}
func decodeBody(w response, r *http.Request, v any) ([]byte, bool) {
	raw, ok := read(w, r)
	if !ok {
		return nil, false
	}
	if wire.Object(raw, v) != nil {
		workError(w, os.ErrInvalid)
		return nil, false
	}
	return raw, true
}
func save(bucket, id string, v any) store.Change {
	return store.Change{Bucket: bucket, ID: id, Value: v}
}
func (s *server) publishChange(kind, req, site, id, rev, op string) {
	data := map[string]string{"id": id, "rev": rev, "op": op}
	if site != "" {
		data["siteId"] = site
	}
	_ = s.Bus.Publish(kind, req, data)
}
func (s *server) collectionRequest(w response, r *http.Request, p []string, key string) {
	if r.Method != "GET" && r.URL.RawQuery != "" {
		w.fail(400, "invalid_request")
		return
	}
	switch p[0] {
	case "music":
		s.musicRequest(w, r, p, key)
	case "books":
		s.bookRequest(w, r, p, key)
	case "book-sources":
		s.sourceRequest(w, r, p, key)
	}
}
func mediaBucket(site, name string) string { return "data:" + site + ":" + name }

type collectionItem struct {
	File, Rev string
	Track     *m.Track
	Book      *b.Record
}

func collectionBucket(l photos.Library) string { return mediaBucket(l.Root.Site, "items:"+l.ID) }
func (s *server) fileBytes(ctx context.Context, f store.File, limit int64, prefix bool) ([]byte, error) {
	_, session, e := s.lookup(ctx, f.Site)
	if e != nil {
		return nil, e
	}
	if session == nil {
		return nil, jobs.Offline
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	span := ""
	if prefix && limit > 0 {
		span = fmt.Sprintf("bytes=0-%d", limit-1)
	}
	res, e := session.client.Stream(ctx, f.Path, span)
	if span != "" && errors.Is(e, openlist.ErrRange) {
		res, e = session.client.Stream(ctx, f.Path, "")
	}
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if !prefix && res.ContentLength > limit {
		return nil, os.ErrInvalid
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) > limit {
		if !prefix {
			return nil, os.ErrInvalid
		}
		raw = raw[:limit]
	}
	return raw, nil
}
func (s *server) attachTrackPeers(ctx context.Context, track *m.Track, f store.File, folders, peers map[string]string) {
	track.Folder = folders[path.Dir(f.Path)]
	if track.Folder == "" {
		if folder, e := s.Store.ByPath(ctx, f.Site, path.Dir(f.Path)); e == nil {
			track.Folder = folder.ID
		}
	}
	track.FolderID, track.Dir, track.Revision = track.Folder, path.Dir(f.Path), f.Rev
	stem := strings.ToLower(strings.TrimSuffix(f.Path, path.Ext(f.Path)))
	track.Sibling = peers[stem+".lrc"]
	track.Cover = nil
	for _, name := range []string{
		stem + ".jpg",
		stem + ".png",
		stem + ".jpeg",
		stem + ".webp",
		path.Join(strings.ToLower(path.Dir(f.Path)), "cover.jpeg"),
		path.Join(strings.ToLower(path.Dir(f.Path)), "folder.png"),
		path.Join(strings.ToLower(path.Dir(f.Path)), "front.jpg"),
		path.Join(strings.ToLower(path.Dir(f.Path)), "cover.webp"),
		path.Join(strings.ToLower(path.Dir(f.Path)), "cover.jpg"),
		path.Join(strings.ToLower(path.Dir(f.Path)), "cover.png"),
		path.Join(strings.ToLower(path.Dir(f.Path)), "folder.jpg"),
	} {
		if id := peers[name]; id != "" {
			track.Cover = &id
			break
		}
	}
	var info media.Metadata
	if s.Store.Load(ctx, "probe", f.ID+":"+f.Rev, &info) == nil && info.Duration > 0 {
		track.Duration = &info.Duration
	}
}
func (s *server) flushCollectionStream(ctx context.Context, l photos.Library, jobID string, changes []store.Change, totalCount int) error {
	if len(changes) == 0 {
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
		return jobs.Conflict
	}
	batch := make([]store.Change, len(changes), len(changes)+1)
	copy(batch, changes)
	if totalCount > 0 {
		fresh.Count = strconv.Itoa(totalCount)
		batch = append(batch, save(libBucket(l.Root.Site), fresh.ID, fresh))
	}
	e = s.Store.Batch(ctx, batch...)
	s.work.mu.Unlock()
	if e != nil {
		return e
	}
	if totalCount > 0 {
		s.libraryChanged(jobID, fresh, "upsert")
	}
	if l.Kind == "books" {
		s.publishChange("books.changed", jobID, l.Root.Site, l.ID, fresh.Rev, "upsert")
	} else {
		_ = s.Bus.Publish("media.changed", jobID, map[string]string{"siteId": l.Root.Site, "libraryId": l.ID})
	}
	return nil
}
func (s *server) collectionScan(ctx context.Context, env transfer.Env, t jobs.Task, report jobs.Report) error {
	var in struct {
		Library, Rev string
		Payload      libraryScan
	}
	if err := json.Unmarshal(t.Input, &in); err != nil {
		return err
	}
	l, err := s.library(ctx, in.Library)
	if err != nil {
		return err
	}
	if l.Rev != in.Rev || l.Root.Site != t.Job.Site || l.Kind != "music" && l.Kind != "books" {
		return jobs.Conflict
	}
	bucket := collectionBucket(l)
	existing, err := store.All[collectionItem](ctx, s.Store, bucket)
	if err != nil {
		return err
	}
	initialEmpty := len(existing) == 0
	prev := map[string]collectionItem{}
	for _, v := range existing {
		prev[v.File] = v
	}
	var files []store.File
	peers := map[string]string{}
	folders := map[string]string{}
	var walkChanges []store.Change
	streamedCount := 0
	lastFlush := time.Now()
	err = s.walkLibraryDirs(ctx, env, l, t.Job.ID, report, func(_ string, dirFiles []store.File) error {
		var dirMedia []store.File
		for _, f := range dirFiles {
			if f.Kind == "folder" {
				folders[f.Path] = f.ID
				continue
			}
			peers[strings.ToLower(f.Path)] = f.ID
			if l.Kind == "music" && f.Kind == "audio" || l.Kind == "books" && b.Supported(f.Name) {
				files = append(files, f)
				dirMedia = append(dirMedia, f)
			}
		}
		if !initialEmpty || len(dirMedia) == 0 {
			return nil
		}
		for _, f := range dirMedia {
			item := collectionItem{File: f.ID, Rev: f.Rev}
			if l.Kind == "music" {
				song := m.Inspect(f.Name, f.ID, nil)
				s.attachTrackPeers(ctx, &song, f, folders, peers)
				item.Track = &song
			} else {
				ext := strings.ToLower(path.Ext(f.Name))
				rec := b.Record{
					Book: b.Book{
						ID:     f.ID,
						File:   f.ID,
						Rev:    f.Rev,
						Title:  strings.TrimSuffix(f.Name, path.Ext(f.Name)),
						Format: strings.TrimPrefix(ext, "."),
					},
					Library: l.ID,
				}
				item.Book = &rec
			}
			walkChanges = append(walkChanges, save(bucket, f.ID, item))
		}
		if streamedCount == 0 || len(walkChanges) >= 24 || time.Since(lastFlush) >= streamFlushEvery {
			streamedCount += len(walkChanges)
			if e := s.flushCollectionStream(ctx, l, t.Job.ID, walkChanges, streamedCount); e != nil {
				return e
			}
			walkChanges = walkChanges[:0]
			lastFlush = time.Now()
		}
		return nil
	})
	if err != nil {
		return err
	}
	if initialEmpty && len(walkChanges) > 0 {
		streamedCount += len(walkChanges)
		if err = s.flushCollectionStream(ctx, l, t.Job.ID, walkChanges, streamedCount); err != nil {
			return err
		}
		walkChanges = nil
		lastFlush = time.Now()
	}

	items := make([]collectionItem, len(files))
	var toRead []int
	var reusedChanges []store.Change
	for i, f := range files {
		item, ok := prev[f.ID]
		delete(prev, f.ID)
		reuse := ok && item.Rev == f.Rev && in.Payload.Mode == "incremental" && !in.Payload.Refresh
		item.Rev = f.Rev
		item.File = f.ID
		if l.Kind == "music" {
			if reuse && item.Track != nil {
				s.attachTrackPeers(ctx, item.Track, f, folders, peers)
				items[i] = item
				reusedChanges = append(reusedChanges, save(bucket, f.ID, item))
			} else {
				items[i] = item
				toRead = append(toRead, i)
			}
		} else {
			ext := strings.ToLower(path.Ext(f.Name))
			if reuse && item.Book != nil {
				items[i] = item
				reusedChanges = append(reusedChanges, save(bucket, f.ID, item))
			} else if ext == ".epub" {
				items[i] = item
				toRead = append(toRead, i)
			} else {
				rec := b.Record{Book: b.Book{ID: f.ID, File: f.ID, Rev: f.Rev, Title: strings.TrimSuffix(f.Name, path.Ext(f.Name)), Format: strings.TrimPrefix(ext, ".")}, Library: l.ID}
				item.Book = &rec
				items[i] = item
				reusedChanges = append(reusedChanges, save(bucket, f.ID, item))
			}
		}
	}

	if len(reusedChanges) > 0 && len(toRead) > 0 {
		if err = s.flushCollectionStream(ctx, l, t.Job.ID, reusedChanges, len(files)); err != nil {
			return err
		}
		reusedChanges = nil
		lastFlush = time.Now()
	}

	changes := reusedChanges
	doneCount := int64(len(files) - len(toRead))
	totalCount := int64(len(files))
	if len(toRead) > 0 {
		type readResult struct {
			idx     int
			track   *m.Track
			book    *b.Record
			skipped bool
			err     error
		}
		workCtx, cancelWork := context.WithCancel(ctx)
		defer cancelWork()
		jobsCh := make(chan int, scanWorkers*2)
		resCh := make(chan readResult, scanWorkers*2)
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
					f := files[idx]
					var r readResult
					r.idx = idx
					if l.Kind == "music" {
						raw, e := s.fileBytes(workCtx, f, 512<<10, true)
						if e != nil {
							if workCtx.Err() != nil || errors.Is(e, jobs.Offline) {
								r.err = e
							} else {
								song := m.Inspect(f.Name, f.ID, nil)
								r.track = &song
								r.skipped = true
							}
						} else {
							song := m.Inspect(f.Name, f.ID, raw)
							r.track = &song
						}
					} else {
						ext := strings.ToLower(path.Ext(f.Name))
						rec := b.Record{Book: b.Book{ID: f.ID, File: f.ID, Rev: f.Rev, Title: strings.TrimSuffix(f.Name, path.Ext(f.Name)), Format: strings.TrimPrefix(ext, ".")}, Library: l.ID}
						raw, e := s.fileBytes(workCtx, f, 32<<20, false)
						if e == nil {
							meta, _, e := b.EPUB(raw)
							if e == nil {
								if meta.Title != "" {
									rec.Title = meta.Title
								}
								rec.Author = meta.Author
							}
						} else if workCtx.Err() != nil || errors.Is(e, jobs.Offline) {
							r.err = e
						}
						r.book = &rec
					}
					select {
					case resCh <- r:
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

		for r := range resCh {
			doneCount++
			f := files[r.idx]
			if r.err != nil {
				cancelWork()
				for range resCh {
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return r.err
			}
			item := items[r.idx]
			if l.Kind == "music" {
				s.attachTrackPeers(ctx, r.track, f, folders, peers)
				item.Track = r.track
			} else {
				item.Book = r.book
			}
			items[r.idx] = item
			changes = append(changes, save(bucket, f.ID, item))
			var result *jobs.Result
			if r.skipped {
				result = &jobs.Result{
					ID:      f.ID,
					Label:   f.Name,
					Outcome: "skipped",
					Problem: &jobs.Problem{Code: "tag_read_failed", Message: "标签读取失败，已按文件名入库"},
				}
			}
			if len(changes) >= 24 || time.Since(lastFlush) >= streamFlushEvery {
				if e := s.flushCollectionStream(ctx, l, t.Job.ID, changes, len(files)); e != nil {
					cancelWork()
					for range resCh {
					}
					return e
				}
				changes = changes[:0]
				lastFlush = time.Now()
			}
			if e := report("metadata", doneCount, totalCount, "items", result); e != nil {
				cancelWork()
				for range resCh {
				}
				return e
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	} else if len(files) > 0 {
		if err = report("metadata", totalCount, totalCount, "items", nil); err != nil {
			return err
		}
	}

	for id := range prev {
		changes = append(changes, save(bucket, id, nil))
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	fresh, e := s.library(ctx, l.ID)
	if e != nil {
		return e
	}
	if fresh.Rev != l.Rev {
		return jobs.Conflict
	}
	count := len(files)
	if l.Kind == "books" {
		subs, e := store.All[b.Record](ctx, s.Store, subscriptionBucket(l))
		if e != nil {
			return e
		}
		count += len(subs)
	}
	now := time.Now().UTC()
	l.Rev = photos.Next(l.Rev)
	l.Last = &now
	l.Count = strconv.Itoa(count)
	if e = s.Store.Batch(ctx, append(changes, save(libBucket(l.Root.Site), l.ID, l))...); e != nil {
		return e
	}
	s.libraryChanged(t.Job.ID, l, "upsert")
	if l.Kind == "books" {
		s.publishChange("books.changed", t.Job.ID, l.Root.Site, l.ID, l.Rev, "upsert")
	} else {
		_ = s.Bus.Publish("media.changed", t.Job.ID, map[string]string{"siteId": l.Root.Site, "libraryId": l.ID})
	}
	return nil
}
func (s *server) item(ctx context.Context, id, kind string) (collectionItem, store.File, error) {
	var v collectionItem
	f, e := s.Store.File(ctx, id)
	if e != nil {
		return v, f, e
	}
	if _, e = s.owners(ctx, []string{f.Site}); e != nil {
		return v, f, e
	}
	libs, e := store.All[photos.Library](ctx, s.Store, libBucket(f.Site))
	if e != nil {
		return v, f, e
	}
	for _, l := range libs {
		if l.Kind != kind {
			continue
		}
		if e = s.Store.Load(ctx, collectionBucket(l), id, &v); e == nil {
			if v.Rev != f.Rev {
				return v, f, store.ErrRevision
			}
			return v, f, nil
		} else if !errors.Is(e, sql.ErrNoRows) {
			return v, f, e
		}
	}
	return v, f, sql.ErrNoRows
}
