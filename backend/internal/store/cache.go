package store

import (
	"context"
	"database/sql"
)

func (s *Store) ProbeBytes(ctx context.Context) (int64, error) {
	if err := s.acquire(ctx); err != nil {
		return 0, err
	}
	defer func() { <-s.gate }()
	var n int64
	err := s.conn.QueryRowContext(ctx, "SELECT COALESCE(SUM(length(body)),0) FROM records WHERE bucket='probe'").Scan(&n)
	return n, err
}
func (s *Store) ClearDerived(ctx context.Context, thumbs, metadata bool) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if thumbs {
			if _, err := tx.Exec("DELETE FROM records WHERE bucket='thumbs'"); err != nil {
				return err
			}
		}
		if metadata {
			if _, err := tx.Exec("DELETE FROM records WHERE bucket='probe'"); err != nil {
				return err
			}
		}
		return nil
	})
}
