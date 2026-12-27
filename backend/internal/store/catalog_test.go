//go:build !openlist_embedded

package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestUpgradeAndPublish(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "drive.db")
	old, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.Exec(initial); err != nil {
		t.Fatal(err)
	}
	if _, err = old.Exec("UPDATE settings SET parallel=17"); err != nil {
		t.Fatal(err)
	}
	old.Close()
	db, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v, err := db.Settings(ctx); err != nil || v.Parallel != 17 {
		t.Fatal("lost old settings", err)
	}
	s, err := db.SaveSite(ctx, Site{ID: "s", Name: "demo", Base: "https://example.invalid"}, false)
	if err != nil {
		t.Fatal(err)
	}
	entries := []File{{ID: "a", Name: "A", Path: "/A", Kind: "folder"}}
	if err = db.Publish(ctx, s, "/", "", "1", entries); err != nil {
		t.Fatal(err)
	}
	if err = db.Publish(ctx, s, "/", "", "late", nil); !errors.Is(err, ErrRevision) {
		t.Fatal("late publication", err)
	}
	if err = db.Publish(ctx, s, "/A", "", "2", []File{{ID: "b", Name: "B", Path: "/A/B", Kind: "photo"}}); err != nil {
		t.Fatal(err)
	}
	entries[0].ID = "random"
	if err = db.Publish(ctx, s, "/", "1", "3", entries); err != nil {
		t.Fatal(err)
	}
	if _, err = db.File(ctx, "a"); err != nil {
		t.Fatal("identity changed", err)
	}
	if err = db.Publish(ctx, s, "/", "3", "4", nil); err != nil {
		t.Fatal(err)
	}
	if _, err = db.File(ctx, "b"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("orphan file", err)
	}
}
