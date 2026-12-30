//go:build !openlist_embedded

package runtime_test

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
)

func TestPhotoAlbum(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 96, 48)))
	mustWrite(t, f.remote, "Other.PNG", b.String())
	mustWrite(t, f.remote, "omit.mov", "omitted")
	for i := 0; i < 197; i++ {
		mustWrite(t, f.remote, fmt.Sprintf("A%03d.txt", i), "")
	}
	// Separate the two inputs across index pages (offsets 199 and 200).
	heic, mov := "unknown metadata", "motion"
	if source := os.Getenv("DRIVE_HEIC_FIXTURE"); source != "" {
		img, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		movie, err := os.ReadFile(os.Getenv("DRIVE_MOV_FIXTURE"))
		if err != nil {
			t.Fatal(err)
		}
		heic, mov = string(img), string(movie)
	}
	mustWrite(t, f.remote, "Z.HEIC", heic)
	mustWrite(t, f.remote, "Z.mov", mov)
	var l photos.Library
	input := fmt.Sprintf(`{"root":{"siteId":%q,"path":"/"},"kind":"photos","recursive":true,"exclude":["omit*"]}`, f.site)
	f.call("POST", "/libraries", input, 201, &l)
	scan := "/libraries/" + l.ID + "/scans"
	f.run(scan, `{"mode":"full","refreshMetadata":true}`)
	var libs []photos.Library
	f.call("GET", "/libraries?siteId="+f.site, "", 200, &libs)
	if len(libs) != 1 || libs[0].Count != "2" {
		t.Fatal(libs)
	}
	var res struct {
		Items []photos.Photo
		Next  *string
	}
	base := "/photos?libraryId=" + l.ID
	f.call("GET", base+"&limit=1", "", 200, &res)
	if len(res.Items) != 1 || res.Next == nil {
		t.Fatal(res)
	}
	old := *res.Next
	f.call("GET", base+"&limit=1&cursor="+old, "", 200, &res)
	if len(res.Items) != 1 || res.Next != nil {
		t.Fatal(res)
	}
	f.call("GET", base+"&kind=still", "", 200, &res)
	if len(res.Items) != 1 || res.Items[0].Width != 96 {
		t.Fatal(res)
	}
	f.call("GET", base+"&kind=live", "", 200, &res)
	if len(res.Items) != 1 || res.Items[0].Motion == nil {
		t.Fatal(res)
	}
	a := res.Items[0]
	if os.Getenv("DRIVE_TEST_TOOLS") == "1" {
		if a.Width <= 0 || a.Height <= 0 || a.Duration != 1000 {
			t.Fatal(a)
		}
		f.run("/tools/media", fmt.Sprintf(`{"fileId":%q,"action":"probe"}`, *a.Motion))
		f.run("/tools/media", fmt.Sprintf(`{"fileId":%q,"action":"frame","atMs":500,"edge":128}`, *a.Motion))
	}
	endpoint := "/photos/" + a.ID
	f.call("PATCH", endpoint, `{"favorite":true}`, 428, nil)
	patch := func(rev string, code int) {
		q := req(f.app.Info, "PATCH", endpoint, `{"favorite":true,"takenAt":"2024-03-10T08:00:00Z"}`)
		q.Header.Set("If-Match", strconv.Quote(rev))
		check(t, q, code)
	}
	patch(a.Rev, 200)
	patch(a.Rev, 412)
	f.call("GET", base+"&limit=1&cursor="+old, "", 410, nil)
	f.run("/photos/metadata", fmt.Sprintf(`{"mode":"tags","entries":{%q:["family"]}}`, a.ID))
	f.run("/photos/metadata", fmt.Sprintf(`{"mode":"exif","photoIds":[%q]}`, a.ID))
	f.run(scan, `{"mode":"incremental","refreshMetadata":false}`)
	f.restart()
	f.call("GET", base+"&favorite=true&tags=family&q=family", "", 200, &res)
	if len(res.Items) != 1 || res.Items[0].ID != a.ID || res.Items[0].Taken.Year() != 2024 {
		t.Fatal(res)
	}
	var groups struct{ Items []photos.Bucket }
	f.call("GET", "/photos/timeline?libraryId="+l.ID+"&group=day&timezone=America/New_York&favorite=true", "", 200, &groups)
	if len(groups.Items) != 1 || groups.Items[0].End.Sub(groups.Items[0].Start).Hours() != 23 {
		t.Fatal(groups)
	}
	f.call("GET", endpoint, "", 200, &a)
	q := req(f.app.Info, "PATCH", endpoint, `{"hidden":true}`)
	q.Header.Set("If-Match", strconv.Quote(a.Rev))
	check(t, q, 200)
	f.call("GET", base+"&kind=live", "", 200, &res)
	if len(res.Items) != 0 {
		t.Fatal(res)
	}
	f.call("GET", base+"&hidden=true", "", 200, &res)
	if len(res.Items) != 1 {
		t.Fatal(res)
	}
	f.call("GET", "/libraries?siteId="+f.site, "", 200, &libs)
	q = req(f.app.Info, "DELETE", "/libraries/"+l.ID, "")
	q.Header.Set("If-Match", strconv.Quote(libs[0].Rev))
	check(t, q, 200)
	f.call("GET", endpoint, "", 404, nil)
	if _, err := os.Stat(filepath.Join(f.remote, "Z.HEIC")); err != nil {
		t.Fatal(err)
	}
}

