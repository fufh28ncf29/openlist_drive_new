package store

import (
	"context"
	"database/sql"
	"errors"
	"path"
	"strings"
	"time"
)

type File struct {
	Poster   *Poster  `json:"poster,omitempty"`
	ID       string   `json:"id"`
	Rev      string   `json:"rev"`
	Site     string   `json:"siteId"`
	Path     string   `json:"path"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Size     *string  `json:"size"`
	Modified *string  `json:"modifiedAt"`
	Mime     string   `json:"mime,omitempty"`
	Thumb    bool     `json:"hasThumb"`
	Favorite bool     `json:"favorite"`
	Actions  []string `json:"actions"`
}
type Directory struct {
	Site     string  `json:"siteId"`
	Path     string  `json:"path"`
	Snapshot *string `json:"snapshot"`
	Complete bool    `json:"complete"`
	Updated  *string `json:"updatedAt"`
	Count    string  `json:"count"`
	Job      *string `json:"jobId"`
}

func (s *Store) Directory(ctx context.Context, site, dir string) (Directory, error) {
	d := Directory{Site: site, Path: dir, Count: "0"}
	if err := s.acquire(ctx); err != nil {
		return d, err
	}
	defer func() { <-s.gate }()
	var complete int
	err := s.queryRow("SELECT snapshot,updated,count,complete FROM directories WHERE site=? AND path=?", site, dir).Scan(&d.Snapshot, &d.Updated, &d.Count, &complete)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	d.Complete = err == nil && complete != 0
	return d, err
}

// PublishPartial upserts a streamed page of a large directory so the UI can display
// initial items immediately while remaining pages continue loading in the background.
// It marks complete=0 and never deletes existing entries until a full Publish completes.
func (s *Store) PublishPartial(ctx context.Context, site Site, dir, next string, entries []File, estimatedTotal int) error {
	return s.publishBatch(ctx, site, dir, nil, next, next, entries, estimatedTotal)
}

// PublishScanPage preserves the catalog IDs on conflict. Do not invalidate a
// newer directory generation or delete missing rows on a partial response.
func (s *Store) PublishScanPage(ctx context.Context, site Site, dir, prev, next, generation string, entries []File, total int) error {
	return s.publishBatch(ctx, site, dir, &prev, next, generation, entries, total)
}

func (s *Store) publishBatch(ctx context.Context, site Site, dir string, prev *string, next, generation string, entries []File, estimatedTotal int) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if prev != nil {
			var current string
			if err := tx.QueryRow("SELECT COALESCE((SELECT snapshot FROM directories WHERE site=? AND path=?),'')", site.ID, dir).Scan(&current); err != nil {
				return err
			}
			if current != *prev {
				return ErrRevision
			}
		}
		s.art = nil
		var exists int
		if err := tx.QueryRow("SELECT 1 FROM sites WHERE id=? AND rev=?", site.ID, site.Rev).Scan(&exists); err != nil {
			return err
		}
		count := len(entries)
		if estimatedTotal > count {
			count = estimatedTotal
		}
		_, err := tx.Exec(`INSERT INTO directories(site,path,snapshot,updated,count,complete) VALUES(?,?,?,?,?,0)
 ON CONFLICT(site,path) DO UPDATE SET snapshot=excluded.snapshot,updated=excluded.updated,count=MAX(directories.count,excluded.count),complete=0`,
			site.ID, dir, next, time.Now().UTC().Format(time.RFC3339Nano), count)
		if err != nil {
			return err
		}
		stmt, err := tx.Prepare(`INSERT INTO files(id,site,parent,path,name,kind,size,modified,snapshot) VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(site,path) DO UPDATE SET
 rev=files.rev+(files.kind<>excluded.kind OR files.size IS NOT excluded.size OR files.modified IS NOT excluded.modified),
 kind=excluded.kind,size=excluded.size,modified=excluded.modified,snapshot=excluded.snapshot RETURNING id,rev`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for i := range entries {
			f := &entries[i]
			f.Site = site.ID
			if err = stmt.QueryRow(f.ID, site.ID, dir, f.Path, f.Name, f.Kind, f.Size, f.Modified, generation).Scan(&f.ID, &f.Rev); err != nil {
				return err
			}
		}
		_, err = tx.Exec("UPDATE sites SET catalog_rev=catalog_rev+1 WHERE id=?", site.ID)
		return err
	})
}

// Compare both the account revision and the previous directory generation.
// A late scan can never overwrite a newer successful publication.
func (s *Store) Publish(ctx context.Context, site Site, dir, previous, next string, entries []File) error {
	return s.publish(ctx, site, dir, previous, next, entries, len(entries), false)
}

// FinishScan only closes an uninterrupted generation. Its pages already
// contain the final rows, so no second upsert pass is necessary.
func (s *Store) FinishScan(ctx context.Context, site Site, dir, previous, next string, count int) error {
	return s.publish(ctx, site, dir, previous, next, nil, count, true)
}

func (s *Store) publish(ctx context.Context, site Site, dir, previous, next string, entries []File, count int, strict bool) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		s.art = nil
		var current string
		var wasComplete int
		err := tx.QueryRow("SELECT COALESCE((SELECT snapshot FROM directories WHERE site=sites.id AND path=?),''), COALESCE((SELECT complete FROM directories WHERE site=sites.id AND path=?),1) FROM sites WHERE id=? AND rev=?", dir, dir, site.ID, site.Rev).Scan(&current, &wasComplete)
		if err != nil {
			return err
		}
		if (strict || wasComplete != 0) && current != previous {
			return ErrRevision
		}
		_, err = tx.Exec(`INSERT INTO directories(site,path,snapshot,updated,count,complete) VALUES(?,?,?,?,?,1)
 ON CONFLICT(site,path) DO UPDATE SET snapshot=excluded.snapshot,updated=excluded.updated,count=excluded.count,complete=1`, site.ID, dir, next, time.Now().UTC().Format(time.RFC3339Nano), count)
		if err != nil {
			return err
		}
		stmt, err := tx.Prepare(`INSERT INTO files(id,site,parent,path,name,kind,size,modified,snapshot) VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(site,path) DO UPDATE SET
 rev=files.rev+(files.kind<>excluded.kind OR files.size IS NOT excluded.size OR files.modified IS NOT excluded.modified),
 kind=excluded.kind,size=excluded.size,modified=excluded.modified,snapshot=excluded.snapshot`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, f := range entries {
			if _, err = stmt.Exec(f.ID, site.ID, dir, f.Path, f.Name, f.Kind, f.Size, f.Modified, next); err != nil {
				return err
			}
		}
		if _, err = tx.Exec("DELETE FROM files WHERE site=? AND parent=? AND snapshot<>?", site.ID, dir, next); err != nil {
			return err
		}
		// Drop descendants of folders no longer present in this complete listing.
		prefix := strings.TrimSuffix(dir, "/") + "/"
		var hasDesc bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM directories WHERE site=? AND path<>? AND instr(path,?)=1)", site.ID, dir, prefix).Scan(&hasDesc); err != nil {
			return err
		}
		if hasDesc {
			if _, err = tx.Exec(`DELETE FROM directories AS d WHERE site=? AND path<>? AND instr(path,?)=1 AND NOT EXISTS
 (SELECT 1 FROM files f WHERE f.site=d.site AND f.parent=? AND f.kind='folder' AND (d.path=f.path OR instr(d.path,f.path||'/')=1))`, site.ID, dir, prefix, dir); err != nil {
				return err
			}
		}
		_, err = tx.Exec("UPDATE sites SET catalog_rev=catalog_rev+1 WHERE id=?", site.ID)
		return err
	})
}

const columns = "SELECT id,rev,site,path,name,kind,size,modified,EXISTS(SELECT 1 FROM records WHERE bucket='data:'||files.site||':favorites' AND records.id=files.path) FROM files "

func readFile(row interface{ Scan(...any) error }) (File, error) {
	var f File
	err := row.Scan(&f.ID, &f.Rev, &f.Site, &f.Path, &f.Name, &f.Kind, &f.Size, &f.Modified, &f.Favorite)
	return f, err
}
func (s *Store) File(ctx context.Context, id string) (File, error) {
	if err := s.acquire(ctx); err != nil {
		return File{}, err
	}
	defer func() { <-s.gate }()
	return readFile(s.queryRow(columns+"WHERE id=?", id))
}

type Query struct {
	Site, Dir, Text, Kind, Sort, Order string
	FoldersFirst, Search, GroupMedia   bool
	Offset, Limit                      int
}

func (s *Store) Query(ctx context.Context, q Query) ([]File, string, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, "", err
	}
	defer func() { <-s.gate }()
	var snapshot string
	where := "WHERE site=? AND parent=?"
	args := []any{q.Site, q.Dir}
	if q.Search {
		if err := s.queryRow("SELECT catalog_rev FROM sites WHERE id=?", q.Site).Scan(&snapshot); err != nil {
			return nil, "", err
		}
		where = "WHERE site=? AND instr(path,?)=1 AND instr(lower(name),lower(?))>0"
		args = []any{q.Site, strings.TrimSuffix(q.Dir, "/") + "/", q.Text}
		if q.Kind == "reading" {
			where += " AND (kind='book' OR (kind='document' AND lower(substr(name,-4)) IN ('.pdf','.txt')) OR (kind='document' AND lower(substr(name,-3))='.md'))"
		} else if q.Kind != "" {
			where += " AND kind=?"
			args = append(args, q.Kind)
		}
	} else if err := s.queryRow("SELECT snapshot FROM directories WHERE site=? AND path=?", q.Site, q.Dir).Scan(&snapshot); err != nil {
		return nil, "", err
	}
	order := " ORDER BY "
	if q.FoldersFirst {
		order += "(kind='folder') DESC, "
	}
	switch q.Sort {
	case "modified":
		order += "modified"
	case "size":
		order += "size"
	default:
		order += "name COLLATE NOCASE"
	}
	if q.Order == "desc" {
		order += " DESC"
	}
	if q.GroupMedia && !q.Search {
		// Cache only the ordered IDs and poster references. Favorites and
		// other volatile properties still come from the live SELECT.
		if err := s.groupMedia(q, snapshot, where+order+",path ASC", args); err != nil {
			return nil, "", err
		}
		if s.art.ids != nil {
			if q.Offset >= len(s.art.ids) {
				return []File{}, snapshot, nil
			}
			window := s.art.ids[q.Offset:min(len(s.art.ids), q.Offset+q.Limit+1)]
			where += " AND id IN (?" + strings.Repeat(",?", len(window)-1) + ")"
			for _, id := range window {
				args = append(args, id)
			}
			q.Offset = 0
		}
	}
	rows, err := s.query(columns+where+order+",path ASC LIMIT ? OFFSET ?", append(args, q.Limit+1, q.Offset)...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := []File{}
	for rows.Next() {
		f, err := readFile(rows)
		if err != nil {
			return nil, "", err
		}
		if q.GroupMedia && !q.Search {
			f.Poster = s.art.posters[f.ID]
		}
		out = append(out, f)
	}
	return out, snapshot, rows.Err()
}

func (s *Store) ByPath(ctx context.Context, site, p string) (File, error) {
	if err := s.acquire(ctx); err != nil {
		return File{}, err
	}
	defer func() { <-s.gate }()
	return readFile(s.queryRow(columns+"WHERE site=? AND path=?", site, p))
}

// Renamed preserves the ID on same-directory renames and moves its favorite
// in the same transaction. Directory enumeration reconciles the next snapshot.
func (s *Store) Renamed(ctx context.Context, f File, dst string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		s.art = nil
		result, err := tx.Exec("UPDATE files SET path=?,name=?,rev=rev+1 WHERE id=? AND rev=? AND path=?", dst, path.Base(dst), f.ID, f.Rev, f.Path)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return ErrRevision
		}
		bucket := "data:" + f.Site + ":favorites"
		result, err = tx.Exec("DELETE FROM records WHERE bucket=? AND id=?", bucket, f.Path)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return nil
		}
		if err = putValue(tx, bucket, dst, dst); err != nil {
			return err
		}
		if err = outbox(tx, "favorites", f.Path, f.Path, true, f.Site); err != nil {
			return err
		}
		return outbox(tx, "favorites", dst, dst, false, f.Site)
	})
}

// ForgetMount invalidates only the detached namespace. Names containing SQL
// wildcard characters are ordinary paths. Leave other file IDs untouched.
func (s *Store) ForgetMount(ctx context.Context, site, mount string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		s.art = nil
		if _, err := tx.Exec("DELETE FROM directories WHERE site=? AND (path=? OR instr(path,?||'/')=1)", site, mount, mount); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM files WHERE site=? AND path=?", site, mount); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE directories SET updated='',count=(SELECT count(*) FROM files WHERE site=? AND parent='/') WHERE site=? AND path='/'", site, site); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE sites SET catalog_rev=catalog_rev+1 WHERE id=?", site)
		return err
	})
}

// VideoLabels resolves original names and favorite status once for a filtered
// cinema query, even if a series has hundreds of individual files.
func (s *Store) VideoLabels(ctx context.Context, site string) (map[string]File, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer func() { <-s.gate }()
	rows, err := s.query(columns+"WHERE site=? AND kind='video'", site)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]File{}
	for rows.Next() {
		f, err := readFile(rows)
		if err != nil {
			return nil, err
		}
		out[f.ID] = f
	}
	return out, rows.Err()
}
