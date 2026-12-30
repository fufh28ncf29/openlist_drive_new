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

func TestSidecarsGlassAndFolderPosters(t *testing.T) {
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
	// Root directory with a TV show folder and a movie folder.
	if err = db.Publish(ctx, site, "/", "", "v1", []File{
		{ID: "dir-show", Name: "Show", Path: "/Show", Kind: "folder"},
		{ID: "dir-movie", Name: "Movie", Path: "/Movie", Kind: "folder"},
	}); err != nil {
		t.Fatal(err)
	}
	// TV show root directory with NO direct video files: tvshow.nfo + artworks + Season 01 folder.
	if err = db.Publish(ctx, site, "/Show", "", "v2", []File{
		{ID: "s01", Name: "Season 01", Path: "/Show/Season 01", Kind: "folder"},
		{ID: "tv-nfo", Name: "tvshow.nfo", Path: "/Show/tvshow.nfo", Kind: "other"},
		{ID: "tv-poster", Name: "poster.jpg", Path: "/Show/poster.jpg", Kind: "photo"},
		{ID: "tv-fanart", Name: "fanart.jpg", Path: "/Show/fanart.jpg", Kind: "photo"},
		{ID: "tv-banner", Name: "banner.png", Path: "/Show/banner.png", Kind: "photo"},
		{ID: "tv-s01-poster", Name: "season01-poster.jpg", Path: "/Show/season01-poster.jpg", Kind: "photo"},
	}); err != nil {
		t.Fatal(err)
	}
	// Video folder with Glass / Emby / Synology sidecars including -thumbnail, _thumb, .vsmeta, fanart.
	if err = db.Publish(ctx, site, "/Movie", "", "v3", []File{
		{ID: "vid", Name: "Clip.mp4", Path: "/Movie/Clip.mp4", Kind: "video"},
		{ID: "nfo", Name: "Clip.nfo", Path: "/Movie/Clip.nfo", Kind: "other"},
		{ID: "thumb1", Name: "Clip-thumbnail.jpg", Path: "/Movie/Clip-thumbnail.jpg", Kind: "photo"},
		{ID: "thumb2", Name: "Clip_thumb.png", Path: "/Movie/Clip_thumb.png", Kind: "photo"},
		{ID: "fan1", Name: "Clip-fanart.jpg", Path: "/Movie/Clip-fanart.jpg", Kind: "photo"},
		{ID: "vsmeta", Name: "Clip.mp4.vsmeta", Path: "/Movie/Clip.mp4.vsmeta", Kind: "other"},
		{ID: "dirthumb", Name: "thumbnail.jpg", Path: "/Movie/thumbnail.jpg", Kind: "photo"},
	}); err != nil {
		t.Fatal(err)
	}
	// Verify TV show root hides all NFO and artwork even with zero direct videos.
	showRows, _, err := db.Query(ctx, Query{Site: site.ID, Dir: "/Show", GroupMedia: true, Limit: 20})
	if err != nil || len(showRows) != 1 || showRows[0].Name != "Season 01" {
		t.Fatalf("expected only Season 01 visible, got %+v err=%v", showRows, err)
	}
	// Verify video folder hides all sidecars and attaches thumbnail as poster.
	movieRows, _, err := db.Query(ctx, Query{Site: site.ID, Dir: "/Movie", GroupMedia: true, Limit: 20})
	if err != nil || len(movieRows) != 1 || movieRows[0].Name != "Clip.mp4" || movieRows[0].Poster == nil {
		t.Fatalf("expected only Clip.mp4 with poster, got %+v err=%v", movieRows, err)
	}
	// Verify root folder attaches Show/poster.jpg to Show folder and Movie/thumbnail.jpg to Movie folder.
	rootRows, _, err := db.Query(ctx, Query{Site: site.ID, Dir: "/", GroupMedia: true, Limit: 20})
	if err != nil || len(rootRows) != 2 {
		t.Fatalf("expected 2 root folders, got %+v err=%v", rootRows, err)
	}
	posters := map[string]string{}
	for _, r := range rootRows {
		if r.Poster != nil {
			posters[r.Name] = r.Poster.Name
		}
	}
	if posters["Show"] != "poster.jpg" || posters["Movie"] != "thumbnail.jpg" {
		t.Fatalf("unexpected folder posters: %+v", posters)
	}
	// Verify PublishPartial marks complete=false until full Publish marks complete=true.
	if err = db.PublishPartial(ctx, site, "/Large", "p1", []File{{ID: "f1", Name: "001.txt", Path: "/Large/001.txt", Kind: "other"}}, 10); err != nil {
		t.Fatal(err)
	}
	d, err := db.Directory(ctx, site.ID, "/Large")
	if err != nil || d.Complete {
		t.Fatalf("expected incomplete partial directory, got %+v err=%v", d, err)
	}
	if err = db.Publish(ctx, site, "/Large", "p1", "p2", []File{{ID: "f1", Name: "001.txt", Path: "/Large/001.txt", Kind: "other"}}); err != nil {
		t.Fatal(err)
	}
	d, err = db.Directory(ctx, site.ID, "/Large")
	if err != nil || !d.Complete {
		t.Fatalf("expected complete directory after Publish, got %+v err=%v", d, err)
	}
}
