package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"

	b "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

type shelfProgress struct {
	Chapter   string `json:"chapterId,omitempty"`
	Page      *int   `json:"page,omitempty"`
	Updated   string `json:"updatedAt"`
	Completed bool   `json:"completed"`
}

type shelfItem struct {
	b.Book
	Reading *shelfProgress `json:"reading,omitempty"`
	Latest  string         `json:"latestChapter,omitempty"`
	Count   int            `json:"chapterCount,omitempty"`
}

func subscriptionBucket(l photos.Library) string {
	return mediaBucket(l.Root.Site, "subscriptions:"+l.ID)
}
func (s *server) getBook(ctx context.Context, id string) (b.Record, store.File, error) {
	if lib, _, remote := strings.Cut(id, "."); remote {
		var rec b.Record
		l, e := s.library(ctx, lib)
		if e != nil {
			return rec, store.File{}, e
		}
		e = s.Store.Load(ctx, subscriptionBucket(l), id, &rec)
		return rec, store.File{ID: id, Site: l.Root.Site}, e
	}
	item, f, e := s.item(ctx, id, "books")
	// Temporary full-index reading uses an already authorized catalog row.
	// Missing subscriptions, access failures and stale revisions still fail.
	if errors.Is(e, sql.ErrNoRows) && f.ID == id && f.Kind != "folder" && b.Supported(f.Name) {
		ext := path.Ext(f.Name)
		return b.Record{Book: b.Book{ID: f.ID, File: f.ID, Rev: f.Rev, Title: strings.TrimSuffix(f.Name, ext), Format: strings.ToLower(strings.TrimPrefix(ext, "."))}}, f, nil
	}
	if e != nil {
		return b.Record{}, f, e
	}
	if item.Book == nil {
		return b.Record{}, f, sql.ErrNoRows
	}
	return *item.Book, f, nil
}
func (s *server) bookPartsAndIndex(ctx context.Context, v b.Record, f store.File) ([]b.Part, *b.EPUBIndex, error) {
	if v.Source != "" {
		return v.Parts, nil, nil
	}
	switch v.Format {
	case "txt", "md", "markdown", "epub":
		raw, e := s.fileBytes(ctx, f, 32<<20, false)
		if e != nil {
			return nil, nil, e
		}
		if v.Format == "epub" {
			_, parts, e := b.EPUB(raw)
			if e != nil {
				return nil, nil, e
			}
			idx, _ := b.ParseEPUBIndex(raw)
			return parts, idx, nil
		}
		return b.Plain(raw, v.Title), nil, nil
	}
	return []b.Part{}, nil, nil
}
func (s *server) bookParts(ctx context.Context, v b.Record, f store.File) ([]b.Part, error) {
	parts, _, err := s.bookPartsAndIndex(ctx, v, f)
	return parts, err
}
func (s *server) bookRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	q := r.URL.Query()
	if len(p) == 1 {
		if !queryOK(q, "libraryId, q, author, cursor, limit, category") || q.Has("category") && !allowed("text, ebook, pdf, comic, online, reading", q.Get("category")) {
			w.fail(400, "invalid_request")
			return
		}
		l, e := s.library(ctx, q.Get("libraryId"))
		if e != nil {
			workError(w, e)
			return
		}
		if l.Kind != "books" {
			workError(w, os.ErrInvalid)
			return
		}
		items, e := store.All[collectionItem](ctx, s.Store, collectionBucket(l))
		if e != nil {
			workError(w, e)
			return
		}
		subs, e := store.All[b.Record](ctx, s.Store, subscriptionBucket(l))
		if e != nil {
			workError(w, e)
			return
		}
		out := []shelfItem{}
		ids := []string{}
		remote := make(map[string][]b.Part, len(subs))
		add := func(v b.Book) {
			category := "ebook"
			switch strings.ToLower(v.Format) {
			case "pdf":
				category = "pdf"
			case "txt", "md", "markdown":
				category = "text"
			case "cbz", "cbr":
				category = "comic"
			}
			if q.Get("category") == "online" && v.Source == "" {
				return
			}
			if q.Has("category") && q.Get("category") != "reading" && q.Get("category") != "online" && category != q.Get("category") {
				return
			}
			if (!q.Has("author") || strings.EqualFold(v.Author, q.Get("author"))) && strings.Contains(strings.ToLower(v.Title+" "+v.Author), strings.ToLower(q.Get("q"))) {
				ids = append(ids, v.ID)
				entry := shelfItem{Book: v}
				if parts := remote[v.ID]; len(parts) > 0 {
					entry.Count = len(parts)
					entry.Latest = parts[len(parts)-1].Title
				}
				out = append(out, entry)
			}
		}
		for _, item := range items {
			if item.Book != nil {
				add(item.Book.Book)
			}
		}
		for _, v := range subs {
			remote[v.ID] = v.Parts
			add(v.Book)
		}
		positions, err := store.RecordsByID[shelfProgress](ctx, s.Store, "media:progress", ids)
		if err != nil {
			workError(w, err)
			return
		}
		reading := q.Get("category") == "reading"
		visible := out[:0]
		for _, entry := range out {
			if pos, ok := positions[entry.ID]; ok {
				entry.Reading = &pos
			}
			if !reading || entry.Reading != nil && !entry.Reading.Completed {
				visible = append(visible, entry)
			}
		}
		out = visible
		sort.SliceStable(out, func(i, j int) bool {
			if reading && out[i].Reading.Updated != out[j].Reading.Updated {
				return out[i].Reading.Updated > out[j].Reading.Updated
			}
			return out[i].Title < out[j].Title
		})
		pageOf(w, r, out)
		return
	}
	v, f, e := s.getBook(ctx, p[1])
	if e != nil {
		workError(w, e)
		return
	}
	if len(p) == 2 {
		w.send(200, "data", v.Book)
		return
	}
	if p[2] == "progress" {
		s.mediaState(w, r, f, "progress")
		return
	}
	if p[2] == "chapters" {
		parts, e := s.bookParts(ctx, v, f)
		if e != nil {
			workError(w, e)
			return
		}
		out := []b.Chapter{}
		for _, part := range parts {
			if len(p) == 3 {
				out = append(out, part.Chapter)
				continue
			}
			if part.ID != p[3] {
				continue
			}
			if v.Source != "" {
				var src b.Source
				if e = s.Store.Load(ctx, "book-sources", v.Source, &src); e != nil {
					workError(w, e)
					return
				}
				if src.Rev != v.SourceRev {
					workError(w, store.ErrRevision)
					return
				}
				part.Text, e = src.Content(ctx, part.URL, part.Title)
				if e != nil {
					w.fail(502, "upstream_failed")
					return
				}
			}
			w.send(200, "data", map[string]string{"chapterId": part.ID, "text": part.Text})
			return
		}
		if len(p) == 4 {
			workError(w, sql.ErrNoRows)
			return
		}
		pageOf(w, r, out)
		return
	}
	bucket := mediaBucket(f.Site, "marks:"+v.ID)
	if r.Method == "GET" {
		all, err := store.All[b.Highlight](ctx, s.Store, bucket)
		if err != nil {
			workError(w, err)
			return
		}
		pageOf(w, r, all)
		return
	}
	var in b.HighlightInput
	var raw []byte
	if r.Method != "DELETE" {
		var ok bool
		raw, ok = decodeBody(w, r, &in)
		if !ok {
			return
		}
		var parts []b.Part
		var idx *b.EPUBIndex
		if in.Chapter != "" || (in.CFI != "" && v.Format == "epub") {
			parts, idx, e = s.bookPartsAndIndex(ctx, v, f)
			if e != nil {
				workError(w, e)
				return
			}
		}
		if idx != nil && in.CFI != "" && in.Chapter == "" {
			if loc, err := idx.ResolveCFI(in.CFI); err == nil {
				in.Chapter = loc.ChapterID
				st, ed := loc.Start, loc.End
				in.Start, in.End = &st, &ed
				in.CFI = loc.CanonicalCFI
			}
		}
		if !in.Valid(parts) {
			workError(w, os.ErrInvalid)
			return
		}
		if idx != nil && in.Chapter != "" {
			if in.CFI != "" {
				loc, err := idx.ResolveCFI(in.CFI)
				if err != nil || loc.ChapterID != in.Chapter || loc.Start != *in.Start || loc.End != *in.End {
					workError(w, os.ErrInvalid)
					return
				}
				in.CFI = loc.CanonicalCFI
			} else if cfi, err := idx.ChapterToCFI(in.Chapter, *in.Start, *in.End); err == nil {
				in.CFI = cfi
			}
		}
	}
	var mark b.Highlight
	if r.Method == "POST" {
		if s.memoMutation(w, r, key, raw, func() (any, []store.Change, error) {
			mark = b.Highlight{ID: events.ID(), Rev: "1", HighlightInput: in}
			return mark, []store.Change{save(bucket, mark.ID, mark)}, nil
		}, 201) {
			s.publishChange("books.changed", w.id, f.Site, v.ID, mark.Rev, "upsert")
		}
		return
	}
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	if e = s.Store.Load(ctx, bucket, p[3], &mark); e != nil {
		workError(w, e)
		return
	}
	if !precondition(w, r, mark.Rev) {
		return
	}
	mark.Rev = photos.Next(mark.Rev)
	mark.HighlightInput = in
	var data any = mark
	if r.Method == "DELETE" {
		data = nil
	}
	if e = s.Store.Batch(ctx, save(bucket, mark.ID, data)); e != nil {
		workError(w, e)
		return
	}
	s.publishChange("books.changed", w.id, f.Site, v.ID, mark.Rev, "upsert")
	if data == nil {
		data = map[string]bool{"ok": true}
	}
	w.send(200, "data", data)
}