func TestAlbumTimeoutKeepsLastSnapshot(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, f.remote, "original.png", pngData.String())
	var lib photos.Library
	f.call("POST", "/libraries", fmt.Sprintf(`{"root":{"siteId":%q,"path":"/"},"kind":"photos","recursive":true,"exclude":[]}`, f.site), 201, &lib)
	scan := "/libraries/" + lib.ID + "/scans"
	body := `{"mode":"full","refreshMetadata":true}`
	f.run(scan, body)
	var album struct{ Items []photos.Photo }
	read := func() string {
		f.call("GET", "/photos?libraryId="+lib.ID, "", 200, &album)
		if len(album.Items) != 1 {
			t.Fatal("album replaced", len(album.Items))
		}
		return album.Items[0].ID
	}
	id := read()
	dir := filepath.Join(f.remote, "timeout-fixture")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, f.remote, "new.png", pngData.String())
	var j jobs.Job
	f.call("POST", scan, body, 202, &j)
	for i := 0; i < 400; i++ {
		f.call("GET", "/jobs/"+j.ID, "", 200, &j)
		if j.State == "failed" || j.State == "partial" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if j.State != "failed" && j.State != "partial" || read() != id {
		t.Fatal("timeout did not preserve snapshot", j.State)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	f.run(scan, body)
	f.call("GET", "/photos?libraryId="+lib.ID, "", 200, &album)
	if len(album.Items) != 2 {
		t.Fatal("retry failed")
	}
}

func TestPhotoScanSkipsSystemJunk(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.remote, "@eaDir"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.remote, "#recycle"), 0700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, f.remote, "real.png", pngData.String())
	mustWrite(t, f.remote, "._real.png", pngData.String())
	mustWrite(t, f.remote, "@eaDir/real.png", pngData.String())
	mustWrite(t, f.remote, "#recycle/old.png", pngData.String())
	var lib photos.Library
	f.call("POST", "/libraries", fmt.Sprintf(`{"root":{"siteId":%q,"path":"/"},"kind":"photos","recursive":true,"exclude":[]}`, f.site), 201, &lib)
	f.run("/libraries/"+lib.ID+"/scans", `{"mode":"full","refreshMetadata":false}`)
	var album struct{ Items []photos.Photo }
	f.call("GET", "/photos?libraryId="+lib.ID, "", 200, &album)
	if len(album.Items) != 1 {
		t.Fatalf("expected @eaDir/#recycle/._* to be skipped, got %d items", len(album.Items))
	}
}
