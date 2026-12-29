package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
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
	prefixSum := sha256.Sum256([]byte("abc"))
	s := Session{
		Upload: Upload{ID: "test", Size: "6", Offset: "3"},
		Chunks: []ChunkDigest{{Offset: 0, Size: 3, SHA256: hex.EncodeToString(prefixSum[:])}},
	}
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

func TestUploadPowerLossVerification(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "drive.db")
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	s := Session{
		Upload: Upload{ID: "up1", Size: "9", Offset: "0"},
		Input:  UploadInput{Destination: Path{Site: "s", Path: "/f.bin"}, Size: "9", Collision: "fail"},
	}
	if err = db.Batch(ctx, s.Change()); err != nil {
		t.Fatal(err)
	}
	put := func(sess *Session, off int64, raw string) error {
		sum := sha256.Sum256([]byte(raw))
		return sess.Chunk(ctx, db, dir, off, []byte(raw), hex.EncodeToString(sum[:]))
	}
	if err = put(&s, 0, "abc"); err != nil {
		t.Fatal(err)
	}
	if err = put(&s, 3, "def"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}

	// Simulate an uncommitted torn tail written past acknowledged offset 6 before power loss.
	f, err := os.OpenFile(s.File(dir), os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte("TORN-UNCOMMITTED-TAIL")); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	// Reopen DB (simulating process restart) and verify prefix passes and next chunk truncates torn tail.
	db, err = store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var reloaded Session
	if err = db.Load(ctx, "uploads", "up1", &reloaded); err != nil {
		t.Fatal(err)
	}
	if err = reloaded.VerifyPrefix(dir); err != nil {
		t.Fatalf("torn tail beyond acknowledged offset should not fail VerifyPrefix: %v", err)
	}
	if err = put(&reloaded, 6, "ghi"); err != nil {
		t.Fatalf("append after torn tail failed: %v", err)
	}
	data, err := os.ReadFile(reloaded.File(dir))
	if err != nil || string(data) != "abcdefghi" {
		t.Fatalf("unexpected assembled upload: %q %v", data, err)
	}
	if err = reloaded.VerifyPrefix(dir); err != nil {
		t.Fatalf("complete prefix check failed: %v", err)
	}

	// Flip 1 byte inside an acknowledged chunk (simulating power-loss disk corruption).
	corrupt := append([]byte(nil), data...)
	corrupt[1] = 'X'
	if err = os.WriteFile(reloaded.File(dir), corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if err = reloaded.VerifyPrefix(dir); !errors.Is(err, jobs.Conflict) {
		t.Fatalf("corrupted acknowledged chunk must return jobs.Conflict, got %v", err)
	}

	// Truncate staging file below acknowledged offset.
	if err = os.WriteFile(reloaded.File(dir), []byte("abcd"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = reloaded.VerifyPrefix(dir); !errors.Is(err, jobs.Conflict) {
		t.Fatalf("truncated acknowledged prefix must return jobs.Conflict, got %v", err)
	}
}

func TestCrossProcessDownloadResume(t *testing.T) {
	prevStep := DownloadCheckpointBytes
	DownloadCheckpointBytes = 1024
	defer func() { DownloadCheckpointBytes = prevStep }()

	ctx := context.Background()
	payloadV1 := bytes.Repeat([]byte("0123456789abcdef"), 1024) // 16 KiB
	payloadV2 := bytes.Repeat([]byte("FEDCBA9876543210"), 1024) // 16 KiB
	sumV1 := sha256.Sum256(payloadV1)
	sumV2 := sha256.Sum256(payloadV2)

	var mu sync.Mutex
	content := payloadV1
	etag := `"strong-v1"`
	dropAfter := int64(2048) // Drop after 2 KiB (>2 in-attempt retries still <16 KiB)
	var ranges []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		cur := content
		tag := etag
		cut := dropAfter
		mu.Unlock()

		switch r.URL.Path {
		case "/api/fs/get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{"name": "data.bin", "size": len(cur), "is_dir": false},
			})
			return
		case "/p/data.bin":
			rng := r.Header.Get("Range")
			mu.Lock()
			ranges = append(ranges, rng)
			mu.Unlock()
			var start int64
			if rng != "" {
				if !strings.HasPrefix(rng, "bytes=") || !strings.HasSuffix(rng, "-") {
					w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
					return
				}
				var err error
				start, err = strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-"), 10, 64)
				if err != nil || start < 0 || start >= int64(len(cur)) {
					w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
					return
				}
				w.Header().Set("ETag", tag)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(cur)-1, len(cur)))
				w.Header().Set("Content-Length", strconv.Itoa(len(cur)-int(start)))
				w.WriteHeader(http.StatusPartialContent)
			} else {
				w.Header().Set("ETag", tag)
				w.Header().Set("Content-Length", strconv.Itoa(len(cur)))
				w.WriteHeader(http.StatusOK)
			}
			rem := cur[start:]
			if cut > 0 && int64(len(rem)) > cut {
				// Write partial bytes and hijack/abort TCP to trigger genuine mid-stream failure.
				if hj, ok := w.(http.Hijacker); ok {
					_, _ = w.Write(rem[:cut])
					if fl, ok := w.(http.Flusher); ok {
						fl.Flush()
					}
					conn, _, err := hj.Hijack()
					if err == nil {
						_ = conn.Close()
					}
					return
				}
				_, _ = w.Write(rem[:cut])
				return
			}
			_, _ = w.Write(rem)
			return
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	makeEnv := func(db *store.Store, localRoot string) Env {
		return Env{
			Roots:   map[string]Root{"r": {Path: localRoot, Writable: true}},
			Clients: map[string]openlist.Client{"s1": {Base: srv.URL}},
			Temp:    t.TempDir(),
			Store:   db,
			Owners:  map[string]string{"s1": srv.URL + "\x00demo"},
		}
	}
	reqFor := func(rel, checksum string) Request {
		return Request{
			Source:      Target{Remote: &Path{Site: "s1", Path: "/data.bin"}},
			Destination: Target{Local: &Local{Root: "r", Relative: rel}},
			Engine:      "go",
			Collision:   "replace",
			Checksum:    checksum,
		}
	}

	// 1. Interruption + full DB close/reopen (cross-process resume) + torn tail truncation.
	dir1 := t.TempDir()
	dbPath1 := filepath.Join(dir1, "drive.db")
	local1 := filepath.Join(dir1, "local")
	if err := os.MkdirAll(local1, 0700); err != nil {
		t.Fatal(err)
	}
	db1, err := store.Open(ctx, dbPath1)
	if err != nil {
		t.Fatal(err)
	}
	req1 := reqFor("sub/out.bin", hex.EncodeToString(sumV1[:]))
	if err = makeEnv(db1, local1).Copy(ctx, req1, nil); err == nil {
		t.Fatal("expected first interrupted download to fail")
	}
	key1 := CheckpointKey(srv.URL+"\x00demo", req1, local1)
	part1 := CheckpointPart(req1, key1)
	var cp DownloadCheckpoint
	if err = db1.Load(ctx, downloadResumeBucket, key1, &cp); err != nil || cp.Offset < 6144 || cp.ETag != etag {
		t.Fatalf("missing or invalid checkpoint: %+v err=%v", cp, err)
	}
	// Close DB to simulate process exit, then append torn uncommitted bytes to .part.
	if err = db1.Close(); err != nil {
		t.Fatal(err)
	}
	partDisk := filepath.Join(local1, filepath.FromSlash(part1))
	pf, err := os.OpenFile(partDisk, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pf.Write([]byte("TORN-SUFFIX-BYTES")); err != nil {
		t.Fatal(err)
	}
	_ = pf.Close()

	// Reopen DB in a fresh Env, allow full stream, and resume from persisted checkpoint.
	mu.Lock()
	dropAfter = 0
	ranges = nil
	mu.Unlock()
	db1, err = store.Open(ctx, dbPath1)
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close()
	if err = makeEnv(db1, local1).Copy(ctx, req1, nil); err != nil {
		t.Fatalf("cross-process resume failed: %v", err)
	}
	mu.Lock()
	gotRanges := append([]string(nil), ranges...)
	mu.Unlock()
	wantRange := fmt.Sprintf("bytes=%d-", cp.Offset)
	if len(gotRanges) != 1 || gotRanges[0] != wantRange {
		t.Fatalf("expected single resumed range %q, got %v", wantRange, gotRanges)
	}
	gotBytes, err := os.ReadFile(filepath.Join(local1, "sub", "out.bin"))
	if err != nil || !bytes.Equal(gotBytes, payloadV1) {
		t.Fatalf("resumed download content mismatch: err=%v len=%d", err, len(gotBytes))
	}
	if _, err = os.Stat(partDisk); !os.IsNotExist(err) {
		t.Fatalf("staging .part file leaked after completion: %v", err)
	}
	if err = db1.Load(ctx, downloadResumeBucket, key1, &cp); err == nil {
		t.Fatal("checkpoint leaked after completion")
	}

	// 2. Corrupted prefix on disk must NOT be resumed; it must restart cleanly from byte 0.
	mu.Lock()
	dropAfter = 2048
	ranges = nil
	mu.Unlock()
	req2 := reqFor("corrupt.bin", hex.EncodeToString(sumV1[:]))
	if err = makeEnv(db1, local1).Copy(ctx, req2, nil); err == nil {
		t.Fatal("expected interrupted download")
	}
	key2 := CheckpointKey(srv.URL+"\x00demo", req2, local1)
	partDisk2 := filepath.Join(local1, filepath.FromSlash(CheckpointPart(req2, key2)))
	rawPart, err := os.ReadFile(partDisk2)
	if err != nil || len(rawPart) < 10 {
		t.Fatal(err, len(rawPart))
	}
	rawPart[0] ^= 0xff
	if err = os.WriteFile(partDisk2, rawPart, 0600); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	dropAfter = 0
	ranges = nil
	mu.Unlock()
	if err = makeEnv(db1, local1).Copy(ctx, req2, nil); err != nil {
		t.Fatalf("fallback download after corrupt prefix failed: %v", err)
	}
	mu.Lock()
	gotRanges = append([]string(nil), ranges...)
	mu.Unlock()
	if len(gotRanges) != 1 || gotRanges[0] != "" {
		t.Fatalf("corrupted prefix should restart from byte 0 without Range, got %v", gotRanges)
	}
	gotBytes, err = os.ReadFile(filepath.Join(local1, "corrupt.bin"))
	if err != nil || !bytes.Equal(gotBytes, payloadV1) {
		t.Fatalf("restarted download mismatch: %v", err)
	}

	// 3. Remote ETag changes while paused -> return jobs.Conflict, clear stale .part, next retry downloads V2 cleanly.
	mu.Lock()
	dropAfter = 2048
	ranges = nil
	mu.Unlock()
	req3 := reqFor("changed.bin", "")
	if err = makeEnv(db1, local1).Copy(ctx, req3, nil); err == nil {
		t.Fatal("expected interrupted download")
	}
	mu.Lock()
	content = payloadV2
	etag = `"strong-v2"`
	dropAfter = 0
	mu.Unlock()
	if err = makeEnv(db1, local1).Copy(ctx, req3, nil); !errors.Is(err, jobs.Conflict) {
		t.Fatalf("ETag mismatch must return jobs.Conflict, got %v", err)
	}
	key3 := CheckpointKey(srv.URL+"\x00demo", req3, local1)
	partDisk3 := filepath.Join(local1, filepath.FromSlash(CheckpointPart(req3, key3)))
	if _, err = os.Stat(partDisk3); !os.IsNotExist(err) {
		t.Fatalf("stale .part remained after ETag conflict: %v", err)
	}
	// Retry now downloads V2 cleanly from byte 0.
	if err = makeEnv(db1, local1).Copy(ctx, req3, nil); err != nil {
		t.Fatalf("retry after ETag conflict failed: %v", err)
	}
	gotBytes, err = os.ReadFile(filepath.Join(local1, "changed.bin"))
	if err != nil || !bytes.Equal(gotBytes, payloadV2) {
		t.Fatalf("expected clean V2 payload, got mismatch: %v sum=%x want=%x", err, sha256.Sum256(gotBytes), sumV2)
	}

	// 4. Weak ETag must never create a persistent checkpoint or leave .part on disk.
	mu.Lock()
	etag = `W/"weak-v2"`
	dropAfter = 2048
	mu.Unlock()
	req4 := reqFor("weak.bin", "")
	if err = makeEnv(db1, local1).Copy(ctx, req4, nil); err == nil {
		t.Fatal("expected interrupted weak-etag download")
	}
	key4 := CheckpointKey(srv.URL+"\x00demo", req4, local1)
	if err = db1.Load(ctx, downloadResumeBucket, key4, &cp); err == nil {
		t.Fatal("weak ETag must not persist checkpoint")
	}
	matches, _ := filepath.Glob(filepath.Join(local1, ".drive-*.part"))
	if len(matches) != 0 {
		t.Fatalf("weak ETag leaked staging files: %v", matches)
	}

	// 5. ClearDownload removes staged .part and checkpoint (cancel path).
	mu.Lock()
	etag = `"strong-v2"`
	dropAfter = 2048
	mu.Unlock()
	req5 := reqFor("cancel.bin", "")
	if err = makeEnv(db1, local1).Copy(ctx, req5, nil); err == nil {
		t.Fatal("expected interrupted download before cancel")
	}
	key5 := CheckpointKey(srv.URL+"\x00demo", req5, local1)
	partDisk5 := filepath.Join(local1, filepath.FromSlash(CheckpointPart(req5, key5)))
	if _, err = os.Stat(partDisk5); err != nil {
		t.Fatalf("expected .part before ClearDownload: %v", err)
	}
	if err = makeEnv(db1, local1).ClearDownload(ctx, req5); err != nil {
		t.Fatalf("ClearDownload failed: %v", err)
	}
	if _, err = os.Stat(partDisk5); !os.IsNotExist(err) {
		t.Fatalf(".part remained after ClearDownload: %v", err)
	}
	if err = db1.Load(ctx, downloadResumeBucket, key5, &cp); err == nil {
		t.Fatal("checkpoint remained after ClearDownload")
	}
}
