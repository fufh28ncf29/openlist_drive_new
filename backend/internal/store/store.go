package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"time"
)

//go:embed migrations/001.sql
var initial string

//go:embed migrations/002.sql
var catalog string

//go:embed migrations/003.sql
var records string

//go:embed migrations/004.sql
var perfIndexes string

var ErrRevision = errors.New("settings revision changed")

type Settings struct {
	Rev           string  `json:"rev"`
	DefaultSiteID *string `json:"defaultSiteId"`
	Parallel      int     `json:"parallel"`
	CacheBytes    string  `json:"cacheBytes"`
	LogLevel      string  `json:"logLevel"`
}

// Pin one connection so foreign_keys and busy_timeout cannot drift across a pool.
type Store struct {
	art  *mediaPage
	db   *sql.DB
	conn *sql.Conn
	gate chan struct{}
}

func Open(ctx context.Context, path string) (*Store, error) {
	name, err := driver()
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(name, path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, conn: conn, gate: make(chan struct{}, 1)}
	if err := s.setup(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) setup(ctx context.Context) error {
	for _, q := range []string{"PRAGMA busy_timeout=5000", "PRAGMA foreign_keys=ON"} {
		if _, err := s.conn.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	var mode string
	var fk int
	if err := s.conn.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return err
	}
	if err := s.conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		return err
	}
	if mode != "wal" || fk != 1 {
		return errors.New("SQLite requires WAL and foreign keys")
	}
	// WAL-safe performance tuning for large directories and progressive media scans.
	for _, q := range []string{"PRAGMA synchronous=NORMAL", "PRAGMA cache_size=-16384", "PRAGMA temp_store=MEMORY"} {
		_, _ = s.conn.ExecContext(ctx, q)
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		var v int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
			return err
		}
		if v == 0 {
			if _, err := tx.Exec(initial); err != nil {
				return err
			}
			v = 1
		}
		if v < 1 || v > 4 {
			return fmt.Errorf("unsupported schema version %d", v)
		}
		if err := tx.QueryRow("SELECT version FROM schema_migrations WHERE version=?", v).Scan(&v); err != nil {
			return err
		}
		if v == 1 {
			if _, err := tx.Exec(catalog); err != nil {
				return err
			}
			v = 2
		}
		if v == 2 {
			if _, err := tx.Exec(records); err != nil {
				return err
			}
			v = 3
		}
		if v == 3 {
			_, err := tx.Exec(perfIndexes)
			return err
		}
		return nil
	})
}

func (s *Store) Close() error { return errors.Join(s.conn.Close(), s.db.Close()) }

func (s *Store) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-s.gate
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Execute SQLite operations against context.Background once s.gate is held so
// an aborted HTTP request cannot trigger sqlite3_interrupt / ErrConnDone and
// permanently poison the single pinned connection.
func (s *Store) queryRow(query string, args ...any) *sql.Row {
	return s.conn.QueryRowContext(context.Background(), query, args...)
}

func (s *Store) query(query string, args ...any) (*sql.Rows, error) {
	return s.conn.QueryContext(context.Background(), query, args...)
}

func (s *Store) write(ctx context.Context, fn func(*sql.Tx) error) error {
	waitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := s.acquire(waitCtx); err != nil {
		return err
	}
	defer func() { <-s.gate }()
	tx, err := s.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Settings(ctx context.Context) (v Settings, err error) {
	if err = s.acquire(ctx); err != nil {
		return
	}
	defer func() { <-s.gate }()
	err = s.queryRow("SELECT rev, default_site, parallel, cache_bytes, log_level FROM settings WHERE id=1").
		Scan(&v.Rev, &v.DefaultSiteID, &v.Parallel, &v.CacheBytes, &v.LogLevel)
	return
}

// Compare-and-swap in SQL, even if an HTTP precondition has already been checked.
func (s *Store) Save(ctx context.Context, v Settings) (Settings, error) {
	rev, err := strconv.ParseInt(v.Rev, 10, 64)
	if err != nil {
		return Settings{}, ErrRevision
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec("UPDATE settings SET rev=rev+1, default_site=?, parallel=?, cache_bytes=?, log_level=? WHERE id=1 AND rev=?", v.DefaultSiteID, v.Parallel, v.CacheBytes, v.LogLevel, rev)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrRevision
		}
		return outbox(tx, "preferences", "settings", Preferences{v.Parallel, v.CacheBytes}, false, "")
	})
	if err != nil {
		return Settings{}, err
	}
	v.Rev = strconv.FormatInt(rev+1, 10)
	return v, nil
}
