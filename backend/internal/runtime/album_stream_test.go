//go:build !openlist_embedded

package runtime_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/photos"
)

func TestLargeAlbumBeforeLastPage(t *testing.T) {
	blocked, resume := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var reads atomic.Int32
	count := 2000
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
	close(resume)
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
