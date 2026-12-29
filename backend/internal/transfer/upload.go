package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

const MaxChunk = 8 << 20

type UploadInput struct {
	Destination Path   `json:"destination"`
	Size        string `json:"size"`
	Collision   string `json:"collision"`
	Checksum    string `json:"checksum,omitempty"`
}
type Upload struct {
	ID     string    `json:"id"`
	Offset string    `json:"offset"`
	Size   string    `json:"size"`
	Max    int       `json:"maxChunkBytes"`
	Expiry time.Time `json:"expiresAt"`
}
type ChunkDigest struct {
	Offset int64  `json:"offset"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Session struct {
	Upload Upload
	Input  UploadInput
	Owner  string
	Sealed bool
	Chunks []ChunkDigest `json:"chunks,omitempty"`
}

func (s Session) File(dir string) string { return filepath.Join(dir, "upload-"+s.Upload.ID) }
func (s Session) Change() store.Change {
	return store.Change{Bucket: "uploads", ID: s.Upload.ID, Value: s}
}

func (s Session) chunksCover(start int64) bool {
	var pos int64
	for _, c := range s.Chunks {
		if c.Offset != pos || c.Size <= 0 || c.Size > MaxChunk || !HashOK(c.SHA256) {
			return false
		}
		pos += c.Size
	}
	return pos == start
}

// VerifyPrefix re-hashes every previously acknowledged chunk in [0, offset) on
// disk so post-crash / post-power-loss corruption or truncation is never mixed
// with new chunks or uploaded to remote storage.
func (s Session) VerifyPrefix(dir string) error {
	start, e1 := strconv.ParseInt(s.Upload.Offset, 10, 64)
	size, e2 := strconv.ParseInt(s.Upload.Size, 10, 64)
	if e1 != nil || e2 != nil || start < 0 || size < start || !s.chunksCover(start) {
		return jobs.Conflict
	}
	if start == 0 {
		if st, err := os.Stat(s.File(dir)); err == nil && !st.Mode().IsRegular() {
			return jobs.Conflict
		}
		return nil
	}
	f, err := os.Open(s.File(dir))
	if err != nil {
		return jobs.Conflict
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < start {
		return jobs.Conflict
	}
	h := sha256.New()
	for _, c := range s.Chunks {
		h.Reset()
		n, err := io.CopyN(h, io.NewSectionReader(f, c.Offset, c.Size), c.Size)
		if err != nil || n != c.Size || hex.EncodeToString(h.Sum(nil)) != c.SHA256 {
			return jobs.Conflict
		}
	}
	return nil
}

// Caller serializes operations per session. A crash before the offset commit
// leaves an uncommitted suffix, overwritten at the next acknowledged offset.
func (s *Session) Chunk(ctx context.Context, db *store.Store, dir string, offset int64, data []byte, hash string) error {
	start, e1 := strconv.ParseInt(s.Upload.Offset, 10, 64)
	size, e2 := strconv.ParseInt(s.Upload.Size, 10, 64)
	if e1 != nil || e2 != nil || start < 0 || size < start || !s.chunksCover(start) {
		return jobs.Conflict
	}
	n := int64(len(data))
	digest := sha256.Sum256(data)
	if s.Sealed || n == 0 || n > MaxChunk || offset < 0 || offset > start || n > size-offset || hex.EncodeToString(digest[:]) != hash {
		return jobs.Conflict
	}
	flags := os.O_RDWR
	if start == 0 {
		flags |= os.O_CREATE
	}
	f, err := os.OpenFile(s.File(dir), flags, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() || st.Size() < start {
		return jobs.Conflict
	}
	if offset < start {
		h := sha256.New()
		if offset+n > start {
			return jobs.Conflict
		}
		if _, err = io.CopyN(h, io.NewSectionReader(f, offset, n), n); err != nil || hex.EncodeToString(h.Sum(nil)) != hash {
			return jobs.Conflict
		}
		return nil
	}
	if err = f.Truncate(start); err != nil {
		return err
	}
	if _, err = f.WriteAt(data, start); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	next := *s
	next.Upload.Offset = strconv.FormatInt(start+n, 10)
	next.Chunks = append(append([]ChunkDigest(nil), s.Chunks...), ChunkDigest{Offset: start, Size: n, SHA256: hash})
	if err := db.Batch(ctx, next.Change()); err != nil {
		return err
	}
	*s = next
	return nil
}
