package transfer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

const downloadResumeBucket = "transfer:resume"

// DownloadCheckpointBytes controls how often copyResumable fsyncs and persists
// a verified prefix hash to SQLite for cross-process resume.
var DownloadCheckpointBytes int64 = 1 << 20

// DownloadCheckpoint records the fsync'd prefix of a remote-to-local download
// so pause/resume and post-crash retries can safely continue from disk.
type DownloadCheckpoint struct {
	Key        string    `json:"key"`
	Part       string    `json:"part"`
	ETag       string    `json:"etag"`
	Size       int64     `json:"size"`
	Offset     int64     `json:"offset"`
	PrefixHash string    `json:"prefixHash"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func strongETag(tag string) bool {
	return len(tag) > 2 && strings.HasPrefix(tag, "\"") && strings.HasSuffix(tag, "\"")
}

// CheckpointKey binds a download checkpoint to the exact remote owner, source
// path, local root path, relative destination and optional requested checksum.
func CheckpointKey(owner string, req Request, rootPath string) string {
	if req.Source.Remote == nil || req.Destination.Local == nil {
		return ""
	}
	raw := strings.Join([]string{
		owner,
		req.Source.Remote.Site,
		req.Source.Remote.Path,
		req.Destination.Local.Root,
		rootPath,
		req.Destination.Local.Relative,
		req.Checksum,
	}, "\x00")
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CheckpointPart returns the deterministic .drive-*.part relative path inside
// the destination os.Root for a resumable download checkpoint.
func CheckpointPart(req Request, key string) string {
	if req.Destination.Local == nil || len(key) < 24 {
		return ""
	}
	return path.Join(path.Dir(req.Destination.Local.Relative), ".drive-dl-"+key[:24]+".part")
}

// ClearDownload removes any persisted checkpoint and staging .part file for a
// remote-to-local transfer request (used when a transfer is cancelled).
func (e Env) ClearDownload(ctx context.Context, req Request) error {
	if req.Source.Remote == nil || req.Destination.Local == nil || !req.Destination.Valid() {
		return nil
	}
	rootCfg, ok := e.Roots[req.Destination.Local.Root]
	if !ok {
		return nil
	}
	owner := ""
	if e.Owners != nil {
		owner = e.Owners[req.Source.Remote.Site]
	}
	key := CheckpointKey(owner, req, rootCfg.Path)
	part := CheckpointPart(req, key)
	if r, err := e.Open(*req.Destination.Local, true); err == nil {
		_ = r.Remove(part)
		_ = r.Close()
	}
	if e.Store != nil && key != "" {
		return e.Store.Batch(ctx, store.Change{Bucket: downloadResumeBucket, ID: key})
	}
	return nil
}

// Continue a broken stream within the same attempt when protected by a strong
// ETag. The staging layer still checks total bytes and any requested checksum.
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
		if err == nil || r.done >= r.size {
			return n, err
		}
		if r.ctx.Err() != nil {
			if err == io.EOF {
				return n, r.ctx.Err()
			}
			return n, err
		}
		if r.retries >= 2 || r.done == 0 {
			if err == io.EOF && r.done < r.size {
				return n, io.ErrUnexpectedEOF
			}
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

func (e Env) copyResumable(ctx context.Context, req Request, report jobs.Report) error {
	c, ok := e.Clients[req.Source.Remote.Site]
	if !ok {
		return jobs.Offline
	}
	d := req.Destination
	r, err := e.Open(*d.Local, true)
	if err != nil {
		return err
	}
	defer r.Close()
	dir := path.Dir(d.Local.Relative)
	if err = r.MkdirAll(dir, 0700); err != nil {
		return err
	}
	owner := ""
	if e.Owners != nil {
		owner = e.Owners[req.Source.Remote.Site]
	}
	key := CheckpointKey(owner, req, e.Roots[d.Local.Root].Path)
	partRel := CheckpointPart(req, key)

	clearState := func(removePart bool, part string) {
		if removePart && part != "" {
			_ = r.Remove(part)
		}
		if e.Store != nil && key != "" {
			cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			_ = e.Store.Batch(cleanCtx, store.Change{Bucket: downloadResumeBucket, ID: key})
		}
	}

	h := sha256.New()
	var f *os.File
	var body io.ReadCloser
	var total, done, lastSaved int64
	var tag, temp string
	canCheckpoint := false
	ephemeral := false
	defer func() {
		if body != nil {
			_ = body.Close()
		}
		if f != nil {
			_ = f.Close()
		}
		if ephemeral && temp != "" {
			_ = r.Remove(temp)
		}
	}()

	var cp DownloadCheckpoint
	if loadErr := e.Store.Load(ctx, downloadResumeBucket, key, &cp); loadErr == nil {
		if cp.Offset > 0 && cp.Size > cp.Offset && strongETag(cp.ETag) && cp.Part == partRel && HashOK(cp.PrefixHash) {
			candidate, openErr := r.OpenFile(partRel, os.O_RDWR, 0600)
			verified := false
			if openErr == nil {
				st, statErr := candidate.Stat()
				if statErr == nil && st.Mode().IsRegular() && st.Size() >= cp.Offset {
					truncErr := error(nil)
					if st.Size() > cp.Offset {
						truncErr = candidate.Truncate(cp.Offset)
						if truncErr == nil {
							truncErr = candidate.Sync()
						}
					}
					if truncErr == nil {
						if _, seekErr := candidate.Seek(0, io.SeekStart); seekErr == nil {
							if _, copyErr := io.CopyN(h, candidate, cp.Offset); copyErr == nil && hex.EncodeToString(h.Sum(nil)) == cp.PrefixHash {
								if _, seekErr = candidate.Seek(cp.Offset, io.SeekStart); seekErr == nil {
									verified = true
								}
							}
						}
					}
				}
				if !verified {
					_ = candidate.Close()
				}
			}
			if !verified {
				h.Reset()
				clearState(true, partRel)
			} else {
				res, streamErr := c.Stream(ctx, req.Source.Remote.Path, fmt.Sprintf("bytes=%d-", cp.Offset))
				if streamErr != nil {
					_ = candidate.Close()
					if errors.Is(streamErr, openlist.ErrRange) {
						clearState(true, partRel)
						return jobs.Conflict
					}
					if errors.Is(streamErr, openlist.ErrNotFound) {
						clearState(true, partRel)
					}
					return streamErr
				}
				want := fmt.Sprintf("bytes %d-%d/%d", cp.Offset, cp.Size-1, cp.Size)
				if res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Range") != want || res.ContentLength != cp.Size-cp.Offset || res.Header.Get("ETag") != cp.ETag {
					_ = res.Body.Close()
					_ = candidate.Close()
					clearState(true, partRel)
					return jobs.Conflict
				}
				f = candidate
				temp = partRel
				tag = cp.ETag
				total = cp.Size
				done = cp.Offset
				lastSaved = cp.Offset
				canCheckpoint = true
				body = &resumable{
					body: res.Body,
					size: total,
					done: done,
					tag:  tag,
					ctx:  ctx,
					open: func(span string) (*http.Response, error) {
						return c.Stream(ctx, req.Source.Remote.Path, span)
					},
				}
				if report != nil {
					if err = report("copy", done, total, "bytes", nil); err != nil {
						return err
					}
				}
			}
		} else {
			clearState(true, partRel)
		}
	} else if !errors.Is(loadErr, sql.ErrNoRows) {
		return loadErr
	}

	if body == nil {
		res, streamErr := c.Stream(ctx, req.Source.Remote.Path, "")
		if streamErr != nil {
			return streamErr
		}
		tag = res.Header.Get("ETag")
		total = res.ContentLength
		canCheckpoint = total > 0 && strongETag(tag)
		if canCheckpoint {
			temp = partRel
			_ = r.Remove(temp)
			f, err = r.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
			if err != nil {
				_ = res.Body.Close()
				return err
			}
			body = &resumable{
				body: res.Body,
				size: total,
				tag:  tag,
				ctx:  ctx,
				open: func(span string) (*http.Response, error) {
					return c.Stream(ctx, req.Source.Remote.Path, span)
				},
			}
		} else {
			temp = path.Join(dir, ".drive-"+events.ID()+".part")
			f, err = r.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
			if err != nil {
				_ = res.Body.Close()
				return err
			}
			ephemeral = true
			body = res.Body
		}
	}

	saveCheckpoint := func() error {
		if !canCheckpoint || done <= lastSaved || done >= total {
			return nil
		}
		if err := f.Sync(); err != nil {
			return err
		}
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		next := DownloadCheckpoint{
			Key:        key,
			Part:       temp,
			ETag:       tag,
			Size:       total,
			Offset:     done,
			PrefixHash: hex.EncodeToString(h.Sum(nil)),
			UpdatedAt:  time.Now().UTC(),
		}
		if err := e.Store.Batch(saveCtx, store.Change{Bucket: downloadResumeBucket, ID: key, Value: next}); err != nil {
			return err
		}
		lastSaved = done
		return nil
	}

	step := DownloadCheckpointBytes
	if step <= 0 {
		step = 1 << 20
	}
	buf := make([]byte, 32*1024)
	for {
		if err = ctx.Err(); err != nil {
			_ = saveCheckpoint()
			return err
		}
		n, rerr := body.Read(buf)
		if n > 0 {
			written, werr := f.Write(buf[:n])
			if written > 0 {
				_, _ = h.Write(buf[:written])
				done += int64(written)
			}
			if werr != nil {
				return werr
			}
			if written != n {
				return io.ErrShortWrite
			}
			if canCheckpoint && done-lastSaved >= step && done < total {
				if err = saveCheckpoint(); err != nil {
					return err
				}
			}
			if report != nil {
				if err = report("copy", done, total, "bytes", nil); err != nil {
					_ = saveCheckpoint()
					return err
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if canCheckpoint {
				if errors.Is(rerr, jobs.Conflict) {
					_ = f.Close()
					f = nil
					clearState(true, temp)
				} else {
					_ = saveCheckpoint()
				}
			}
			return rerr
		}
	}

	if total >= 0 && done != total || req.Checksum != "" && req.Checksum != hex.EncodeToString(h.Sum(nil)) {
		_ = f.Close()
		f = nil
		if canCheckpoint {
			clearState(true, temp)
		}
		return errors.New("verification failed")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		f = nil
		return err
	}
	f = nil

	dst := d.Local.Relative
	if req.Collision == "replace" {
		if err = r.Rename(temp, dst); err != nil {
			return err
		}
		ephemeral = false
		if canCheckpoint {
			clearState(false, "")
		}
		return nil
	}
	for i := 1; i <= 1000; i++ {
		err = r.Link(temp, dst)
		if err == nil {
			if canCheckpoint {
				clearState(true, temp)
			}
			return nil
		}
		if !errors.Is(err, fs.ErrExist) || req.Collision != "keepBoth" {
			if canCheckpoint && errors.Is(err, fs.ErrExist) {
				clearState(true, temp)
			}
			return err
		}
		dst = Keep(d.Local.Relative, i)
	}
	if canCheckpoint {
		clearState(true, temp)
	}
	return jobs.Conflict
}
