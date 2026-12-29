//go:build !openlist_embedded

package runtime_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	b "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func writeSampleEPUB(t *testing.T, dir, name, ch2Body string) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	files := map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/content.opf"/></rootfiles></container>`,
		"OPS/content.opf": `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf">
  <metadata><title>旅途书稿</title><creator>测试作者</creator></metadata>
  <manifest>
    <item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="ch2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref id="sp1" idref="c1"/>
    <itemref id="sp2" idref="c2"/>
  </spine>
</package>`,
		"OPS/ch1.xhtml": `<html><head><title>第一章</title></head><body><h1>第一章 启程</h1><p id="p1">清晨出发。</p></body></html>`,
		"OPS/ch2.xhtml": ch2Body,
	}
	for k, v := range files {
		w, err := z.Create(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestProfileGlassCFIResolutionDuplicateScopesAndRestart(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	ch2Original := `<html><head><title>第二章</title></head><body><h2>第二章 湖畔</h2><p id="intro">山谷里的风吹过湖面，夜色渐浓。</p></body></html>`
	writeSampleEPUB(t, f.remote, "Travel.epub", ch2Original)
	mustWrite(t, f.remote, "Notes.txt", "第一章\n普通文本")

	// Create books library on "/" and scan so Travel.epub and Notes.txt are indexed and in Books center.
	booksLib := f.libraryOf("books")
	f.scanMovie(booksLib)
	var catalog struct{ Items []b.Book }
	f.call("GET", "/books?libraryId="+booksLib.ID, "", 200, &catalog)
	var epubID string
	for _, item := range catalog.Items {
		if item.Format == "epub" {
			epubID = item.ID
		}
	}
	if epubID == "" {
		t.Fatalf("expected Travel.epub in books catalog: %+v", catalog.Items)
	}

	glassArchive := map[string]any{
		"format": "glass-profile-v1",
		"profile": map[string]any{
			"source":  "Glass legacy-site",
			"skipped": 2,
			"entries": []map[string]any{
				// Confirmed EPUB CFI progress -> chapter 2, offset inside <p id="intro">.
				{"scope": "progress", "key": "/Travel.epub", "value": map[string]any{
					"cfi": "epubcfi(/6/4[sp2]!/4/4[intro]/1:5)", "completed": false,
				}},
				// Confirmed EPUB CFI range highlight -> chapter 2, "山谷里的风吹过湖面".
				{"scope": "highlights", "key": "glassmark1:/Travel.epub", "value": map[string]any{
					"cfi": "epubcfi(/6/4[sp2]!/4/4[intro],/1:0,/1:9)", "quote": "山谷里的风吹过湖面", "note": "旧书签备注", "color": "yellow",
				}},
				// Unconfirmed CFI pointing to chapter 99 -> MUST be skipped (unconfirmed_cfi), never written!
				{"scope": "highlights", "key": "badchap:/Travel.epub", "value": map[string]any{
					"cfi": "epubcfi(/6/198!/4/2/1:0)", "note": "不应写入",
				}},
				// CFI pointing to a non-EPUB file -> MUST be skipped (unsupported_format)!
				{"scope": "highlights", "key": "txtcfi:/Notes.txt", "value": map[string]any{
					"cfi": "epubcfi(/6/2!/4/2/1:0)", "note": "文本不能猜",
				}},
				// CFI pointing to an unindexed file -> MUST be skipped (unindexed)!
				{"scope": "highlights", "key": "missing:/Missing.epub", "value": map[string]any{
					"cfi": "epubcfi(/6/2!/4/2/1:0)", "note": "未索引",
				}},
				// Duplicate library scope (books, "/") under a different key -> MUST be counted as duplicate_scope conflict!
				{"scope": "libraries", "key": "glassbooksdup", "value": map[string]any{
					"kind": "books", "root": map[string]any{"path": "/"}, "recursive": true, "exclude": []string{},
				}},
				// New distinct library scope (movies, "/Movies") -> added!
				{"scope": "libraries", "key": "glassmovies1", "value": map[string]any{
					"kind": "movies", "root": map[string]any{"path": "/Movies"}, "recursive": true, "exclude": []string{},
				}},
			},
		},
	}

	previewReq, err := json.Marshal(map[string]any{"siteId": f.site, "archive": glassArchive})
	if err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Source  string     `json:"source"`
		Omitted int        `json:"omitted"`
		Plan    store.Plan `json:"plan"`
	}
	f.call("POST", "/profile/preview", string(previewReq), 200, &preview)
	if preview.Omitted != 2 || preview.Plan.Added != 3 || preview.Plan.Conflicts != 1 || preview.Plan.Skipped != 3 {
		t.Fatalf("unexpected preview plan: %+v", preview)
	}
	if preview.Plan.Reasons["unconfirmed_cfi"] != 1 || preview.Plan.Reasons["unsupported_format"] != 1 || preview.Plan.Reasons["unindexed"] != 1 || preview.Plan.Reasons["duplicate_scope"] != 1 {
		t.Fatalf("unexpected preview reasons: %+v", preview.Plan.Reasons)
	}

	refreshRoot := func() {
		q := req(f.app.Info, "GET", "/files?siteId="+f.site+"&path=/", "")
		q.Header.Set("Cache-Control", "no-cache")
		check(t, q, 200)
	}

	// If the EPUB changes and is re-indexed before confirm, the old token must fail (412)!
	ch2Changed := `<html><head><title>第二章</title></head><body><h2>第二章 湖畔</h2><p id="intro">改写后的更长段落，山谷里的风吹过湖面，夜色渐浓。</p></body></html>`
	writeSampleEPUB(t, f.remote, "Travel.epub", ch2Changed)
	refreshRoot()
	staleRestore, _ := json.Marshal(map[string]any{"siteId": f.site, "archive": glassArchive, "token": preview.Plan.Token})
	f.call("POST", "/profile/restore", string(staleRestore), 412, nil)

	// Restore original EPUB, re-index, rescan books library, re-preview, and confirm restore.
	writeSampleEPUB(t, f.remote, "Travel.epub", ch2Original)
	refreshRoot()
	f.scanMovie(booksLib)
	f.call("POST", "/profile/preview", string(previewReq), 200, &preview)
	restoreReq, _ := json.Marshal(map[string]any{"siteId": f.site, "archive": glassArchive, "token": preview.Plan.Token})
	f.call("POST", "/profile/restore", string(restoreReq), 200, nil)

	// Simulated lost response retry with same token -> rejected (412), zero duplicate writes!
	f.call("POST", "/profile/restore", string(restoreReq), 412, nil)

	// Full runtime restart -> verify restored progress, CFI highlight, and non-duplicated libraries survive!
	f.restart()

	var ch2Text struct {
		Text string `json:"text"`
	}
	f.call("GET", "/books/"+epubID+"/chapters/2", "", 200, &ch2Text)
	ch2Runes := []rune(ch2Text.Text)

	var prog struct {
		Chapter string `json:"chapterId"`
		Offset  int    `json:"offset"`
		CFI     string `json:"cfi"`
	}
	f.call("GET", "/books/"+epubID+"/progress", "", 200, &prog)
	if prog.Chapter != "2" || prog.CFI != "epubcfi(/6/4[sp2]!/4/4[intro]/1:5)" || string(ch2Runes[prog.Offset:prog.Offset+4]) != "吹过湖面" {
		t.Fatalf("restored EPUB progress mismatch after restart: %+v text=%q", prog, ch2Text.Text)
	}

	var marks struct{ Items []b.Highlight }
	f.call("GET", "/books/"+epubID+"/highlights", "", 200, &marks)
	if len(marks.Items) != 1 || marks.Items[0].Chapter != "2" || marks.Items[0].Note != "旧书签备注" || marks.Items[0].CFI != "epubcfi(/6/4[sp2]!/4/4[intro],/1:0,/1:9)" || string(ch2Runes[*marks.Items[0].Start:*marks.Items[0].End]) != "山谷里的风吹过湖面" {
		t.Fatalf("restored EPUB highlights mismatch after restart: %+v", marks.Items)
	}

	var libs []struct {
		Kind string `json:"kind"`
	}
	f.call("GET", "/libraries?siteId="+f.site, "", 200, &libs)
	if len(libs) != 2 {
		t.Fatalf("expected 2 unique libraries (books + movies), got %+v", libs)
	}

	// Verify native highlight creation on EPUB automatically generates reversible CFI!
	var created b.Highlight
	f.call("POST", "/books/"+epubID+"/highlights", `{"chapterId":"1","start":0,"end":3,"note":"新建书签","quote":"第一章"}`, 201, &created)
	if created.CFI == "" || b.ValidateCFI(created.CFI) != nil {
		t.Fatalf("expected auto-computed reversible CFI on EPUB highlight, got %+v", created)
	}
	// Because we added a new highlight, atomic undo of the earlier restore does NOT touch it,
	// and still cleanly undoes the restored entries since none of those restored rows were mutated!
	f.call("POST", "/profile/undo", fmt.Sprintf(`{"siteId":%q}`, f.site), 200, nil)
	f.call("GET", "/books/"+epubID+"/highlights", "", 200, &marks)
	if len(marks.Items) != 1 || marks.Items[0].ID != created.ID {
		t.Fatalf("expected undo to remove only restored highlight while keeping new one, got %+v", marks.Items)
	}
}

func TestGlassConverterOutputImportsCleanlyIntoRuntime(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	script := filepath.Join("..", "..", "..", "packaging", "glass_profile.py")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("missing converter script: %v", err)
	}

	f := fixtureAt(t, t.TempDir())
	ch2 := `<html><head><title>第二章</title></head><body><h2>第二章 湖畔</h2><p id="intro">山谷里的风吹过湖面，夜色渐浓。</p></body></html>`
	writeSampleEPUB(t, f.remote, "Travel.epub", ch2)
	mustWrite(t, f.remote, "Guide.pdf", "%PDF-1.4\n%%EOF\n")
	mustWrite(t, f.remote, "Film.mkv", "video-bytes")
	f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, nil)

	work := t.TempDir()
	dbMeta := filepath.Join(work, "metadata.db")
	dbEngine := filepath.Join(work, "glass-engine.db")
	outDir := filepath.Join(work, "out")
	seedScript := `
