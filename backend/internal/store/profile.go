package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
)

type Profile struct {
	Source  string       `json:"source"`
	Prefs   *Preferences `json:"preferences,omitempty"`
	Entries []Entry      `json:"entries"`
	Skipped int          `json:"skipped"`
}

type Plan struct {
	Added     int            `json:"added"`
	Conflicts int            `json:"conflicts"`
	Skipped   int            `json:"skipped"`
	Counts    map[string]int `json:"counts"`
	Reasons   map[string]int `json:"reasons,omitempty"`
	Token     string         `json:"token"`
}

// ProfileMeta carries counts and file-revision bindings from pre-transaction resolution
// (such as live EPUB CFI verification) into the transactional RestoreProfile plan.
type ProfileMeta struct {
	Skipped     int
	Reasons     map[string]int
	Fingerprint string
}

type libraryScope struct {
	Root      ReplicaPath `json:"root"`
	Kind      string      `json:"kind"`
	Recursive bool        `json:"recursive"`
	Exclude   []string    `json:"exclude"`
}

func scopeSignature(l libraryScope) string {
	return l.Kind + "\x00" + l.Root.Path
}

func profileEntry(tx *sql.Tx, site string, v Entry) (Change, string, error) {
	if v.Scope != "libraries" {
		c, err := localEntry(tx, site, v, false)
		return c, "", err
	}
	var l libraryScope
	if json.Unmarshal(v.Value, &l) != nil || !portableID.MatchString(v.Key) || !absolute(l.Root.Path) || !slices.Contains([]string{"photos", "personal", "movies", "series", "anime", "music", "books"}, l.Kind) || l.Exclude == nil || len(l.Exclude) > 256 {
		return Change{}, "", ErrRevision
	}
	for _, p := range l.Exclude {
		if _, err := path.Match(p, ""); err != nil || p == "" {
			return Change{}, "", ErrRevision
		}
	}
	l.Root.Site = site
	id := site + "~" + v.Key
	return Change{"data:" + site + ":libraries", id, struct {
		libraryScope
		ID    string `json:"id"`
		Rev   string `json:"rev"`
		Count string `json:"count"`
	}{l, id, "1", "0"}}, scopeSignature(l), nil
}

func existingLibraryScopes(tx *sql.Tx, site string) (map[string]bool, error) {
	rows, err := tx.Query("SELECT body FROM records WHERE bucket=?", "data:"+site+":libraries")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var l libraryScope
		if json.Unmarshal(raw, &l) == nil && l.Kind != "" && l.Root.Path != "" {
			out[scopeSignature(l)] = true
		}
	}
	return out, rows.Err()
}

func preferences(tx *sql.Tx) (*Preferences, error) {
	var p Preferences
	err := tx.QueryRow("SELECT parallel,cache_bytes FROM settings WHERE id=1").Scan(&p.Parallel, &p.Cache)
	return &p, err
}

func (s *Store) ExportProfile(ctx context.Context, site Site) (Profile, error) {
	p := Profile{Source: site.Name, Entries: []Entry{}}
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		if p.Prefs, err = preferences(tx); err != nil {
			return err
		}
		prefix := "data:" + site.ID + ":"
		rows, err := tx.Query(`SELECT bucket,id,body FROM records WHERE
 (bucket IN ('media:progress','media:tags') AND id IN (SELECT id FROM files WHERE site=?))
 OR bucket IN (?,?,?,?) OR instr(bucket,?)=1 ORDER BY bucket,id LIMIT 50001`,
			site.ID, prefix+"favorites", prefix+"playlists", prefix+"cinema:watched", prefix+"libraries", prefix+"marks:")
		if err != nil {
			return err
		}
		defer rows.Close()
		var size int
		for rows.Next() {
			var bucket, id string
			var raw []byte
			if err = rows.Scan(&bucket, &id, &raw); err != nil {
				return err
			}
			size += len(bucket) + len(id) + len(raw)
			if size > 12<<20 || len(p.Entries) >= 50000 {
				return ErrRevision
			}
			if bucket == prefix+"libraries" {
				var l libraryScope
				if err = json.Unmarshal(raw, &l); err != nil {
					return err
				}
				l.Root.Site = ""
				body, err := json.Marshal(l)
				if err != nil {
					return err
				}
				p.Entries = append(p.Entries, Entry{"libraries", strings.TrimPrefix(id, site.ID+"~"), body})
				continue
			}
			v, err := portable(tx, site.ID, bucket, id, raw)
			if errors.Is(err, sql.ErrNoRows) {
				p.Skipped++
				continue
			}
			if err != nil {
				return err
			}
			p.Entries = append(p.Entries, v)
		}
		return rows.Err()
	})
	return p, err
}

type journal struct {
	Inserted []Change
	Before   *Preferences
	After    *Preferences
}

func validPrefs(p *Preferences) bool {
	if p == nil || p.Parallel < 1 || p.Parallel > 128 {
		return false
	}
	_, err := strconv.ParseUint(p.Cache, 10, 63)
	return err == nil
}

