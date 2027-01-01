package cinema

import (
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"slices"
	"testing"
)

func TestNaming(t *testing.T) {
	s := Defaults("s")
	for name, want := range map[string]string{"The.Matrix.1999.1080p.mkv": "The Matrix (1999)", "三体.S02E03.WEB-DL.mkv": "三体 - S02E03", "三体.第2季第3集.mp4": "三体 - S02E03", "The Matrix (1999).mkv": "The Matrix (1999)"} {
		if got := Parse(name).Target(s.Input); got != want {
			t.Errorf("%s -> %q", name, got)
		}
	}
	if !Parse("Show.S01E02E03.mkv").Ambiguous {
		t.Error("multi")
	}
	a := store.File{ID: "a", Name: "Demo.2021.mkv", Path: "/Demo.2021.mkv"}
	b := store.File{ID: "s", Name: "Demo.2021.zh.srt", Path: "/Demo.2021.zh.srt"}
	d := map[string][]store.File{"/": {a, b}}
	p := Preview("lib", "1", s, []store.File{a}, d)
	if !p.Safe() || len(p.Rows) != 2 || p.Rows[1].To.Path != "/Demo (2021).zh.srt" {
		t.Fatal(p)
	}
	d["/"] = append(d["/"], store.File{ID: "x", Path: "/demo (2021).mkv", Name: "demo (2021).mkv"})
	if Preview("lib", "1", s, []store.File{a}, d).Safe() {
		t.Fatal("collision")
	}
}
func TestLocked(t *testing.T) {
	r := Record{Title: Title{External: map[string]string{}}}
	name := "A & B"
	r.Edit(Patch{Name: &name})
	r.Merge(NFO{Title: "C", Year: 2021, Genres: []string{"film"}}, nil, true)
	raw, e := r.Encode("id")
	if e != nil {
		t.Fatal(e)
	}
	n, e := Decode(raw)
	if e != nil || n.Title != name || !slices.Contains(r.Locked, "name") || n.Year != 2021 {
		t.Fatal(e, n)
	}
}

func TestRegionalEpisodesAndCandidateReview(t *testing.T) {
	for name, want := range map[string]string{"长夜第2季第03集.1080p.mkv": "长夜 - S02E03", "长夜第12集.mp4": "长夜 - S01E12", "Series.EP05.mp4": "Series - S01E05"} {
		if got := Parse(name).Target(Defaults("s").Input); got != want {
			t.Errorf("%s -> %q, want %q", name, got, want)
		}
	}
	a := Match{Candidate: Candidate{Provider: "tmdb", External: "movie:2", Year: 2022, Score: 0.85}}
	b := a
	b.External = "tv:3"
	if v, _ := Pick([]Match{a, b}, false, false); v != nil {
		t.Fatal("automatic write on uncertain year")
	}
	if v, reason := Pick([]Match{a, b}, true, true); v == nil || v.External != "tv:3" || reason != "review_year" {
		t.Fatal("did not isolate the series for review")
	}
	b.External = "movie:4"
	if v, reason := Pick([]Match{a, b}, false, true); v != nil || reason != "multiple" {
		t.Fatal("ambiguous candidate should require manual selection")
	}
}
