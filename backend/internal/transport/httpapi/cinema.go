package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	c "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/cinema"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

func cinemaMethods(p []string) string {
	if len(p) < 2 || p[0] != "cinema" {
		return ""
	}
	for _, v := range p {
		if v == "" {
			return ""
		}
	}
	switch len(p) {
	case 2:
		switch p[1] {
		case "titles", "settings", "candidates":
			return "GET"
		case "plans", "scrape", "writeback":
			return "POST"
		}
	case 3:
		switch p[1] {
		case "titles":
			return "GET, PATCH"
		case "plans":
			return "GET"
		case "watched":
			return "GET, PUT"
		case "settings":
			return "PUT"
		}
	case 4:
		if p[1] == "titles" && p[3] == "episodes" {
			return "GET"
		}
		if p[1] == "plans" && p[3] == "apply" {
			return "POST"
		}
	}
	return ""
}
func cinemaLibrary(l photos.Library) bool {
	return slices.Contains([]string{"movies", "series", "anime", "personal"}, l.Kind)
}
func cinemaBucket(site, kind string) string { return "data:" + site + ":cinema:" + kind }
func titles(l photos.Library) string        { return cinemaBucket(l.Root.Site, l.ID) }
func (s *server) cinemaChanged(req, site, lib string) {
	ev := map[string]string{"siteId": site}
	if lib != "" {
		ev["libraryId"] = lib
	}
	_ = s.Bus.Publish("cinema.changed", req, ev)
}
func (s *server) policy(ctx context.Context, site string) (c.Settings, error) {
	v := c.Defaults(site)
	err := s.Store.Load(ctx, cinemaBucket(site, "settings"), "current", &v)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return v, err
}
func (s *server) cinemaRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	q := r.URL.Query()
	var raw []byte
	if r.Method != "GET" {
		var ok bool
		raw, ok = read(w, r)
		if !ok {
			return
		}
		if len(q) > 0 {
			w.fail(400, "invalid_request")
			return
		}
		if r.Method == "POST" {
			s.cinemaSubmit(w, r, p, key, raw)
			return
		}
		s.work.mu.Lock()
		defer s.work.mu.Unlock()
	}
	bad := func() { workError(w, os.ErrInvalid) }
	switch p[1] {
	case "settings":
		site := q.Get("siteId")
		if len(p) == 3 {
			site = p[2]
		}
		if site == "" || !queryOK(q, "siteId") {
			bad()
			return
		}
		if _, err := s.owners(ctx, []string{site}); err != nil {
			workError(w, err)
			return
		}
		cfg, err := s.policy(ctx, site)
		if err != nil {
			workError(w, err)
			return
		}
		if r.Method == "PUT" {
			if !precondition(w, r, cfg.Rev) {
				return
			}
			var in c.Input
			if wire.Object(raw, &in) != nil || !in.Valid() {
				bad()
				return
			}
			if strings.TrimSpace(in.TmdbKey) == "" && cfg.TmdbKey != "" {
				in.TmdbKey = cfg.TmdbKey
			}
			cfg.Input = in
			cfg.Rev = photos.Next(cfg.Rev)
			if err = s.Store.Batch(ctx, store.Change{Bucket: cinemaBucket(site, "settings"), ID: "current", Value: cfg}); err != nil {
				workError(w, err)
				return
			}
			s.cinemaChanged(w.id, site, "")
		}
		pub := cfg
		pub.HasTmdbKey = strings.TrimSpace(cfg.TmdbKey) != "" || c.DefaultProviderConfig().TmdbAPIKey != ""
		pub.TmdbKey = ""
		w.Header().Set("ETag", strconv.Quote(cfg.Rev))
		w.send(200, "data", pub)
	case "watched":
		var in struct {
			Watched *bool  `json:"watched"`
			Rev     string `json:"rev"`
		}
		if len(q) > 0 || r.Method == "PUT" && (wire.Object(raw, &in) != nil || in.Watched == nil) {
			bad()
			return
		}
		f, err := s.Store.File(ctx, p[2])
		if err != nil {
			workError(w, err)
			return
		}
		if f.Kind != "video" {
			bad()
			return
		}
		if _, err = s.owners(ctx, []string{f.Site}); err != nil {
			workError(w, err)
			return
		}
		bucket := cinemaBucket(f.Site, "watched")
		v := c.Watched{Rev: "0"}
		if err = s.Store.Load(ctx, bucket, f.ID, &v); err != nil && !errors.Is(err, sql.ErrNoRows) {
			workError(w, err)
			return
		}
		if r.Method == "GET" {
			w.Header().Set("ETag", strconv.Quote(v.Rev))
			w.send(200, "data", v)
			return
		}
		if !precondition(w, r, v.Rev) {
			return
		}
		if in.Rev != "" && in.Rev != v.Rev {
			workError(w, store.ErrRevision)
			return
		}
		v.Rev = photos.Next(v.Rev)
		v.Watched = *in.Watched
		if err = s.Store.Batch(ctx, store.Change{Bucket: bucket, ID: f.ID, Value: v}); err != nil {
			workError(w, err)
			return
		}
		s.cinemaChanged(w.id, f.Site, "")
		w.Header().Set("ETag", strconv.Quote(v.Rev))
		w.send(200, "data", v)
	case "plans":
		if !queryOK(q, "cursor, limit") {
			bad()
			return
		}
		plan, _, err := s.loadPlan(ctx, p[2])
		if err != nil {
			cinemaError(w, err)
			return
		}
		pageOf(w, r, plan.Rows)
	case "candidates":
		var pcfg c.ProviderConfig
		if siteID := q.Get("siteId"); siteID != "" {
			if cfg, err := s.policy(ctx, siteID); err == nil {
				pcfg = c.ProviderConfig{TmdbAPIKey: cfg.TmdbKey, TmdbAPIBase: cfg.TmdbBase}
			}
		}
		names := []string{"bangumi", "douban", "imdb"}
		if pcfg.TmdbAPIKey != "" || os.Getenv("DRIVE_TMDB_API_KEY") != "" {
			names = append([]string{"tmdb"}, names...)
		}
		if q.Has("provider") {
			names = []string{q.Get("provider")}
		}
		y, e := strconv.Atoi(q.Get("year"))
		id := q.Get("externalId")
		term := strings.TrimSpace(q.Get("q"))
		if !queryOK(q, "cursor, limit, q, provider, year, externalId, siteId") || !c.Providers(names) || q.Has("year") && (e != nil || y < 1800 || y > 2200) || term == "" && id == "" || len(term) > 512 || id != "" && !slices.ContainsFunc(names, func(n string) bool { return c.ValidID(n, id) }) {
			bad()
			return
		}
		list, err := c.SearchWith(ctx, pcfg, names, term, y, id)
		if err != nil {
			w.fail(422, "capability_unavailable")
			return
		}
		out := []c.Candidate{}
		for _, v := range list {
			out = append(out, v.Candidate)
		}
		pageOf(w, r, out)
	case "titles":
		s.cinemaTitles(w, r, p, raw)
	}
}
func (s *server) cinemaTitles(w response, r *http.Request, p []string, raw []byte) {
	ctx := r.Context()
	q := r.URL.Query()
	id := q.Get("libraryId")
	if len(p) > 2 {
		id, _, _ = strings.Cut(p[2], ".")
	}
	l, err := s.library(ctx, id)
	if err != nil {
		workError(w, err)
		return
	}
	if !cinemaLibrary(l) {
		workError(w, os.ErrInvalid)
		return
	}
	var list []c.Record
	scopes := map[string]bool{l.ID: true}
	if len(p) == 2 {
		if !queryOK(q, "cursor, limit, libraryId, q, year, genre, watched, favorite, resume, category") || q.Has("category") && !allowed("all, movies, series, anime, personal", q.Get("category")) {
			w.fail(400, "invalid_request")
			return
		}
		if category := q.Get("category"); category != "" {
			libs, e := store.All[photos.Library](ctx, s.Store, libBucket(l.Root.Site))
			if e != nil {
				workError(w, e)
				return
			}
			scopes = map[string]bool{}
			for _, lib := range libs {
				if lib.Root.Site != l.Root.Site || !cinemaLibrary(lib) || category != "all" && category != lib.Kind {
					continue
				}
				scopes[lib.ID] = true
				rows, e := store.All[c.Record](ctx, s.Store, titles(lib))
				if e != nil {
					workError(w, e)
					return
				}
				list = append(list, rows...)
			}
		} else {
			list, err = store.All[c.Record](ctx, s.Store, titles(l))
		}
	} else {
		list = make([]c.Record, 1)
		err = s.Store.Load(ctx, titles(l), p[2], &list[0])
	}
	if err != nil {
		workError(w, err)
		return
	}
	for _, k := range []string{"favorite", "watched", "resume"} {
		if q.Has(k) && q.Get(k) != "true" && q.Get(k) != "false" {
			w.fail(400, "invalid_request")
			return
		}
	}
	for _, k := range []string{"year", "season"} {
		if q.Has(k) {
			n, e := strconv.Atoi(q.Get(k))
			if e != nil || n < 0 {
				w.fail(400, "invalid_request")
				return
			}
		}
	}
	flags, err := store.FileRecords[c.Watched](ctx, s.Store, l.Root.Site, cinemaBucket(l.Root.Site, "watched"))
	if err != nil {
		workError(w, err)
		return
	}
	points, err := store.FileRecords[c.Resume](ctx, s.Store, l.Root.Site, "media:progress")
	if err != nil {
		workError(w, err)
		return
	}
	term := strings.ToLower(q.Get("q"))
	var labels map[string]store.File
	if term != "" || q.Has("favorite") {
		labels, err = s.Store.VideoLabels(ctx, l.Root.Site)
		if err != nil {
			workError(w, err)
			return
		}
	}
	out := []c.Title{}
	for _, v := range list {
		if !scopes[v.Library] {
			workError(w, os.ErrPermission)
			return
		}
		if r.Method == "PATCH" {
			if !precondition(w, r, v.Rev) {
				return
			}
			var patch c.Patch
			if wire.Object(raw, &patch) != nil || !v.Edit(patch) {
				workError(w, os.ErrInvalid)
				return
			}
			if patch.Poster != nil {
				f, e := s.Store.File(ctx, *patch.Poster)
				if e != nil || f.Site != l.Root.Site || f.Kind != "photo" {
					workError(w, os.ErrInvalid)
					return
				}
			}
			v.Rev = photos.Next(v.Rev)
			if err = s.Store.Batch(ctx, store.Change{Bucket: titles(l), ID: v.ID, Value: v}); err != nil {
				workError(w, err)
				return
			}
			s.cinemaChanged(w.id, l.Root.Site, l.ID)
		}
		watched := map[string]bool{}
		all := len(v.Files) > 0
		favorite := false
		matched := strings.Contains(strings.ToLower(v.Name+" "+v.Original), term)
		for _, fid := range v.Files {
			flag := flags[fid]
			if pt, ok := points[fid]; ok && !pt.Finished && !flag.Watched && pt.Position > 0 &&
				(pt.Duration == 0 || pt.Position < pt.Duration) && (v.Resume == nil || pt.Updated > v.Resume.Updated) {
				pt.File = fid
				v.Resume = &pt
			}
			watched[fid] = flag.Watched
			all = all && flag.Watched
			if f, ok := labels[fid]; ok {
				matched = matched || strings.Contains(strings.ToLower(f.Name), term)
				favorite = favorite || f.Favorite
			}
		}
		v.Watched = all
		if len(p) == 4 {
			if !queryOK(q, "cursor, limit, season") {
				w.fail(400, "invalid_request")
				return
			}
			eps := []c.Episode{}
			for _, ep := range v.Episodes {
				if !q.Has("season") || q.Get("season") == strconv.Itoa(ep.Season) {
					ep.Watched = watched[ep.File]
					eps = append(eps, ep)
				}
			}
			pageOf(w, r, eps)
			return
		}
		if len(p) == 3 {
			w.Header().Set("ETag", strconv.Quote(v.Rev))
			w.send(200, "data", v.Title)
			return
		}
		if q.Has("resume") && (q.Get("resume") == "true") != (v.Resume != nil) {
			continue
		}
		if q.Has("year") && strconv.Itoa(v.Year) != q.Get("year") || q.Has("genre") && !slices.Contains(v.Genres, q.Get("genre")) || q.Has("watched") && strconv.FormatBool(all) != q.Get("watched") || q.Has("favorite") && strconv.FormatBool(favorite) != q.Get("favorite") {
			continue
		}
		if matched {
			out = append(out, v.Title)
		}
	}
	slices.SortFunc(out, func(a, b c.Title) int {
		if q.Get("resume") == "true" && a.Resume != nil && b.Resume != nil {
			return strings.Compare(b.Resume.Updated, a.Resume.Updated)
		}
		return strings.Compare(a.Name, b.Name)
	})
	pageOf(w, r, out)
}

var stalePlan = errors.New("stale cinema plan")
var expiredPlan = errors.New("expired cinema plan")

func cinemaError(w response, err error) {
	switch err {
	case stalePlan:
		w.fail(409, "stale_plan")
	case expiredPlan:
		w.fail(410, "expired")
	default:
		workError(w, err)
	}
}
func (s *server) loadPlan(ctx context.Context, id string) (c.Plan, photos.Library, error) {
	var plan c.Plan
	var l photos.Library
	if err := s.Store.Load(ctx, "cinema-plans", id, &plan); err != nil {
		return plan, l, err
	}
	if !time.Now().Before(plan.Expires) {
		return plan, l, expiredPlan
	}
	l, err := s.library(ctx, plan.Library)
	if err != nil {
		return plan, l, err
	}
	owners, err := s.owners(ctx, []string{l.Root.Site})
	if err != nil || owners[l.Root.Site] != plan.Owner {
		return plan, l, os.ErrPermission
	}
	return plan, l, nil
}