import json, sqlite3, sys
meta_path, engine_path = sys.argv[1], sys.argv[2]
site_lo = "550e8400-e29b-41d4-a716-446655440000"
site_up = site_lo.upper()
c1 = sqlite3.connect(meta_path)
c1.executescript(f"""
PRAGMA journal_mode=WAL;
CREATE TABLE favorites(site_id, remote_path, added_at);
INSERT INTO favorites VALUES ('{site_up}', '/Travel.epub', 1);
CREATE TABLE photo_sources(id, site_id, remote_path, title);
INSERT INTO photo_sources VALUES ('ps1', '{site_up}', '/Photos', 'Photos');
CREATE TABLE gallery_settings(id INTEGER PRIMARY KEY, sources TEXT);
""")
c1.execute("INSERT INTO gallery_settings VALUES (1, ?)", (json.dumps([{"Id":"g1","SiteId":site_lo,"RemotePath":"/Photos/"}]),))
c1.commit()
c1.close()

c2 = sqlite3.connect(engine_path)
c2.executescript(f"""
PRAGMA journal_mode=WAL;
CREATE TABLE library_scopes(scope_id, site_id, root_path, kind);
INSERT INTO library_scopes VALUES ('sc1', '{site_lo}', '/Movies', 'movie'), ('sc2', '{site_lo}', '/', 'books');
CREATE TABLE book_highlights(id, site_id, remote_path, cfi, color, quote, note, chapter, created_at);
INSERT INTO book_highlights VALUES
  ('h1', '{site_lo}', '/Travel.epub', 'epubcfi(/6/4[sp2]!/4/4[intro],/1:0,/1:9)', 'yellow', '山谷里的风吹过湖面', '来自离线转换', '第二章', 10),
  ('h-bad', '{site_lo}', '/Travel.epub', 'epubcfi(/6/98!/4/2/1:0)', 'blue', 'bad', '越界章节', '', 11);
CREATE TABLE playback_progress(site_id, remote_path, kind, position_sec, duration_sec, cfi_or_page, bookmarks_json);
INSERT INTO playback_progress VALUES
  ('{site_lo}', '/Travel.epub', 'book', 0.4, 1.0, 'epubcfi(/6/4[sp2]!/4/4[intro]/1:5)', '[]'),
  ('{site_lo}', '/Guide.pdf', 'book', 0.5, 1.0, 'page:2', '[]'),
  ('{site_lo}', '/Film.mkv', 'video', 42.0, 120.0, '', '[]');
""")
c2.commit()
c2.close()
`
	if out, err := exec.Command(py, "-c", seedScript, dbMeta, dbEngine).CombinedOutput(); err != nil {
		t.Fatalf("seed synthetic Glass DBs failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(py, script, dbMeta, dbEngine, "--site", "550e8400-e29b-41d4-a716-446655440000", "--out", outDir, "--checkpointed").CombinedOutput(); err != nil {
		t.Fatalf("glass_profile.py failed: %v\n%s", err, out)
	}
	rawArchive, err := os.ReadFile(filepath.Join(outDir, "glass-profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	reqBody, err := json.Marshal(map[string]any{"siteId": f.site, "archive": json.RawMessage(rawArchive)})
	if err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Plan store.Plan `json:"plan"`
	}
	f.call("POST", "/profile/preview", string(reqBody), 200, &preview)
	// Added: 1 favorite + 3 unique libraries (photos, movies, books) + 3 progress (epub, pdf, mkv) + 1 confirmed highlight = 8!
	// Skipped: 1 unconfirmed_cfi (h-bad)!
	if preview.Plan.Added != 8 || preview.Plan.Skipped != 1 || preview.Plan.Reasons["unconfirmed_cfi"] != 1 {
		t.Fatalf("unexpected converter->runtime preview: %+v", preview.Plan)
	}
	restoreBody, _ := json.Marshal(map[string]any{"siteId": f.site, "archive": json.RawMessage(rawArchive), "token": preview.Plan.Token})
	f.call("POST", "/profile/restore", string(restoreBody), 200, nil)
	f.restart()
	var afterPreview struct {
		Plan store.Plan `json:"plan"`
	}
	f.call("POST", "/profile/preview", string(reqBody), 200, &afterPreview)
	if afterPreview.Plan.Added != 0 || afterPreview.Plan.Conflicts != 8 || afterPreview.Plan.Skipped != 1 {
		t.Fatalf("expected idempotent counts after restart: %+v", afterPreview.Plan)
	}
}
