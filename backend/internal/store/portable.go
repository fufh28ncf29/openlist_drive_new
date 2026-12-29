package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/music"
)

// Portable keys are relative to one explicitly selected site. File identifiers,
// playlist owners and optimistic revisions are always resolved on the receiver.
type Entry struct {
	Scope string          `json:"scope"`
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

var portableID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func absolute(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.ContainsAny(p, "\\\x00") && path.Clean(p) == p
}

func filePath(tx *sql.Tx, site, id string) (string, error) {
	var p string
	err := tx.QueryRow("SELECT path FROM files WHERE site=? AND id=?", site, id).Scan(&p)
	return p, err
}

func localID(tx *sql.Tx, site, p string) (string, error) {
	if !absolute(p) {
		return "", ErrRevision
	}
	var id string
	err := tx.QueryRow("SELECT id FROM files WHERE site=? AND path=?", site, p).Scan(&id)
	return id, err
}

func portable(tx *sql.Tx, site, bucket, id string, body json.RawMessage) (Entry, error) {
	prefix := "data:" + site + ":"
	v := Entry{Key: id, Value: body}
	var err error
	switch {
	case bucket == prefix+"favorites":
		v.Scope = "favorites"
	case bucket == "media:progress", bucket == "media:tags", bucket == prefix+"cinema:watched":
		v.Scope = bucket[strings.LastIndexByte(bucket, ':')+1:]
		v.Key, err = filePath(tx, site, id)
	case strings.HasPrefix(bucket, prefix+"marks:"):
		var p string
		p, err = filePath(tx, site, strings.TrimPrefix(bucket, prefix+"marks:"))
		v.Scope, v.Key = "highlights", id+":"+p
	case bucket == prefix+"playlists":
		v.Scope, v.Key = "playlists", strings.TrimPrefix(id, site+"~")
		if body != nil {
			var list music.PlaylistInput
			if err = json.Unmarshal(body, &list); err != nil {
				return v, err
			}
			list.Site = ""
			for i, track := range list.Tracks {
				list.Tracks[i], err = filePath(tx, site, track)
				if err != nil {
					return v, err
				}
			}
			v.Value, err = json.Marshal(list)
		}
	default:
		return v, sql.ErrNoRows
	}
	return v, err
}

func publishEdit(tx *sql.Tx, c Change) error {
	if c.Bucket != "media:progress" && c.Bucket != "media:tags" && !strings.HasSuffix(c.Bucket, ":cinema:watched") && !strings.HasSuffix(c.Bucket, ":playlists") && !strings.Contains(c.Bucket, ":marks:") {
		return nil
	}
	var cfg ReplicaConfig
	err := readValue(tx, "replica", "config", &cfg)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !cfg.Public.Enabled {
		return nil
	}
	if err != nil {
		return err
	}
	var raw json.RawMessage
	if c.Value != nil {
		if raw, err = json.Marshal(c.Value); err != nil {
			return err
		}
	}
	site := cfg.Public.Root.Site
	v, err := portable(tx, site, c.Bucket, c.ID, raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return outbox(tx, v.Scope, v.Key, v.Value, c.Value == nil, site)
}

type resumePoint struct {
	Position  *int64    `json:"positionMs,omitempty"`
	Duration  *int64    `json:"durationMs,omitempty"`
	Chapter   string    `json:"chapterId,omitempty"`
	Page      *int      `json:"page,omitempty"`
	Offset    *int      `json:"offset,omitempty"`
	CFI       string    `json:"cfi,omitempty"`
	Completed *bool     `json:"completed"`
	Updated   time.Time `json:"updatedAt"`
	Rev       string    `json:"rev"`
}

func localEntry(tx *sql.Tx, site string, v Entry, deleted bool) (Change, error) {
	prefix := "data:" + site + ":"
	c := Change{ID: v.Key}
	var err error
	switch v.Scope {
	case "favorites":
		if !absolute(v.Key) {
			return c, ErrRevision
		}
		c.Bucket = prefix + "favorites"
		if !deleted {
			c.Value = v.Key
		}
		return c, nil
	case "progress", "tags", "watched":
		c.Bucket = "media:" + v.Scope
		if v.Scope == "watched" {
			c.Bucket = prefix + "cinema:watched"
		}
		c.ID, err = localID(tx, site, v.Key)
	case "highlights":
		key, p, ok := strings.Cut(v.Key, ":")
		if !ok || !portableID.MatchString(key) {
			return c, ErrRevision
		}
		var book string
		book, err = localID(tx, site, p)
		c.Bucket, c.ID = prefix+"marks:"+book, key
	case "playlists":
		if !portableID.MatchString(v.Key) {
			return c, ErrRevision
		}
		c.Bucket, c.ID = prefix+"playlists", site+"~"+v.Key
	default:
		return c, ErrRevision
	}
	if err != nil || deleted {
		return c, err
	}
	var prev struct {
		Rev string `json:"rev"`
	}
	if err = readValue(tx, c.Bucket, c.ID, &prev); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return c, err
	}
	n, _ := strconv.Atoi(prev.Rev)
	rev := strconv.Itoa(n + 1)
	switch v.Scope {
	case "playlists":
		var list music.PlaylistInput
		if json.Unmarshal(v.Value, &list) != nil || strings.TrimSpace(list.Name) == "" || len(list.Name) > 256 || list.Tracks == nil || len(list.Tracks) > 10000 {
			return c, ErrRevision
		}
		list.Site = site
		for i, track := range list.Tracks {
			list.Tracks[i], err = localID(tx, site, track)
			if err != nil {
				return c, err
			}
		}
		c.Value = music.Playlist{ID: c.ID, Rev: rev, PlaylistInput: list}
	case "highlights":
		var m books.HighlightInput
		if json.Unmarshal(v.Value, &m) != nil || m.Start == nil || m.End == nil || *m.Start < 0 || *m.End < *m.Start || len(m.Note) > 65536 || len(m.Quote) > 65536 || len(m.Color) > 32 || m.Page != nil && (*m.Page < 0 || m.Chapter != "") || m.Page == nil && m.Chapter == "" || m.CFI != "" && (m.Chapter == "" || m.Page != nil || books.ValidateCFI(m.CFI) != nil) {
			return c, ErrRevision
		}
		c.Value = books.Highlight{ID: c.ID, Rev: rev, HighlightInput: m}
	case "watched":
		var w struct {
			Watched *bool `json:"watched"`
		}
		if json.Unmarshal(v.Value, &w) != nil || w.Watched == nil {
			return c, ErrRevision
		}
		c.Value = map[string]any{"watched": *w.Watched, "rev": rev}
	case "tags":
		var tags struct {
			Values []string `json:"values"`
		}
		if json.Unmarshal(v.Value, &tags) != nil || tags.Values == nil || len(tags.Values) > 128 {
			return c, ErrRevision
		}
		for _, tag := range tags.Values {
			if strings.TrimSpace(tag) == "" || len(tag) > 256 {
				return c, ErrRevision
			}
		}
		c.Value = map[string]any{"values": tags.Values, "rev": rev}
	case "progress":
		var p resumePoint
		if json.Unmarshal(v.Value, &p) != nil || p.Completed == nil || (p.Position == nil && p.Chapter == "" && p.Page == nil) || p.Position != nil && *p.Position < 0 || p.Duration != nil && (*p.Duration < 0 || p.Position != nil && *p.Position > *p.Duration) || p.Page != nil && (*p.Page < 0 || p.Chapter != "") || p.Offset != nil && *p.Offset < 0 || p.CFI != "" && (p.Chapter == "" || p.Page != nil || books.ValidateCFI(p.CFI) != nil) {
			return c, ErrRevision
		}
		p.Rev = rev
		c.Value = p
	}
	return c, nil
}
