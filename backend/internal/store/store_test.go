//go:build !openlist_embedded

package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestMigrationAndCAS(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "drive.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Settings(ctx)
	if err != nil || v.Rev != "1" {
		t.Fatal(v, err)
	}
	v.Parallel = 8
	if _, err := s.Save(ctx, v); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(ctx, v); !errors.Is(err, ErrRevision) {
		t.Fatal(err)
	}
	fail := errors.New("abort")
	if err := s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE settings SET parallel=3"); err != nil {
			return err
		}
		return fail
	}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err = s.Settings(ctx)
	if err != nil || v.Rev != "2" || v.Parallel != 8 {
		t.Fatal(v, err)
	}
}
