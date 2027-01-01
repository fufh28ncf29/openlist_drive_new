//go:build !openlist_embedded

package runtime_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func TestLargeAlbumBeforeLastPage(t *testing.T) {
	blocked, resume := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var reads atomic.Int32
	third, finish := make(chan struct{}), make(chan struct{})
	var thirdOnce sync.Once
	count := 3000
	if os.Getenv("DRIVE_LARGE_ALBUM") == "1" {
		count = 20000
	}
	f := fixtureWithHook(t, t.TempDir(), "", func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/api/me":
			return false
		case "/api/fs/list":
			var q struct{ Page int }
			_ = json.NewDecoder(r.Body).Decode(&q)
			if q.Page == 2 {
				once.Do(func() { close(blocked) })
				select {
				case <-resume:
				case <-r.Context().Done():
					return true
				}
			}
			if q.Page == 3 {
				thirdOnce.Do(func() { close(third) })
				select {
				case <-finish:
				case <-r.Context().Done():
					return true
				}
			}
			items := []any{}
			for i := (q.Page - 1) * 1000; i < q.Page*1000; i++ {
				items = append(items, map[string]any{"name": fmt.Sprintf("IMG_%05d.jpg", i), "size": 8000000, "modified": "2025-08-15T12:00:00Z"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"content": items, "total": count}})
		default:
			reads.Add(1)
			w.WriteHeader(500)
		}
		return true
	})
	defer func() {
		select {
		case <-finish:
		default:
			close(finish)
		}
		select {
		case <-resume:
		default:
			close(resume)
		}
	}()
	var lib photos.Library
	f.call("POST", "/libraries", fmt.Sprintf(`{"root":{"siteId":%q,"path":"/"},"kind":"photos","recursive":true,"exclude":[]}`, f.site), 201, &lib)
	var job jobs.Job
	begin := time.Now()
	f.call("POST", "/libraries/"+lib.ID+"/scans", `{"mode":"incremental","refreshMetadata":false}`, 202, &job)
	select {
	case <-blocked:
	case <-time.After(15 * time.Second):
		t.Fatal("page two was never requested")
	}
	var page struct {
		Items []photos.Photo
		Next  string
		Total int
	}
	url := "/photos?libraryId=" + lib.ID + "&limit=100"
	f.call("GET", url, "", 200, &page)
	if len(page.Items) != 100 || page.Total != 1000 || page.Next == "" || page.Items[0].FileRev == "" {
		t.Fatal("no usable first page", len(page.Items), page.Total)
	}
	t.Logf("while page two blocked: %d visible, first query by %s", page.Total, time.Since(begin))
	var folders struct {
		Items []struct {
			Path  string
			Count int
		}
	}
	f.call("GET", url+"&folders=true", "", 200, &folders)
	if len(folders.Items) != 1 || folders.Items[0].Count != 1000 || folders.Items[0].Path != "/" {
		t.Fatal("folder groups not visible during scan")
	}
	f.call("GET", url+"&anniversary=2026-08-15&zone=UTC", "", 200, &page)
	if page.Total != 1000 {
		t.Fatal("missing anniversaries", page.Total)
	}
	f.call("GET", url+"&anniversary=2025-08-15&zone=UTC", "", 200, &page)
	if page.Total != 0 {
		t.Fatal("current year is not a memory")
	}
	close(resume)
	select {
	case <-third:
	case <-time.After(15 * time.Second):
		t.Fatal("third page was never requested")
	}
	progressStart := time.Now()
	f.call("GET", url, "", 200, &page)
	if page.Total != 2000 || len(page.Items) != 100 {
		t.Fatal("missing second batch in warm window", page.Total)
	}
	t.Logf("while page three blocked: %d visible, warm merge and first page %s", page.Total, time.Since(progressStart))
	cursor := page.Next
	f.call("GET", url+"&q=IMG_015", "", 200, &page)
	if page.Total != 100 {
		t.Fatal("filter on merged album", page.Total)
	}
	f.call("GET", url+"&cursor="+cursor, "", 200, &page)
	if page.Total != 2000 || len(page.Items) != 100 {
		t.Fatal("filter switch invalidated an unchanged cursor")
	}
	close(finish)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		f.call("GET", "/jobs/"+job.ID, "", 200, &job)
		if job.State == "succeeded" || job.State == "failed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if job.State != "succeeded" || reads.Load() != 0 {
		t.Fatal("index-only scan", job.State, reads.Load())
	}
	f.call("GET", url, "", 200, &page)
	if page.Total != count {
		t.Fatal("missing items", page.Total)
	}
	start := time.Now()
	seen := map[string]bool{}
	for i := 0; i < min(20, count/100-1); i++ {
		if page.Next == "" {
			t.Fatal("lost cursor", i)
		}
		f.call("GET", url+"&cursor="+page.Next, "", 200, &page)
		for _, v := range page.Items {
			if seen[v.ID] {
				t.Fatal("repeated item")
			}
			seen[v.ID] = true
		}
	}
	t.Logf("indexed %d, original reads %d, %d warm rows in %s", page.Total, reads.Load(), len(seen), time.Since(start))
}

func TestVisiblePreviewUsesProviderAndDisk(t *testing.T) {
	var provider, original atomic.Int32
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 320, 128)), nil); err != nil {
		t.Fatal(err)
	}
	f := fixtureWithHook(t, t.TempDir(), "", func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/api/fs/get":
			_, _ = w.Write([]byte(`{"code":200,"data":{"name":"IMG.jpg","thumb":"/small.jpg"}}`))
		case "/small.jpg":
			if r.Header.Get("Authorization") != "" {
				t.Error("provider thumbnail leaked a bearer token")
			}
			provider.Add(1)
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(raw.Bytes())
		case "/p/IMG.jpg":
			original.Add(1)
			w.WriteHeader(500)
		default:
			return false
		}
		return true
	})
	mustWrite(t, f.remote, "IMG.jpg", "original")
	var items struct{ Items []store.File }
	f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &items)
	if len(items.Items) != 1 {
		t.Fatal("missing fixture")
	}
	for i, edge := range []int{320, 320, 160, 160} {
		if i == 2 {
			f.restart()
		}
		res, err := client.Do(req(f.app.Info, "GET", "/files/"+items.Items[0].ID+"/thumbnail?edge="+strconv.Itoa(edge)+"&load=visible", ""))
		if err != nil {
			t.Fatal(err)
		}
		info, err := jpeg.DecodeConfig(res.Body)
		res.Body.Close()
		if err != nil || info.Width != edge || info.Height != edge*2/5 {
			t.Fatal("invalid preview", res.StatusCode, err)
		}
	}
	if provider.Load() != 1 || original.Load() != 0 {
		t.Fatal("cache miss", provider.Load(), original.Load())
	}
}

func TestLitePreviewNeverRetriesFullOriginal(t *testing.T) {
	var hits atomic.Int32
	f := fixtureWithHook(t, t.TempDir(), "", func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/p/no-preview.jpg" {
			return false
		}
		hits.Add(1)
		if r.Header.Get("Range") != "bytes=0-131071" {
			t.Error("unexpected full original request")
		}
		// Deliberately ignore the range. A retry would consume the entire file.
		w.WriteHeader(http.StatusOK)
		return true
	})
	mustWrite(t, f.remote, "no-preview.jpg", "not a preview")
	var items struct{ Items []store.File }
	f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &items)
	f.call("GET", "/files/"+items.Items[0].ID+"/thumbnail?edge=160&load=lite", "", 404, nil)
	if hits.Load() != 1 {
		t.Fatal("unexpected number of original reads", hits.Load())
	}
}
