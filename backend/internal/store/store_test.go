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

func TestCancelledContextDoesNotPoisonStore(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "drive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 64; i++ {
		if err := s.Batch(ctx, Change{Bucket: "test", ID: string(rune('a' + i%26)), Value: i}); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{}, 32)
	for g := 0; g < 32; g++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for i := 0; i < 50; i++ {
				cctx, cancel := context.WithCancel(ctx)
				go cancel()
				_, _ = s.Settings(cctx)
				_, _ = All[int](cctx, s, "test")
				_, _ = s.Sites(cctx)
				cancel()
			}
		}()
	}
	for g := 0; g < 32; g++ {
		<-done
	}
	if _, err := s.Settings(ctx); err != nil {
		t.Fatalf("store connection poisoned after cancelled caller contexts: %v", err)
	}
	if _, err := s.Sites(ctx); err != nil {
		t.Fatalf("Sites failed after cancelled caller contexts: %v", err)
	}
	if err := s.Batch(ctx, Change{Bucket: "test", ID: "after", Value: 1}); err != nil {
		t.Fatalf("Batch failed after cancelled caller contexts: %v", err)
	}
}
