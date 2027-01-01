package httpapi

import (
	"path"
	"slices"
	"strings"

	c "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/cinema"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

type lookupKey struct {
	name   string
	year   int
	series bool
}

type lookupResult struct {
	match  *c.Match
	status string
}

func (x cinemaRun) lookup(key lookupKey) lookupResult {
	cfg := c.ProviderConfig{TmdbAPIKey: x.cfg.TmdbKey, TmdbAPIBase: x.cfg.TmdbBase}
	status := "no_match"
	for _, source := range x.cfg.Providers {
		if source == "tmdb" && cfg.TmdbAPIKey == "" && c.DefaultProviderConfig().TmdbAPIKey == "" {
			status = "no_key"
			continue
		}
		list, err := c.SearchWith(x.ctx, cfg, []string{source}, key.name, key.year, "")
		if err != nil {
			status = "unavailable"
			continue
		}
		match, state := c.Pick(list, key.series, x.task.Job.Kind == "cinema.plan" && key.year == 0)
		if match != nil {
			return lookupResult{match, state}
		}
		if state == "multiple" {
			status = state
		}
	}
	return lookupResult{nil, status}
}

// Re-read local metadata on apply, but freeze the online candidate from
// the confirmed plan. An upstream reorder must not silently change a target.
func (x cinemaRun) resolve(videos []store.File, dirs map[string][]store.File, frozen map[string]c.Proposal) (map[string]c.Proposal, error) {
	prior, err := store.All[c.Record](x.ctx, x.s.Store, titles(x.l))
	if err != nil {
		return nil, err
	}
	byFile := make(map[string]*c.Record)
	for i := range prior {
		for _, id := range prior[i].Files {
			byFile[id] = &prior[i]
		}
	}
	index := map[string]sidecarIndex{}
	cache := map[lookupKey]lookupResult{}
	out := make(map[string]c.Proposal, len(videos))
	for _, f := range videos {
		if err := x.ctx.Err(); err != nil {
			return nil, err
		}
		dir := path.Dir(f.Path)
		if _, ok := index[dir]; !ok {
			index[dir] = x.companions(dirs[dir])
		}
		h := c.Proposal{Parsed: c.Parse(f.Name), Basis: "filename"}
		n, _, readErr := x.local(f, index[dir])
		switch {
		case readErr != nil:
			h.Lookup = "invalid_nfo"
			h.Ambiguous = true
		case n.Show != "":
			h.Name, h.Basis = n.Show, "nfo"
		case n.Title != "" && n.XMLName.Local != "episodedetails" && h.Number == 0:
			h.Name, h.Basis = n.Title, "nfo"
		}
		if n.Year > 0 {
			h.Year = n.Year
		}
		if n.Number > 0 {
			h.Season, h.Number = n.Season, n.Number
		}
		if v := byFile[f.ID]; v != nil {
			if h.Basis == "filename" && len(v.External) > 0 && v.Name != "" {
				h.Name, h.Basis = v.Name, "catalog"
				if v.Year > 0 {
					h.Year = v.Year
				}
			}
			if slices.Contains(v.Locked, "name") {
				h.Name, h.Basis = v.Name, "locked"
			}
			if slices.Contains(v.Locked, "year") {
				h.Year = v.Year
			}
		}
		if h.Basis == "filename" && !h.Ambiguous && len(x.cfg.Providers) > 0 {
			key := lookupKey{h.Name, h.Year, h.Number > 0 || x.l.Kind == "series"}
			if frozen != nil {
				prev := frozen[f.ID]
				h.Match, h.Lookup = prev.Match, prev.Lookup
			} else {
				if _, ok := cache[key]; !ok {
					cache[key] = x.lookup(key)
				}
				h.Match, h.Lookup = cache[key].match, cache[key].status
			}
			if h.Match != nil {
				h.Name, h.Basis = h.Match.Title, h.Match.Provider
				if h.Match.Year > 0 {
					h.Year = h.Match.Year
				}
			}
		}
		h.Name = strings.TrimSpace(h.Name)
		if h.Name == "" {
			h.Ambiguous = true
		}
		out[f.ID] = h
	}
	return out, x.ctx.Err()
}
