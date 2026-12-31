package diagnostics

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

type Cache struct {
	Thumbnail string `json:"thumbnailBytes"`
	Metadata  string `json:"metadataBytes"`
	Temporary string `json:"temporaryBytes"`
}
type Clear struct {
	Kinds []string `json:"kinds"`
}

func (c Clear) Valid() bool {
	if len(c.Kinds) == 0 {
		return false
	}
	for _, k := range c.Kinds {
		if k != "thumbnail" && k != "metadata" && k != "temporary" {
			return false
		}
	}
	return true
}

var previewName = regexp.MustCompile(`^preview-[a-f0-9]{64}\.jpg$`)
var scratch = regexp.MustCompile(`^(drive|media|rcat)-[0-9]+$`)

// Only the serial job worker can clear. Upload sessions, exports, frame
// artifacts and unrecognised files are never considered scratch space.
func Inspect(ctx context.Context, db *store.Store, dir string, c Clear) (Cache, error) {
	var result Cache
	meta, err := db.ProbeBytes(ctx)
	if err != nil {
		return result, err
	}
	list, err := store.All[jobs.Artifact](ctx, db, "artifacts")
	if err != nil {
		return result, err
	}
	thumbs := map[string]bool{}
	for _, a := range list {
		if a.Name == "thumbnail.jpg" {
			thumbs["artifact-"+a.ID] = true
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return result, err
	}
	var thumbnail, temporary int64
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		name := f.Name()
		if previewName.MatchString(name) {
			thumbs[name] = true
		}
		if !thumbs[name] && !scratch.MatchString(name) {
			continue
		}
		info, err := f.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return result, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		kind := "temporary"
		if thumbs[name] {
			kind = "thumbnail"
			thumbnail += info.Size()
		} else {
			if time.Since(info.ModTime()) < 24*time.Hour {
				continue
			}
			temporary += info.Size()
		}
		if slices.Contains(c.Kinds, kind) {
			if err = os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
				return result, err
			}
		}
	}
	if len(c.Kinds) > 0 {
		err = db.ClearDerived(ctx, slices.Contains(c.Kinds, "thumbnail"), slices.Contains(c.Kinds, "metadata"))
	}
	return Cache{strconv.FormatInt(thumbnail, 10), strconv.FormatInt(meta, 10), strconv.FormatInt(temporary, 10)}, err
}
