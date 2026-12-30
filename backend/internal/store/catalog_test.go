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

func TestGroupingAcrossPagesKeepsRawFiles(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "drive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	site, err := db.SaveSite(ctx, Site{ID: "s", Name: "demo", Base: "https://example.invalid"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var files []File
	for name, kind := range map[string]string{
		"A.MP4": "video", "a.NFO": "other", "a-poster.jpg": "photo",
		"a.png": "photo", "B.mp4": "video", "B.jpg": "photo", "notes.nfo": "other", "poster.jpg": "photo",
	} {
		files = append(files, File{ID: name, Name: name, Path: "/" + name, Kind: kind})
	}
	if err = db.Publish(ctx, site, "/", "", "v1", files); err != nil {
		t.Fatal(err)
	}
	q := Query{Site: site.ID, Dir: "/", GroupMedia: true, Limit: 1}
	for i, name := range []string{"A.MP4", "B.jpg", "B.mp4", "notes.nfo", "poster.jpg"} {
		q.Offset = i
		rows, _, err := db.Query(ctx, q)
		if err != nil || len(rows) == 0 || rows[0].Name != name || (i == 4 && len(rows) != 1) {
			t.Fatal(i, rows, err)
		}
		if i == 0 && (rows[0].Poster == nil || rows[0].Poster.Name != "a-poster.jpg") || i > 0 && rows[0].Poster != nil {
			t.Fatal(rows[0])
		}
	}
	if rows, _, err := db.Query(ctx, Query{Site: site.ID, Dir: "/", Limit: 10}); err != nil || len(rows) != len(files) {
		t.Fatal("grouping changed the raw index", len(rows), err)
	}
}
