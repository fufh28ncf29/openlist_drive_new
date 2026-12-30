package httpapi

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/index"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func queryOK(values url.Values, keys string) bool {
	for k, v := range values {
		if !allowed(keys, k) || len(v) != 1 {
			return false
		}
	}
	return true
}

func (s *server) browse(w response, r *http.Request, params url.Values, route, id string) {
	ctx := r.Context()
	siteID := params.Get("siteId")
	var file store.File
	var err error
	if id != "" {
		file, err = s.Store.File(ctx, id)
		if err != nil {
			remoteError(w, err)
			return
		}
		siteID = file.Site
	} else if siteID == "" || !files.Path(params.Get("path")) {
		w.fail(400, "invalid_request")
		return
	}
	site, a, err := s.lookup(ctx, siteID)
	if err != nil {
		remoteError(w, err)
		return
	}
	if a == nil {
		w.fail(403, "forbidden")
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	if id != "" {
		// Recheck identity after acquiring a session to prevent a stale ID from
		// crossing an intervening account change.
		file, err = s.Store.File(ctx, id)
		if err != nil {
			remoteError(w, err)
			return
		}
		files.Describe(&file)
		if route == "content" {
			s.content(ctx, w, r, params, file, a)
			return
		}
		if len(params) > 0 {
			w.fail(400, "invalid_request")
			return
		}
		if a.ctx.Err() != nil {
			w.fail(403, "forbidden")
			return
		}
		w.Header().Set("ETag", strconv.Quote(file.Rev))
		w.send(200, "data", file)
		return
	}
	dir := params.Get("path")
	if route == "status" {
		if !queryOK(params, "siteId, path") {
			w.fail(400, "invalid_request")
			return
		}
		d, err := s.Store.Directory(ctx, siteID, dir)
		if err != nil {
			remoteError(w, err)
			return
		}
		if a.ctx.Err() != nil {
			w.fail(403, "forbidden")
			return
		}
		w.send(200, "data", d)
		return
	}
	q := store.Query{Site: siteID, Dir: dir, Limit: 60, Search: route == "search"}
	if params.Has("limit") {
		q.Limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || q.Limit < 1 || q.Limit > 200 {
			w.fail(400, "invalid_request")
			return
		}
	}
	cursor := params.Get("cursor")
	catalog := index.Catalog{DB: s.Store, Key: []byte(s.Token), Bus: s.Bus}
	// Reconcile persisted local snapshots once after the host is restarted.
	if siteID == "local" {
		s.mountMu.Lock()
		catalog.FreshSince = s.started
		s.mountMu.Unlock()
	}
	if route == "resolve" || route == "capacity" {
		if !queryOK(params, "siteId, path") || route == "resolve" && dir == "/" {
			w.fail(400, "invalid_request")
			return
		}
		if route == "capacity" {
			quota, err := a.client.Capacity(ctx, dir)
			if err != nil {
				remoteError(w, err)
			} else if ctx.Err() != nil {
				w.fail(403, "forbidden")
			} else {
				w.send(200, "data", quota)
			}
			return
		}
		if err = catalog.Refresh(ctx, site, a.client, path.Dir(dir), w.id, true); err != nil {
			remoteError(w, err)
			return
		}
		f, err := s.Store.ByPath(ctx, site.ID, dir)
		if err != nil {
			remoteError(w, err)
			return
		}
		if ctx.Err() != nil {
			w.fail(403, "forbidden")
			return
		}
		files.Describe(&f)
		w.send(200, "data", f)
		return
	}
	if q.Search {
		if !queryOK(params, "siteId, path, q, scope, kind, cursor, limit, tags") || !params.Has("q") {
			w.fail(400, "invalid_request")
			return
		}
		if params.Get("scope") == "remote" {
			q.Text = strings.TrimSpace(params.Get("q"))
			if params.Has("kind") || params.Has("tags") {
				w.fail(422, "capability_unavailable")
				return
			}
			if len(q.Text) == 0 || len(q.Text) > 512 {
				w.fail(400, "invalid_request")
				return
			}
			page, err := catalog.Remote(ctx, a.client, site, q, cursor)
			switch {
			case ctx.Err() != nil:
				w.fail(403, "forbidden")
			case errors.Is(err, index.ErrSearchUnavailable):
				w.fail(422, "capability_unavailable")
			case err != nil:
				remoteError(w, err)
			default:
				w.send(200, "data", page)
			}
			return
		}
		if params.Has("tags") {
			w.fail(422, "capability_unavailable")
			return
		}
		if params.Has("scope") && params.Get("scope") != "index" {
			w.fail(400, "invalid_request")
			return
		}
		q.Text = params.Get("q")
		q.Kind = params.Get("kind")
	} else {
		if !queryOK(params, "siteId, path, sort, order, foldersFirst, groupMedia, cursor, limit") {
			w.fail(400, "invalid_request")
			return
		}
		q.Sort = params.Get("sort")
		q.Order = params.Get("order")
		ff := params.Get("foldersFirst")
		if (q.Sort != "" && !allowed("name, size, modified", q.Sort)) || (q.Order != "" && !allowed("asc, desc", q.Order)) || (ff != "" && !allowed("true, false", ff)) {
			w.fail(400, "invalid_request")
			return
		}
		q.FoldersFirst = ff != "false"
		if v := params.Get("groupMedia"); v != "" && !allowed("true, false", v) {
			w.fail(400, "invalid_request")
			return
		}
		q.GroupMedia = params.Get("groupMedia") == "true"
		if cursor == "" {
			if err = catalog.RefreshBrowse(ctx, a.ctx, site, a.client, dir, w.id, r.Header.Get("Cache-Control") == "no-cache"); err != nil {
				remoteError(w, err)
				return
			}
		}
	}
	result, err := catalog.List(ctx, q, cursor)
	if err != nil {
		remoteError(w, err)
		return
	}
	if a.ctx.Err() != nil {
		w.fail(403, "forbidden")
		return
	}
	w.send(200, "data", result)
}

var single = regexp.MustCompile(`^bytes=([0-9]+-[0-9]*|-[0-9]+)$`)

func (s *server) content(ctx context.Context, w response, r *http.Request, params url.Values, f store.File, a *session) {
	disp := params.Get("disposition")
	if disp == "" {
		disp = "inline"
	}
	if !queryOK(params, "disposition, versionId") || !allowed("inline, attachment", disp) {
		w.fail(400, "invalid_request")
		return
	}
	if f.Kind == "folder" || params.Has("versionId") {
		w.fail(422, "capability_unavailable")
		return
	}
	span := r.Header.Get("Range")
	if len(r.Header.Values("Range")) > 1 || (span != "" && !single.MatchString(span)) {
		w.fail(416, "invalid_range")
		return
	}
	upstream, err := a.client.Stream(ctx, f.Path, span)
	if err != nil {
		remoteError(w, err)
		return
	}
	defer upstream.Body.Close()
	if a.ctx.Err() != nil {
		w.fail(403, "forbidden")
		return
	}
	h := w.Header()
	for _, key := range []string{"Content-Length", "ETag", "Accept-Ranges", "Content-Range"} {
		if value := upstream.Header.Get(key); value != "" {
			h.Set(key, value)
		}
	}
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Content-Type", f.Mime)
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": f.Name}))
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Time{})
	w.WriteHeader(upstream.StatusCode)
	_, _ = io.Copy(w, upstream.Body)
}
