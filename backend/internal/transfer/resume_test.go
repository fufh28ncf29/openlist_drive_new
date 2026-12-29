package transfer

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestVerifiedResume(t *testing.T) {
	for _, bad := range []string{"", "tag", "span", "length", "status"} {
		r := &resumable{ctx: context.Background(), size: 6, tag: "v1", body: io.NopCloser(strings.NewReader("abc"))}
		r.open = func(span string) (*http.Response, error) {
			if span != "bytes=3-" {
				t.Fatal(span)
			}
			v := &http.Response{StatusCode: 206, Header: http.Header{}, ContentLength: 3, Body: io.NopCloser(strings.NewReader("def"))}
			v.Header.Set("ETag", "v1")
			v.Header.Set("Content-Range", "bytes 3-5/6")
			switch bad {
			case "tag":
				v.Header.Set("ETag", "v2")
			case "span":
				v.Header.Set("Content-Range", "bytes 4-6/7")
			case "length":
				v.ContentLength++
			case "status":
				v.StatusCode = 200
			}
			return v, nil
		}
		body, err := io.ReadAll(r)
		r.Close()
		if bad == "" && (err != nil || string(body) != "abcdef") || bad != "" && (err == nil || string(body) != "abc") {
			t.Fatal(bad, string(body), err)
		}
	}
}

func TestMissingUploadPrefix(t *testing.T) {
	dir := t.TempDir()
	s := Session{Upload: Upload{ID: "test", Size: "6", Offset: "3"}}
	for _, n := range []int{-1, 1} {
		if n > 0 {
			if err := os.WriteFile(s.File(dir), []byte("a"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		chunk := []byte("def")
		if err := s.Chunk(context.Background(), nil, dir, 3, chunk, fmt.Sprintf("%x", sha256.Sum256(chunk))); err == nil {
			t.Fatal("recreated a missing prefix")
		}
	}
}
