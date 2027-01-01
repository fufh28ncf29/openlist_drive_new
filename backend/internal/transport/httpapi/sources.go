package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	b "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

type sourceImport struct {
	Content json.RawMessage `json:"content,omitempty"`
	Source  transfer.Local  `json:"source"`
	Replace bool            `json:"replace"`
}
type subscribe struct {
	Key     string `json:"key"`
	Library string `json:"libraryId"`
}
type sourceTask struct {
	ID, Rev    string
	Request    subscribe
	LibraryRev string
}

func (s *server) sourceRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	if len(p) == 1 {
		items, e := store.All[b.Source](ctx, s.Store, "book-sources")
		if e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, items)
		return
	}
	if p[1] == "preview" {
		var in struct {
			Content json.RawMessage `json:"content"`
		}
		if _, ok := decodeBody(w, r, &in); !ok {
			return
		}
		sources, err := b.Import(in.Content)
		if err != nil {
			workError(w, os.ErrInvalid)
			return
		}
		prior, err := store.All[b.Source](ctx, s.Store, "book-sources")
		if err != nil {
			workError(w, err)
			return
		}
		known := map[string]bool{}
		for _, src := range prior {
			known[src.Base] = true
		}
		rows := make([]map[string]any, 0, len(sources))
		for _, src := range sources {
			rows = append(rows, map[string]any{
				"name": src.Name, "baseUrl": src.Base, "enabled": src.Enabled,
				"unsupported": src.Unsupported, "duplicate": known[src.Base],
			})
			known[src.Base] = true
		}
		w.send(200, "data", rows)
		return
	}
	if p[1] == "import" {
		var in sourceImport
		raw, ok := decodeBody(w, r, &in)
		if !ok {
			return
		}
		if len(in.Content) > 0 {
			if in.Source != (transfer.Local{}) {
				workError(w, os.ErrInvalid)
				return
			}
			if _, err := b.Import(in.Content); err != nil {
				workError(w, os.ErrInvalid)
				return
			}
		} else {
			if !transfer.ValidLocal(in.Source) || in.Source.Relative == "." {
				workError(w, os.ErrInvalid)
				return
			}
			if _, ok := s.work.roots[in.Source.Root]; !ok {
				workError(w, os.ErrPermission)
				return
			}
		}
		j, e := s.work.engine.Apply(key, raw, func() (jobs.Task, string, error) { return jobs.Create("source.import", "", in, nil) })
		if e != nil {
			workError(w, e)
			return
		}
		w.send(202, "data", j)
		return
	}
	var src b.Source
	if len(p) == 2 {
		s.work.mu.Lock()
		defer s.work.mu.Unlock()
	}
	if e := s.Store.Load(ctx, "book-sources", p[1], &src); e != nil {
		workError(w, e)
		return
	}
	if len(p) == 2 {
		if !precondition(w, r, src.Rev) {
			return
		}
		src.Rev = photos.Next(src.Rev)
		var data any
		op := "delete"
		if r.Method == "PUT" {
			var in b.SourceInput
			if _, ok := decodeBody(w, r, &in); !ok {
				return
			}
			src.SourceInput = in
			src.Unsupported = []string{}
			src.Validate()
			if len(src.Unsupported) != 0 {
				workError(w, os.ErrInvalid)
				return
			}
			data = src
			op = "upsert"
		}
		if e := s.Store.Batch(ctx, save("book-sources", src.ID, data)); e != nil {
			workError(w, e)
			return
		}
		s.publishChange("bookSource.changed", w.id, "", src.ID, src.Rev, op)
		if data == nil {
			data = map[string]bool{"ok": true}
		}
		w.send(200, "data", data)
		return
	}
	switch p[2] {
	case "test":
		available := src.Check(ctx)
		w.send(200, "data", map[string]any{"available": available, "unsupported": src.Unsupported})
	case "search":
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q == "" || len(q) > 256 || !src.Enabled {
			workError(w, os.ErrInvalid)
			return
		}
		links, e := src.Search(ctx, q)
		if e != nil {
			w.fail(502, "upstream_failed")
			return
		}
		out := []b.Result{}
		changes := []store.Change{}
		for _, v := range links {
			out = append(out, v.Result)
			changes = append(changes, save("source-links:"+src.ID, v.Key, v))
		}
		if e = s.Store.Batch(ctx, changes...); e != nil {
			workError(w, e)
			return
		}
		pageOf(w, r, out)
	case "sample":
		var in struct {
			Key string `json:"key"`
		}
		if _, ok := decodeBody(w, r, &in); !ok {
			return
		}
		if !src.Enabled || in.Key == "" {
			workError(w, os.ErrInvalid)
			return
		}
		var link b.Link
		if err := s.Store.Load(ctx, "source-links:"+src.ID, in.Key, &link); err != nil {
			workError(w, err)
			return
		}
		if link.Rev != src.Rev {
			workError(w, store.ErrRevision)
			return
		}
		parts, err := src.Chapters(ctx, link)
		if err != nil || len(parts) == 0 {
			w.fail(502, "upstream_failed")
			return
		}
		text, err := src.Content(ctx, parts[0].URL, parts[0].Title)
		if err != nil {
			w.fail(502, "upstream_failed")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.send(200, "data", sampleChapter(parts, text))
	case "subscribe":
		var in subscribe
		raw, ok := decodeBody(w, r, &in)
		if !ok {
			return
		}
		l, e := s.library(ctx, in.Library)
		if e != nil {
			workError(w, e)
			return
		}
		if !src.Enabled || l.Kind != "books" || in.Key == "" {
			workError(w, os.ErrInvalid)
			return
		}
		site := l.Root.Site
		owners, e := s.owners(ctx, []string{site})
		if e != nil {
			workError(w, e)
			return
		}
		j, e := s.work.engine.Apply(key+owners[site], raw, func() (jobs.Task, string, error) {
			return jobs.Create("source.subscribe", site, sourceTask{src.ID, src.Rev, in, l.Rev}, owners)
		})
		if e != nil {
			workError(w, e)
			return
		}
		w.send(202, "data", j)
	}
}
func sampleChapter(parts []b.Part, text string) map[string]any {
	chars := []rune(text)
	return map[string]any{
		"chapter": parts[0].Title, "latest": parts[len(parts)-1].Title,
		"count": len(parts), "excerpt": string(chars[:min(1800, len(chars))]),
	}
}

