//go:build !openlist_embedded

package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	c "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/cinema"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
)

func (f *fixture) libraryOf(kind string) photos.Library {
	var l photos.Library
	f.call("POST", "/libraries", fmt.Sprintf(`{"root":{"siteId":%q,"path":"/"},"kind":%q,"recursive":true,"exclude":["ignored*"]}`, f.site, kind), 201, &l)
	return l
}
func (f *fixture) cinemaList(lib string) []c.Title {
	var list struct{ Items []c.Title }
	f.call("GET", "/cinema/titles?libraryId="+lib, "", 200, &list)
	return list.Items
}
func (f *fixture) planFor(lib string) *jobs.PlanRef {
	j := f.run("/cinema/plans", fmt.Sprintf(`{"libraryId":%q}`, lib))
	if j.Plan == nil {
		f.t.Fatal("plan reference absent")
	}
	return j.Plan
}
func (f *fixture) scanMovie(l photos.Library) {
	f.run("/libraries/"+l.ID+"/scans", `{"mode":"full","refreshMetadata":true}`)
}
func TestCinemaFlow(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var defaults c.Settings
	f.call("GET", "/cinema/settings?siteId="+f.site, "", 200, &defaults)
	if defaults.Auto || defaults.Write || len(defaults.Providers) != 0 {
		t.Fatal("unsafe defaults")
	}
	l := f.libraryOf("movies")
	const base = "Example.Film.2020.1080p"
	for ext, body := range map[string]string{".mkv": "original", ".zh.srt": "subtitle", "-poster.jpg": "cover", ".nfo": "<movie><title>Local</title><year>2020</year><plot>story</plot><genre>test</genre></movie>"} {
		mustWrite(t, f.remote, base+ext, body)
	}
	f.scanMovie(l)
	titles := f.cinemaList(l.ID)
	if len(titles) != 1 || titles[0].Name != "Local" || titles[0].Poster == nil || titles[0].Summary != "story" {
		t.Fatal(titles)
	}
	var hits struct{ Items []c.Title }
	f.call("GET", "/cinema/titles?libraryId="+l.ID+"&category=all&q=1080p", "", 200, &hits)
	if len(hits.Items) != 1 || hits.Items[0].Name != "Local" {
		t.Fatal("original filename did not find locally named movie", hits)
	}
	f.call("GET", "/cinema/titles?libraryId="+l.ID+"&category=series", "", 200, &hits)
	if len(hits.Items) != 0 {
		t.Fatal("wrong category", hits)
	}
	v := titles[0]
	fid := v.Files[0]
	route := "/cinema/titles/" + v.ID
	patch := func(code int) {
		q := req(f.app.Info, "PATCH", route, `{"name":"Corrected"}`)
		q.Header.Set("If-Match", strconv.Quote(v.Rev))
		check(t, q, code)
	}
	patch(200)
	patch(412)
	f.call("PUT", "/cinema/watched/"+fid, `{"watched":true}`, 200, nil)
	var seen c.Watched
	f.call("GET", "/cinema/watched/"+fid, "", 200, &seen)
	if !seen.Watched || seen.Rev != "1" {
		t.Fatal(seen)
	}
	p := f.planFor(l.ID)
	planURL := "/cinema/plans/" + p.ID
	var rows struct{ Items []c.Rename }
	f.call("GET", planURL, "", 200, &rows)
	if len(rows.Items) != 4 {
		t.Fatal(rows)
	}
	mustRead(t, f.remote, base+".mkv", "original")
	f.call("POST", planURL+"/apply", `{"rev":"wrong","scrape":true,"writeback":false}`, 409, nil)
	apply := func(key string, code int) jobs.Job {
		q := req(f.app.Info, "POST", planURL+"/apply", fmt.Sprintf(`{"rev":%q,"scrape":true,"writeback":false}`, p.Rev))
		q.Header.Set("Idempotency-Key", key)
		b, _ := check(t, q, code)
		var j jobs.Job
		_ = json.Unmarshal(b, &j)
		return j
	}
	j := apply("apply", 202)
	f.wait(j.ID)
	if apply("apply", 202).ID != j.ID {
		t.Fatal("duplicate")
	}
	apply("another", 409)
	const dst = "Corrected (2020)"
	mustRead(t, f.remote, dst+".mkv", "original")
	mustRead(t, f.remote, dst+".zh.srt", "subtitle")
	mustRead(t, f.remote, dst+"-poster.jpg", "cover")
	f.run("/cinema/scrape", fmt.Sprintf(`{"fileIds":[%q],"providers":[],"overwrite":true}`, fid))
	f.restart()
	f.call("GET", route, "", 200, &v)
	if v.Name != "Corrected" || !v.Watched || v.Files[0] != fid {
		t.Fatal(v)
	}
	f.run("/cinema/writeback", fmt.Sprintf(`{"fileIds":[%q],"kinds":["nfo"],"overwrite":true}`, fid))
	b, err := os.ReadFile(filepath.Join(f.remote, dst+".nfo"))
	if err != nil {
		t.Fatal(err)
	}
	n, e := c.Decode(b)
	if e != nil || n.Title != "Corrected" || n.Plot != "story" {
		t.Fatal(e, n)
	}
	f.call("POST", "/cinema/writeback", fmt.Sprintf(`{"fileIds":[%q],"kinds":["../bad"],"overwrite":true}`, fid), 422, nil)
}
func TestCinemaSeriesAuto(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	l := f.libraryOf("series")
	f.call("PUT", "/cinema/settings/"+f.site, `{"providers":[],"language":"zh-CN","moviePattern":"{title} ({year})","episodePattern":"{title} - S{season}E{episode}","autoOrganize":true,"writeback":true}`, 200, nil)
	for _, ep := range []string{"S02E03", "S01E02", "S01E01"} {
		mustWrite(t, f.remote, "Series."+ep+".720p.mp4", ep)
	}
	f.scanMovie(l)
	list := f.cinemaList(l.ID)
	if len(list) != 1 || len(list[0].Files) != 3 {
		t.Fatal(list)
	}
	var eps struct{ Items []c.Episode }
	f.call("GET", "/cinema/titles/"+list[0].ID+"/episodes?season=1", "", 200, &eps)
	if len(eps.Items) != 2 || eps.Items[0].Number != 1 || eps.Items[1].Number != 2 {
		t.Fatal(eps)
	}
	mustRead(t, f.remote, "Series - S01E02.mp4", "S01E02")
	if _, e := os.Stat(filepath.Join(f.remote, "Series - S01E01.nfo")); e != nil {
		t.Fatal(e)
	}
}
func TestCinemaConflictAndPersonal(t *testing.T) {
	for _, kind := range []string{"personal", "movies"} {
		t.Run(kind, func(t *testing.T) {
			f := fixtureAt(t, t.TempDir())
			l := f.libraryOf(kind)
			mustWrite(t, f.remote, "Demo.2020.mp4", "file")
			f.scanMovie(l)
			id := f.cinemaList(l.ID)[0].Files[0]
			if kind == "personal" {
				f.call("POST", "/cinema/scrape", fmt.Sprintf(`{"fileIds":[%q],"providers":["imdb"],"overwrite":true}`, id), 403, nil)
				f.call("POST", "/cinema/plans", fmt.Sprintf(`{"libraryId":%q}`, l.ID), 403, nil)
				return
			}
			p := f.planFor(l.ID)
			mustWrite(t, f.remote, "Demo.2020.mp4", "new bytes")
			f.run("/index/scans", fmt.Sprintf(`{"siteId":%q,"path":"/","recursive":true,"mode":"full"}`, f.site))
			apply := func() {
				f.call("POST", "/cinema/plans/"+p.ID+"/apply", fmt.Sprintf(`{"rev":%q,"scrape":false,"writeback":false}`, p.Rev), 409, nil)
			}
			apply()
			mustWrite(t, f.remote, "Demo (2020).mp4", "already here")
			p = f.planFor(l.ID)
			apply()
			mustRead(t, f.remote, "Demo (2020).mp4", "already here")
			mustRead(t, f.remote, "Demo.2020.mp4", "new bytes")
		})
	}
}

