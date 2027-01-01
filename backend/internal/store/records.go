package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// Changes in one batch are committed together, including outbox and cursor updates.
type Change struct {
	Bucket, ID string
	Value      any
}

func (s *Store) Batch(ctx context.Context, changes ...Change) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		for _, c := range changes {
			if err := publishEdit(tx, c); err != nil {
				return err
			}
			if c.Value == nil {
				if _, err := tx.Exec("DELETE FROM records WHERE bucket=? AND id=?", c.Bucket, c.ID); err != nil {
					return err
				}
				continue
			}
			raw, err := json.Marshal(c.Value)
			if err != nil {
				return err
			}
			if _, err = tx.Exec("INSERT OR REPLACE INTO records(bucket,id,body) VALUES(?,?,?)", c.Bucket, c.ID, raw); err != nil {
				return err
			}
		}
		return nil
	})
}
func (s *Store) Load(ctx context.Context, bucket, id string, v any) error {
	if err := s.acquire(ctx); err != nil {
		return err
	}
	defer func() { <-s.gate }()
	var b []byte
	if err := s.queryRow("SELECT body FROM records WHERE bucket=? AND id=?", bucket, id).Scan(&b); err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func All[T any](ctx context.Context, s *Store, bucket string) ([]T, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer func() { <-s.gate }()
	rows, err := s.query("SELECT body FROM records WHERE bucket=? ORDER BY id", bucket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []T{}
	for rows.Next() {
		var b []byte
		var v T
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

// LocalProgress checkpoints frequent player ticks between replicated updates.
func (s *Store) LocalProgress(ctx context.Context, id string, v any) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		return putValue(tx, "media:progress", id, v)
	})
}

// FileRecords loads a site's matching extensions in one pass, without
// querying the same file table once per episode.
func FileRecords[T any](ctx context.Context, s *Store, site, bucket string) (map[string]T, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer func() { <-s.gate }()
	rows, err := s.query("SELECT r.id,r.body FROM records r JOIN files f ON f.id=r.id WHERE r.bucket=? AND f.site=?", bucket, site)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]T{}
	for rows.Next() {
		var id string
		var b []byte
		var v T
		if err := rows.Scan(&id, &b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

// RecordsByID looks up only the current library's keys, including subscriptions
// that do not have a row in files. Keep below SQLite's host parameter limit.
func RecordsByID[T any](ctx context.Context, s *Store, bucket string, ids []string) (map[string]T, error) {
	out := map[string]T{}
	for len(ids) > 0 {
		n := min(400, len(ids))
		args := []any{bucket}
		for _, id := range ids[:n] {
			args = append(args, id)
		}
		ids = ids[n:]
		if err := s.acquire(ctx); err != nil {
			return nil, err
		}
		err := func() error {
			defer func() { <-s.gate }()
			rows, err := s.query("SELECT id,body FROM records WHERE bucket=? AND id IN (?"+strings.Repeat(",?", n-1)+")", args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				var raw []byte
				var v T
				if err := rows.Scan(&id, &raw); err != nil {
					return err
				}
				if err := json.Unmarshal(raw, &v); err != nil {
					return err
				}
				out[id] = v
			}
			return rows.Err()
		}()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
