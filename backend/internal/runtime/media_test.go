//go:build !openlist_embedded

package runtime_test

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
)

func TestMedia(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 240, 120))); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, f.remote, "demo.png", b.String())
	mustWrite(t, f.remote, "demo.nfo", "local")
	mustWrite(t, f.remote, "demo.zh.srt", "sub")
	f.run("/index/scans", fmt.Sprintf(`{"siteId":%q,"path":"/","recursive":true,"mode":"full"}`, f.site))
	var result struct{ Items []store.File }
	f.call("GET", "/search?siteId="+f.site+"&path=/&q=demo.png", "", 200, &result)
	if len(result.Items) != 1 {
		t.Fatal(result)
	}
	id := result.Items[0].ID
	var list []tools.Tool
	f.call("GET", "/tools", "", 200, &list)
	if len(list) != 3 {
		t.Fatal(list)
	}
	f.call("POST", "/tools/rclone/plan", `{"memoryBytes":"33554432","cpuCount":4}`, 200, nil)
	f.call("POST", "/tools/media", fmt.Sprintf(`{"fileId":%q,"action":"frame","argv":[]}`, id), 422, nil)
	j := f.run("/tools/media", fmt.Sprintf(`{"fileId":%q,"action":"thumbnail","edge":96}`, id))
	if j.Artifact == nil {
		t.Fatal(j)
	}
	for _, suffix := range []string{"/artifacts/" + j.Artifact.ID, "/files/" + id + "/thumbnail?edge=96"} {
		res, err := http.DefaultClient.Do(req(f.app.Info, "GET", suffix, ""))
		if err != nil {
			t.Fatal(err)
		}
		c, err := jpeg.DecodeConfig(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || err != nil || c.Width != 96 || c.Height != 48 {
			t.Fatal(res.StatusCode, c, err)
		}
	}
	f.call("DELETE", "/artifacts/"+j.Artifact.ID, "", 200, nil)
	f.call("GET", "/artifacts/"+j.Artifact.ID, "", 404, nil)
	prefix := "/media/" + id
	f.call("PUT", prefix+"/tags", `{"values":["family"]}`, 200, nil)
	f.call("PUT", prefix+"/tags", `{"values":[]}`, 412, nil)
	f.call("PUT", prefix+"/progress", `{"positionMs":100,"completed":false}`, 200, nil)
	f.call("PUT", prefix+"/skip", `{"introEndMs":25}`, 200, nil)
	var d media.Detail
	f.call("GET", prefix+"?subtitleLang=zh", "", 200, &d)
	if d.Width != 240 || len(d.Tags.Values) != 1 || len(d.Sidecars) != 2 || len(d.Tracks) != 1 || !d.Tracks[0].Recommended {
		t.Fatalf("%+v", d)
	}
	if os.Getenv("DRIVE_TEST_TOOLS") == "1" {
		f.run("/transfers", fmt.Sprintf(`{"source":{"remote":{"siteId":%q,"path":"/demo.png"}},"destination":{"local":{"rootId":"r","relative":"out.png"}},"collision":"fail","engine":"rclone"}`, f.site))
		mustRead(t, f.local, "out.png", b.String())
	}
}

func TestMediaCompatibleRange(t *testing.T) {
	if !tools.Has("ffmpeg") {
		t.Skip("DRIVE_FFMPEG unavailable")
	}
	f := fixtureAt(t, t.TempDir())
	src, err := exec.Command(os.Getenv("DRIVE_FFMPEG"), "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=128x72:rate=10", "-t", "1", "-c:v", "mpeg4", "-f", "matroska", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, f.remote, "demo.mkv", string(src))
	var files struct{ Items []store.File }
	f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &files)
	if len(files.Items) != 1 {
		t.Fatal(files)
	}
	id := files.Items[0].ID
	f.call("POST", "/tools/media", fmt.Sprintf(`{"fileId":%q,"action":"compatible","edge":100}`, id), 422, nil)
	j := f.run("/tools/media", fmt.Sprintf(`{"fileId":%q,"action":"compatible"}`, id))
	if j.Artifact == nil || j.Artifact.Mime != "video/mp4" {
		t.Fatal(j)
	}
	r := req(f.app.Info, "GET", "/artifacts/"+j.Artifact.ID, "")
	r.Header.Set("Range", "bytes=4-7")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 206 || string(data) != "ftyp" {
		t.Fatal(res.StatusCode, string(data), err)
	}
}
