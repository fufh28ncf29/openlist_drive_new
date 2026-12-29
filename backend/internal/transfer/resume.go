package transfer

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
)

// Continue a broken stream only within the same attempt, with a strong ETag.
// The final staging layer still checks total bytes and any requested checksum.
type resumable struct {
	ctx        context.Context
	open       func(string) (*http.Response, error)
	body       io.ReadCloser
	size, done int64
	tag        string
	retries    int
}

func (r *resumable) Close() error { return r.body.Close() }

func (r *resumable) Read(p []byte) (int, error) {
	for {
		n, err := r.body.Read(p)
		r.done += int64(n)
		if err == nil || r.done >= r.size || r.retries >= 2 || r.done == 0 || r.ctx.Err() != nil {
			return n, err
		}
		r.retries++
		_ = r.body.Close()
		res, openErr := r.open(fmt.Sprintf("bytes=%d-", r.done))
		if openErr != nil {
			return n, openErr
		}
		want := fmt.Sprintf("bytes %d-%d/%d", r.done, r.size-1, r.size)
		if res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Range") != want || res.ContentLength != r.size-r.done || res.Header.Get("ETag") != r.tag {
			res.Body.Close()
			return n, jobs.Conflict
		}
		r.body = res.Body
		if n > 0 {
			return n, nil
		}
	}
}