func (s *server) executeSource(ctx context.Context, env transfer.Env, t jobs.Task, report jobs.Report) error {
	if t.Job.Kind == "source.import" {
		var in sourceImport
		if json.Unmarshal(t.Input, &in) != nil {
			return os.ErrInvalid
		}
		raw := []byte(in.Content)
		if len(raw) == 0 {
			file, size, e := env.Read(ctx, transfer.Target{Local: &in.Source})
			if e != nil {
				return e
			}
			defer file.Close()
			if size > 4<<20 {
				return os.ErrInvalid
			}
			raw, e = io.ReadAll(io.LimitReader(file, 4<<20))
			if e != nil {
				return e
			}
		}
		sources, e := b.Import(raw)
		if e != nil {
			return e
		}
		s.work.mu.Lock()
		defer s.work.mu.Unlock()
		prior, e := store.All[b.Source](ctx, s.Store, "book-sources")
		if e != nil {
			return e
		}
		byBase := map[string]b.Source{}
		for _, old := range prior {
			byBase[old.Base] = old
		}
		var changes []store.Change
		var saved []b.Source
		for i, src := range sources {
			src.ID = events.ID()
			src.Rev = "1"
			result := jobs.Result{ID: src.ID, Label: src.Name, Outcome: "ok"}
			old, present := byBase[src.Base]
			if present && !in.Replace {
				result.Outcome = "skipped"
			} else {
				if present {
					src.ID = old.ID
					src.Rev = photos.Next(old.Rev)
					result.ID = src.ID
				}
				if len(src.Unsupported) > 0 {
					result.Problem = &jobs.Problem{Code: "unsupported_rules", Message: strings.Join(src.Unsupported, ", ")}
					result.Outcome = "skipped"
				}
				changes = append(changes, save("book-sources", src.ID, src))
				byBase[src.Base] = src
				saved = append(saved, src)
			}
			if e = report("import", int64(i+1), int64(len(sources)), "items", &result); e != nil {
				return e
			}
		}
		if e = s.Store.Batch(ctx, changes...); e != nil {
			return e
		}
		for _, src := range saved {
			s.publishChange("bookSource.changed", t.Job.ID, "", src.ID, src.Rev, "upsert")
		}
		return nil
	}
	var in sourceTask
	if json.Unmarshal(t.Input, &in) != nil {
		return os.ErrInvalid
	}
	var src b.Source
	var link b.Link
	if e := s.Store.Load(ctx, "book-sources", in.ID, &src); e != nil {
		return e
	}
	if e := s.Store.Load(ctx, "source-links:"+src.ID, in.Request.Key, &link); e != nil {
		return e
	}
	if !src.Enabled || src.Rev != link.Rev || src.Rev != in.Rev {
		return jobs.Conflict
	}
	parts, e := src.Chapters(ctx, link)
	if e != nil {
		return e
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	if e = s.Store.Load(ctx, "book-sources", in.ID, &src); e != nil || src.Rev != in.Rev {
		return jobs.Conflict
	}
	l, e := s.library(ctx, in.Request.Library)
	if e != nil {
		return e
	}
	if l.Root.Site != t.Job.Site || l.Kind != "books" || l.Rev != in.LibraryRev {
		return jobs.Conflict
	}
	id := l.ID + "." + link.Key
	bucket := subscriptionBucket(l)
	var previous b.Record
	loadErr := s.Store.Load(ctx, bucket, id, &previous)
	switch {
	case errors.Is(loadErr, sql.ErrNoRows):
		n, _ := strconv.Atoi(l.Count)
		l.Count = strconv.Itoa(n + 1)
	case loadErr != nil:
		return loadErr
	default:
		if !includesChapters(previous.Parts, parts) {
			return jobs.Conflict
		}
	}
	v := b.Record{Book: b.Book{ID: id, Title: link.Title, Author: link.Author, Source: src.ID, Format: "online", Rev: photos.Next(previous.Rev)}, Parts: parts, Library: l.ID, Key: link.Key, SourceRev: src.Rev}
	l.Rev = photos.Next(l.Rev)
	if e = s.Store.Batch(ctx, save(bucket, id, v), save(libBucket(l.Root.Site), l.ID, l)); e != nil {
		return e
	}
	s.libraryChanged(t.Job.ID, l, "upsert")
	s.publishChange("books.changed", t.Job.ID, l.Root.Site, v.ID, v.Rev, "upsert")
	return nil
}

// A failed, truncated or redirected catalogue must not orphan saved positions.
func includesChapters(prior, next []b.Part) bool {
	seen := make(map[string]bool, len(next))
	for _, part := range next {
		if seen[part.ID] {
			return false
		}
		seen[part.ID] = true
	}
	for _, part := range prior {
		if !seen[part.ID] {
			return false
		}
	}
	return true
}
