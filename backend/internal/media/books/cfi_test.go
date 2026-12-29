package books

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"
)

func buildTestEPUB(t *testing.T, opf string, chapters map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	files := map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/content.opf"/></rootfiles></container>`,
		"OPS/content.opf":        opf,
	}
	for k, v := range chapters {
		files["OPS/"+k] = v
	}
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEPUBCFIRoundTripAndValidation(t *testing.T) {
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf">
  <metadata><title>Travel</title><creator>Author</creator></metadata>
  <manifest>
    <item id="ch1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="ch2" href="ch2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref id="sp1" idref="ch1"/>
    <itemref id="sp2" idref="ch2"/>
  </spine>
</package>`
	ch1 := `<html><head><title>First</title></head><body><h1>Chapter One</h1><p id="p1">Hello <em>brave</em> world!</p><script>ignored()</script></body></html>`
	ch2 := `<html><head><title>Second</title></head><body><h2>第二章</h2><p id="intro">山谷里的风吹过湖面🌊，夜色渐浓。</p><p>下一段文字。</p></body></html>`
	raw := buildTestEPUB(t, opf, map[string]string{"ch1.xhtml": ch1, "ch2.xhtml": ch2})

	_, parts, err := EPUB(raw)
	if err != nil || len(parts) != 2 {
		t.Fatalf("EPUB parse failed: %v %+v", err, parts)
	}
	idx, err := ParseEPUBIndex(raw)
	if err != nil {
		t.Fatalf("ParseEPUBIndex: %v", err)
	}

	// Verify DOM text extraction matches books.Text(body) identically across chapters.
	for _, part := range parts {
		got, err := idx.ChapterText(part.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got != part.Text {
			t.Fatalf("chapter %s text mismatch:\ngot:  %q\nwant: %q", part.ID, got, part.Text)
		}
	}

	// 1. Forward resolve point CFI with ID assertion & UTF-16 offset (including emoji surrogate pair).
	// Chapter 2 text: "第二章\n山谷里的风吹过湖面🌊，夜色渐浓。\n下一段文字。"
	// Inside <p id="intro">: "山谷里的风吹过湖面" = 9 UTF-16 units, "🌊" = 2 UTF-16 units (1 rune), "，" = at UTF-16 11 (rune 10).
	loc, err := idx.ResolveCFI("epubcfi(/6/4[sp2]!/4/4[intro]/1:11)")
	if err != nil {
		t.Fatalf("ResolveCFI CJK+emoji: %v", err)
	}
	ch2Runes := []rune(parts[1].Text)
	if loc.ChapterID != "2" || loc.Start != loc.End || string(ch2Runes[loc.Start:loc.Start+3]) != "，夜色" {
		t.Fatalf("unexpected resolved location: %+v slice=%q", loc, string(ch2Runes[loc.Start:min(len(ch2Runes), loc.Start+4)]))
	}

	// 2. Forward resolve range CFI (both comma-before-step and comma-before-offset forms).
	for _, rawCFI := range []string{
		"epubcfi(/6/4[sp2]!/4/4[intro],/1:0,/1:9)",
		"epubcfi(/6/4[sp2]!/4/4[intro]/1,:0,:9)",
		"epubcfi(/6/4[ch2]!/4/4[intro],/1:0,/1:9)", // idref assertion from legacy epub.js
	} {
		rLoc, err := idx.ResolveCFI(rawCFI)
		if err != nil {
			t.Fatalf("ResolveCFI %q: %v", rawCFI, err)
		}
		if rLoc.ChapterID != "2" || string(ch2Runes[rLoc.Start:rLoc.End]) != "山谷里的风吹过湖面" {
			t.Fatalf("range %q mismatch: %+v text=%q", rawCFI, rLoc, string(ch2Runes[rLoc.Start:rLoc.End]))
		}
	}

	// 3. Cross-paragraph range CFI inside Chapter 2.
	cross, err := idx.ResolveCFI("epubcfi(/6/4[sp2]!/4,/4/1:12,/6/1:3)")
	if err != nil {
		t.Fatalf("cross-paragraph CFI: %v", err)
	}
	if cross.ChapterID != "2" || string(ch2Runes[cross.Start:cross.End]) != "夜色渐浓。\n下一段" {
		t.Fatalf("cross-paragraph text mismatch: %+v %q", cross, string(ch2Runes[cross.Start:cross.End]))
	}

	// 4. Spine-only CFI (chapter start).
	spineOnly, err := idx.ResolveCFI("epubcfi(/6/2)")
	if err != nil || spineOnly.ChapterID != "1" || spineOnly.Start != 0 || spineOnly.End != 0 {
		t.Fatalf("spine-only CFI failed: %+v %v", spineOnly, err)
	}

	// 5. Reversible Chapter+Offset -> CFI -> Chapter+Offset round trip across inline elements, CJK & emoji.
	cases := []struct {
		ch    string
		start int
		end   int
		want  string
	}{
		{"1", 0, 7, "Chapter"},
		{"1", 12, 17, "Hello"},
		{"1", 18, 23, "brave"},
		{"1", 12, 30, "Hello brave world!"},
		{"2", 4, 14, "山谷里的风吹过湖面🌊"},
		{"2", 14, 14, ""},
		{"2", 15, 24, "夜色渐浓。\n下一段"},
	}
	for _, tc := range cases {
		cfi, err := idx.ChapterToCFI(tc.ch, tc.start, tc.end)
		if err != nil {
			t.Fatalf("ChapterToCFI(%s,%d,%d): %v", tc.ch, tc.start, tc.end, err)
		}
		back, err := idx.ResolveCFI(cfi)
		if err != nil {
			t.Fatalf("ResolveCFI(%q) after ChapterToCFI: %v", cfi, err)
		}
		if back.ChapterID != tc.ch || back.Start != tc.start || back.End != tc.end {
			t.Fatalf("round trip mismatch for (%s,%d,%d) via %q: got %+v", tc.ch, tc.start, tc.end, cfi, back)
		}
		partRunes := []rune(parts[0].Text)
		if tc.ch == "2" {
			partRunes = ch2Runes
		}
		if got := string(partRunes[back.Start:back.End]); got != tc.want {
			t.Fatalf("round trip quote mismatch: got %q want %q", got, tc.want)
		}
	}
}

func TestEPUBCFINonStandardSpineAndRejections(t *testing.T) {
	// OPF with spine as 2nd child element (/4 instead of /6).
	opf := `<package><manifest><item id="a" href="a.xhtml"/></manifest><spine><itemref id="s1" idref="a"/></spine></package>`
	raw := buildTestEPUB(t, opf, map[string]string{
		"a.xhtml": `<html><head><title>T</title></head><body><p id="p1">Alpha</p><script>secret()</script></body></html>`,
	})
	idx, err := ParseEPUBIndex(raw)
	if err != nil {
		t.Fatal(err)
	}
	// Correct package step /4 succeeds; guessed /6 must fail!
	loc, err := idx.ResolveCFI("epubcfi(/4/2[s1]!/4/2[p1]/1:2)")
	if err != nil || loc.ChapterID != "1" || loc.Start != 2 {
		t.Fatalf("expected non-standard spine /4 to resolve: %+v %v", loc, err)
	}
	if _, err = idx.ResolveCFI("epubcfi(/6/2[s1]!/4/2[p1]/1:2)"); !errors.Is(err, ErrUnconfirmedCFI) {
		t.Fatalf("must reject wrong package step /6 when spine is at /4: %v", err)
	}

	// Reject malformed, cross-spine, out-of-range, stripped-script, wrong-id, and surrogate-splitting CFIs.
	badCFIs := []string{
		"",
		"opaque",
		"epubcfi()",
		"epubcfi(/4/2!)",
		"epubcfi(/4,/2!/4/2/1:0,/4!/4/2/1:0)", // cross-spine range
		"epubcfi(/4/2!/4/2[]/1:0)",            // empty assertion
		"epubcfi(/4/4!/4/2/1:0)",              // chapter 2 does not exist
		"epubcfi(/4/2[missing]!/4/2/1:0)",     // unknown spine ID
		"epubcfi(/4/2!/2/2/1:0)",              // inside <head>, not <body>
		"epubcfi(/4/2!/4/4/1:0)",              // inside stripped <script>
		"epubcfi(/4/2!/4/2/1:99)",             // text offset past end
		"epubcfi(/4/2!/4/2[wrong]/1:0)",       // mismatched element ID
		"epubcfi(/4/2!/4/99/1:0)",             // non-existent child element
		"epubcfi(/4/2!/4/2/1:0~1.5)",          // temporal offset
		"epubcfi(/4/2!/4/2/1:0@50:50)",        // spatial offset
		"epubcfi(/4/2!/4/2,/1:4,/1:1)",        // end before start
	}
	for _, cfi := range badCFIs {
		if got, err := idx.ResolveCFI(cfi); err == nil {
			t.Fatalf("expected rejection for %q, got %+v", cfi, got)
		}
	}

	// Verify HighlightInput.Valid rejects invalid CFI or CFI paired with page.
	page := 1
	start, end := 0, 2
	if (HighlightInput{Page: &page, Start: &start, End: &end, CFI: "epubcfi(/4/2!/4/2/1:0)"}).Valid(nil) {
		t.Fatal("accepted CFI paired with page")
	}
	if (HighlightInput{Chapter: "1", Start: &start, End: &end, CFI: "not-a-cfi"}).Valid([]Part{{Chapter: Chapter{ID: "1"}, Text: "Alpha"}}) {
		t.Fatal("accepted malformed CFI")
	}
	if !(HighlightInput{Chapter: "1", Start: &start, End: &end, CFI: "epubcfi(/4/2!/4/2/1:0)"}).Valid([]Part{{Chapter: Chapter{ID: "1"}, Text: "Alpha"}}) {
		t.Fatal("rejected valid highlight with CFI")
	}
	if strings.Contains(loc.CanonicalCFI, "missing") {
		t.Fatal("unexpected canonical CFI")
	}
}
