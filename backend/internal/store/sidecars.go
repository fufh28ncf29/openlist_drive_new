package store

import (
	"path"
	"strings"
)

type Poster struct {
	ID   string  `json:"id"`
	Rev  string  `json:"rev"`
	Name string  `json:"name"`
	Size *string `json:"size"`
}

type mediaPage struct {
	query    Query
	snapshot string
	ids      []string
	posters  map[string]*Poster
}

// Called with the catalog gate held. Group only sibling files and do so
// before pagination. The raw index stays intact for transfers and scans.
func (s *Store) groupMedia(q Query, snapshot, sql string, args []any) error {
	q.Offset, q.Limit = 0, 0
	if s.art != nil && s.art.snapshot == snapshot && s.art.query == q {
		return nil
	}
	m := &mediaPage{query: q, snapshot: snapshot}
	var video bool
	if err := s.queryRow("SELECT EXISTS(SELECT 1 FROM files WHERE site=? AND parent=? AND kind='video')", q.Site, q.Dir).Scan(&video); err != nil {
		return err
	}
	if !video {
		s.art = m
		return nil
	}
	rows, err := s.query("SELECT id,rev,name,size,kind FROM files "+sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var all []string
	videos := map[string]string{}
	names := map[string][]*Poster{}
	for rows.Next() {
		var f Poster
		var kind string
		if err := rows.Scan(&f.ID, &f.Rev, &f.Name, &f.Size, &kind); err != nil {
			return err
		}
		all = append(all, f.ID)
		name := strings.ToLower(f.Name)
		switch kind {
		case "video":
			videos[f.ID] = strings.TrimSuffix(name, path.Ext(name))
		case "folder":
		default:
			switch path.Ext(name) {
			case ".nfo", ".jpg", ".jpeg", ".png", ".webp", ".avif":
				names[name] = append(names[name], &f)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	hidden := map[string]bool{}
	m.posters = map[string]*Poster{}
	for id, stem := range videos {
		nfo := names[stem+".nfo"]
		for _, f := range nfo {
			hidden[f.ID] = true
		}
		for _, k := range ArtworkKeys(stem, len(nfo) != 0, len(videos) == 1) {
			for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".avif"} {
				for _, p := range names[k+ext] {
					hidden[p.ID] = true
					if m.posters[id] == nil || strings.ToLower(m.posters[id].Name) == k+ext && p.Name < m.posters[id].Name {
						m.posters[id] = p
					}
				}
			}
		}
	}
	if len(hidden) > 0 {
		m.ids = all[:0]
		for _, id := range all {
			if !hidden[id] {
				m.ids = append(m.ids, id)
			}
		}
	}
	s.art = m
	return nil
}

// ArtworkKeys is shared by the read-only browser and cinema scan. Matching
// an ordinary photo to a video by stem alone could swallow a Live Photo.
func ArtworkKeys(stem string, nfo, single bool) []string {
	keys := []string{stem + "-poster", stem + "_poster", stem + ".poster"}
	if nfo {
		keys = append(keys, stem)
	}
	keys = append(keys, stem+"-cover", stem+"-thumb")
	if single {
		keys = append(keys, "poster", "folder", "cover")
	}
	return keys
}