func applyPrefs(tx *sql.Tx, p *Preferences) error {
	if !validPrefs(p) {
		return ErrRevision
	}
	_, err := tx.Exec("UPDATE settings SET parallel=?,cache_bytes=?,rev=rev+1 WHERE id=1", p.Parallel, p.Cache)
	return err
}

// Restore inserts missing records only. Bind the preview to the destination,
// its current mappings, the input and the chosen preference policy.
func (s *Store) RestoreProfile(ctx context.Context, site Site, p Profile, prefs bool, token string) (Plan, error) {
	return s.RestoreProfileWithMeta(ctx, site, p, prefs, token, ProfileMeta{})
}

func (s *Store) RestoreProfileWithMeta(ctx context.Context, site Site, p Profile, prefs bool, token string, meta ProfileMeta) (Plan, error) {
	plan := Plan{Counts: map[string]int{}, Skipped: meta.Skipped}
	addReason := func(k string, n int) {
		if n <= 0 {
			return
		}
		if plan.Reasons == nil {
			plan.Reasons = map[string]int{}
		}
		plan.Reasons[k] += n
	}
	for k, n := range meta.Reasons {
		addReason(k, n)
	}
	if len(p.Entries)+meta.Skipped > 50000 || p.Entries == nil || p.Skipped < 0 || meta.Skipped < 0 {
		return plan, ErrRevision
	}
	if prefs && p.Prefs != nil && !validPrefs(p.Prefs) {
		return plan, ErrRevision
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		var rev string
		if err := tx.QueryRow("SELECT rev FROM sites WHERE id=?", site.ID).Scan(&rev); err != nil || rev != site.Rev {
			return ErrRevision
		}
		existingScopes, err := existingLibraryScopes(tx, site.ID)
		if err != nil {
			return err
		}
		var j journal
		seen := map[string]bool{}
		seenScopes := map[string]bool{}
		for _, v := range p.Entries {
			c, sig, err := profileEntry(tx, site.ID, v)
			if errors.Is(err, sql.ErrNoRows) {
				plan.Skipped++
				addReason("unindexed", 1)
				continue
			}
			if errors.Is(err, ErrRevision) {
				plan.Skipped++
				addReason("invalid_entry", 1)
				continue
			}
			if err != nil {
				return err
			}
			key := c.Bucket + "\x00" + c.ID
			var exists bool
			if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM records WHERE bucket=? AND id=?)", c.Bucket, c.ID).Scan(&exists); err != nil {
				return err
			}
			if sig != "" && (existingScopes[sig] || seenScopes[sig]) {
				plan.Conflicts++
				addReason("duplicate_scope", 1)
				continue
			}
			if exists || seen[key] {
				plan.Conflicts++
				addReason("existing_record", 1)
				continue
			}
			seen[key] = true
			if sig != "" {
				seenScopes[sig] = true
			}
			j.Inserted = append(j.Inserted, c)
			plan.Added++
			plan.Counts[v.Scope]++
		}
		if prefs && p.Prefs != nil {
			before, err := preferences(tx)
			if err != nil {
				return err
			}
			if *before != *p.Prefs {
				j.Before, j.After = before, p.Prefs
				plan.Counts["preferences"]++
			}
		}
		body, err := json.Marshal([]any{site.ID, rev, p, prefs, j, meta.Fingerprint, plan.Skipped, plan.Reasons})
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		plan.Token = hex.EncodeToString(sum[:])
		if token == "" {
			return nil
		}
		if token != plan.Token {
			return ErrRevision
		}
		if len(j.Inserted) == 0 && j.After == nil {
			return nil
		}
		for i := range j.Inserted {
			c := &j.Inserted[i]
			raw, err := json.Marshal(c.Value)
			if err != nil {
				return err
			}
			c.Value = string(raw)
		}
		if err = putValue(tx, "data:"+site.ID+":undo", "last", j); err != nil {
			return err
		}
		for _, c := range j.Inserted {
			if err = putValue(tx, c.Bucket, c.ID, json.RawMessage(c.Value.(string))); err != nil {
				return err
			}
		}
		if j.After != nil {
			return applyPrefs(tx, j.After)
		}
		return nil
	})
	return plan, err
}

func (s *Store) UndoProfile(ctx context.Context, site string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var j journal
		bucket := "data:" + site + ":undo"
		if err := readValue(tx, bucket, "last", &j); err != nil {
			return err
		}
		for _, c := range j.Inserted {
			expected, ok := c.Value.(string)
			if !ok {
				return ErrRevision
			}
			res, err := tx.Exec("DELETE FROM records WHERE bucket=? AND id=? AND body=?", c.Bucket, c.ID, []byte(expected))
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				return ErrRevision
			}
		}
		if j.After != nil {
			now, err := preferences(tx)
			if err != nil || *now != *j.After || j.Before == nil {
				return ErrRevision
			}
			if err = applyPrefs(tx, j.Before); err != nil {
				return err
			}
		}
		_, err := tx.Exec("DELETE FROM records WHERE bucket=? AND id=?", bucket, "last")
		return err
	})
}