func TestCinemaCompensation(t *testing.T) {
	f := fixtureWithRenameFault(t, t.TempDir(), "/Demo.2021.zh.srt")
	l := f.libraryOf("movies")
	mustWrite(t, f.remote, "Demo.2021.mp4", "original")
	mustWrite(t, f.remote, "Demo.2021.zh.srt", "subtitle")
	plan := f.planFor(l.ID)
	var j jobs.Job
	f.call("POST", "/cinema/plans/"+plan.ID+"/apply", fmt.Sprintf(`{"rev":%q,"scrape":true,"writeback":true}`, plan.Rev), 202, &j)
	for i := 0; i < 400; i++ {
		f.call("GET", "/jobs/"+j.ID, "", 200, &j)
		if j.State == "partial" || j.State == "failed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if j.State != "partial" && j.State != "failed" {
		t.Fatal(j)
	}
	var res struct{ Items []jobs.Result }
	f.call("GET", "/jobs/"+j.ID+"/results", "", 200, &res)
	if len(res.Items) != 3 || res.Items[2].Outcome != "rolledBack" {
		t.Fatal(res)
	}
	mustRead(t, f.remote, "Demo.2021.mp4", "original")
	mustRead(t, f.remote, "Demo.2021.zh.srt", "subtitle")
	if entries, e := os.ReadDir(f.remote); e != nil || len(entries) != 2 {
		t.Fatal(entries, e)
	}
}
func TestCinemaExpired(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	l := f.libraryOf("movies")
	mustWrite(t, f.remote, "Movie.2020.mp4", "v")
	ref := f.planFor(l.ID)
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(f.home, "drive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var plan c.Plan
	if err = db.Load(ctx, "cinema-plans", ref.ID, &plan); err != nil {
		t.Fatal(err)
	}
	if left := time.Until(plan.Expires); left < 29*time.Minute || left > 30*time.Minute {
		t.Fatal(left)
	}
	plan.Expires = time.Now().Add(-time.Second)
	if err = db.Batch(ctx, store.Change{Bucket: "cinema-plans", ID: ref.ID, Value: plan}); err != nil {
		t.Fatal(err)
	}
	url := "/cinema/plans/" + ref.ID
	f.call("GET", url, "", 410, nil)
	f.call("POST", url+"/apply", fmt.Sprintf(`{"rev":%q,"scrape":false,"writeback":false}`, ref.Rev), 410, nil)
	mustRead(t, f.remote, "Movie.2020.mp4", "v")
}

func TestCinemaArtwork(t *testing.T) {
	file := os.Getenv("DRIVE_CINEMA_VIDEO")
	if file == "" {
		t.Skip("requires generated clip and FFmpeg")
	}
	clip, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	f := fixtureAt(t, t.TempDir())
	l := f.libraryOf("movies")
	mustWrite(t, f.remote, "Sample.2025.mp4", string(clip))
	f.scanMovie(l)
	id := f.cinemaList(l.ID)[0].Files[0]
	f.run("/cinema/writeback", fmt.Sprintf(`{"fileIds":[%q],"kinds":["poster","thumb","nfo"],"overwrite":false}`, id))
	for _, suffix := range []string{"-poster.jpg", "-thumb.jpg"} {
		b, err := os.ReadFile(filepath.Join(f.remote, "Sample.2025"+suffix))
		if err != nil || len(b) < 3 || b[0] != 255 || b[1] != 216 {
			t.Fatalf("bad JPEG %q %v", suffix, err)
		}
	}
	if f.cinemaList(l.ID)[0].Poster == nil {
		t.Fatal("generated poster is not indexed")
	}
}

func TestPersonalVideoLocalWriteback(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	l := f.libraryOf("personal")
	mustWrite(t, f.remote, "FamilyTrip.mp4", "video-bytes")
	mustWrite(t, f.remote, "Ambiguous.mp4", "video-a")
	mustWrite(t, f.remote, "Ambiguous.mkv", "video-b")
	f.scanMovie(l)
	list := f.cinemaList(l.ID)
	var tripID, ambID string
	for _, item := range list {
		if item.Name == "FamilyTrip" {
			tripID = item.Files[0]
		} else if item.Name == "Ambiguous" && ambID == "" {
			ambID = item.Files[0]
		}
	}
	if tripID == "" || ambID == "" {
		t.Fatalf("missing scanned personal items: %+v", list)
	}
	f.run("/cinema/writeback", fmt.Sprintf(`{"fileIds":[%q,%q],"kinds":["nfo"],"overwrite":false}`, tripID, ambID))
	raw, err := os.ReadFile(filepath.Join(f.remote, "FamilyTrip.nfo"))
	if err != nil {
		t.Fatalf("expected FamilyTrip.nfo to be written: %v", err)
	}
	if !strings.Contains(string(raw), "<title>FamilyTrip</title>") || !strings.Contains(string(raw), "<tag>个人视频</tag>") {
		t.Fatalf("unexpected personal NFO content: %s", string(raw))
	}
	if _, err := os.Stat(filepath.Join(f.remote, "Ambiguous.nfo")); !os.IsNotExist(err) {
		t.Fatalf("expected Ambiguous.nfo to be skipped due to same-stem ambiguity, got err=%v", err)
	}
}

func TestCinemaMetadataPlanAndConflictingGroup(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	l := f.libraryOf("movies")
	mustWrite(t, f.remote, "Unknown.mp4", "original")
	mustWrite(t, f.remote, "Unknown.nfo", "<movie><title>本地片名</title><year>2024</year></movie>")
	mustWrite(t, f.remote, "Unknown.zh.srt", "subtitle")
	mustWrite(t, f.remote, "Keep.2022.mkv", "keep")
	mustWrite(t, f.remote, "Keep.2022.en.srt", "do not move")
	mustWrite(t, f.remote, "Keep (2022).en.srt", "conflict")
	f.scanMovie(l)
	p := f.planFor(l.ID)
	url := "/cinema/plans/" + p.ID
	var rows struct{ Items []c.Rename }
	f.call("GET", url, "", 200, &rows)
	found := false
	for _, r := range rows.Items {
		if r.From.Path == "/Unknown.mp4" {
			found = r.Basis == "nfo" && r.To.Path == "/本地片名 (2024).mp4" && r.Conflict == ""
		}
	}
	if !found {
		t.Fatal(rows)
	}
	mustRead(t, f.remote, "Unknown.mp4", "original")
	f.run(url+"/apply", fmt.Sprintf(`{"rev":%q,"scrape":true,"writeback":false,"skipConflicts":true}`, p.Rev))
	mustRead(t, f.remote, "本地片名 (2024).mp4", "original")
	mustRead(t, f.remote, "本地片名 (2024).zh.srt", "subtitle")
	mustRead(t, f.remote, "Keep.2022.mkv", "keep")
	mustRead(t, f.remote, "Keep.2022.en.srt", "do not move")
	mustRead(t, f.remote, "Keep (2022).en.srt", "conflict")
	p = f.planFor(l.ID)
	f.run("/cinema/plans/"+p.ID+"/apply", fmt.Sprintf(`{"rev":%q,"scrape":true,"writeback":false,"metadataOnly":true}`, p.Rev))
	mustRead(t, f.remote, "Keep.2022.mkv", "keep")
}
