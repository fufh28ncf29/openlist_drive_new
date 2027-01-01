// Package photos builds a deterministic read-only view over indexed originals.
package photos

import (
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/tools"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

type Input struct {
	Root      transfer.Path `json:"root"`
	Kind      string        `json:"kind"`
	Recursive bool          `json:"recursive"`
	Exclude   []string      `json:"exclude"`
}

func (in Input) Valid() bool {
	if !transfer.ValidPath(in.Root) || in.Exclude == nil || len(in.Exclude) > 256 {
		return false
	}
	for _, p := range in.Exclude {
		if _, e := path.Match(p, ""); p == "" || e != nil {
			return false
		}
	}
	switch in.Kind {
	case "photos", "personal", "movies", "series", "anime", "music", "books":
		return true
	}
	return false
}

// DefaultIgnore skips NAS/OS system metadata directories and temporary partial
// files (ported from OpenListDrive-Glass ignore-rules.json plus Synology DSM).
func DefaultIgnore(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return false
	}
	switch low {
	case "@eadir", "#recycle", "@recycle", "$recycle.bin", "system volume information",
		".ds_store", "thumbs.db", "desktop.ini",
		".spotlight-v100", ".trashes", ".fseventsd", ".temporaryitems", ".documentrevisions-v100",
		".drive-trash", ".synologyworkingdirectory":
		return true
	}
	if strings.HasPrefix(low, "._") || strings.HasPrefix(low, ".trash-") || strings.HasPrefix(low, ".openlistdrive.tmp") {
		return true
	}
	if strings.HasSuffix(low, ".part") || strings.HasSuffix(low, ".crdownload") || strings.HasSuffix(low, ".partial") {
		return true
	}
	return false
}

func (in Input) Skip(f store.File) bool {
	if DefaultIgnore(f.Name) {
		return true
	}
	rel := strings.TrimPrefix(f.Path, strings.TrimSuffix(in.Root.Path, "/")+"/")
	for _, pattern := range in.Exclude {
		for _, v := range []string{rel, f.Name, f.Path} {
			if ok, _ := path.Match(pattern, v); ok {
				return true
			}
		}
	}
	return false
}

type Library struct {
	ID  string `json:"id"`
	Rev string `json:"rev"`
	Input
	Count string     `json:"count"`
	Last  *time.Time `json:"lastScanAt,omitempty"`
}
type Photo struct {
	FileName string      `json:"fileName,omitempty"`
	FileRev  string      `json:"fileRev,omitempty"`
	FileSize *string     `json:"fileSize,omitempty"`
	Folder   string      `json:"folder,omitempty"`
	ID       string      `json:"id"`
	Rev      string      `json:"rev"`
	Library  string      `json:"libraryId"`
	Kind     string      `json:"kind"`
	File     string      `json:"fileId"`
	Motion   *string     `json:"motionFileId"`
	Taken    time.Time   `json:"takenAt"`
	Width    int         `json:"width,omitempty"`
	Height   int         `json:"height,omitempty"`
	Duration int64       `json:"durationMs,omitempty"`
	Favorite bool        `json:"favorite"`
	Hidden   bool        `json:"hidden"`
	Tags     []string    `json:"tags"`
	Exif     *tools.Exif `json:"exif,omitempty"`
}
type Asset struct {
	Photo
	Name      string
	Corrected bool
}
type Source struct {
	File     store.File
	Metadata media.Metadata
}

func Next(rev string) string { n, _ := strconv.Atoi(rev); return strconv.Itoa(n + 1) }
func Pair(lib string, items []Source, old map[string]Asset) []Asset {
	type group struct{ stills, movies []int }
	groups := map[string]*group{}
	for i, item := range items {
		f := item.File
		ext := path.Ext(f.Name)
		if !strings.EqualFold(ext, ".mov") && f.Kind != "photo" {
			continue
		}
		key := path.Dir(f.Path) + "\x00" + strings.ToLower(strings.TrimSuffix(f.Name, ext))
		g := groups[key]
		if g == nil {
			g = &group{}
			groups[key] = g
		}
		if f.Kind == "photo" {
			g.stills = append(g.stills, i)
		} else {
			g.movies = append(g.movies, i)
		}
	}
	motion := map[int]int{}
	used := map[int]bool{}
	for _, g := range groups {
		if len(g.movies) != 1 || len(g.stills) != 1 {
			continue
		}
		a, b := g.stills[0], g.movies[0]
		switch strings.ToLower(path.Ext(items[a].File.Name)) {
		case ".heic", ".heif", ".jpg", ".jpeg":
		default:
			continue
		}
		x, y := items[a].Metadata.Identifier, items[b].Metadata.Identifier
		if x != "" && y != "" && !strings.EqualFold(x, y) {
			continue
		}
		motion[a] = b
		used[b] = true
	}
	out := make([]Asset, 0, len(items)-len(used))
	for i, item := range items {
		if used[i] {
			continue
		}
		f, m := item.File, item.Metadata
		p := Photo{ID: lib + "." + f.ID, Library: lib, File: f.ID, Kind: "still", Width: m.Width, Height: m.Height, Duration: m.Duration, Tags: []string{}, Rev: "1"}
		p.FileName, p.FileRev, p.FileSize, p.Folder = f.Name, f.Rev, f.Size, path.Dir(f.Path)
		if f.Kind == "video" {
			p.Kind = "video"
		}
		if m.Exif != (tools.Exif{}) {
			p.Exif = &m.Exif
		}
		if j, ok := motion[i]; ok {
			p.Kind = "live"
			id := items[j].File.ID
			p.Motion = &id
			p.Duration = items[j].Metadata.Duration
		}
		p.Taken, _ = time.Parse(time.RFC3339Nano, m.Taken)
		if p.Taken.IsZero() && f.Modified != nil {
			p.Taken, _ = time.Parse(time.RFC3339Nano, *f.Modified)
		}
		if p.Taken.IsZero() {
			p.Taken = time.Unix(0, 0).UTC()
		}
		prev, exists := old[p.ID]
		if exists {
			p.Favorite, p.Hidden, p.Tags = prev.Favorite, prev.Hidden, prev.Tags
			if prev.Corrected {
				p.Taken = prev.Taken
			}
			p.Rev = Next(prev.Rev)
		}
		out = append(out, Asset{p, f.Name, prev.Corrected})
	}
	return out
}

type Filter struct {
	From, To    time.Time
	Kind, Query string
	Folder      string
	Located     bool
	Hidden      bool
	Favorite    *bool
	Tags        []string
}

// Snapshot includes hidden items so a filter change needs no database read.
func Snapshot(all []Asset) []Photo {
	rows := make([]Photo, len(all))
	for i, a := range all {
		rows[i] = a.Photo
		if rows[i].FileName == "" {
			rows[i].FileName = a.Name
		}
	}
	sort.Slice(rows, func(i, j int) bool { return newer(rows[i], rows[j]) })
	return rows
}

func newer(a, b Photo) bool {
	if a.Taken.Equal(b.Taken) {
		return a.ID > b.ID
	}
	return a.Taken.After(b.Taken)
}

// Merge only sorts the changes. Do not reuse the old slice's backing array:
// an earlier HTTP response may still be encoding it.
func Merge(rows []Photo, changes map[string]Photo) []Photo {
	if len(changes) == 0 {
		return rows
	}
	delta := make([]Photo, 0, len(changes))
	for _, p := range changes {
		delta = append(delta, p)
	}
	sort.Slice(delta, func(i, j int) bool { return newer(delta[i], delta[j]) })
	out := make([]Photo, 0, len(rows)+len(delta))
	for _, p := range rows {
		if _, replaced := changes[p.ID]; replaced {
			continue
		}
		for len(delta) > 0 && newer(delta[0], p) {
			out = append(out, delta[0])
			delta = delta[1:]
		}
		out = append(out, p)
	}
	return append(out, delta...)
}

func (q Filter) Select(all []Asset) []Photo {
	return q.SelectSorted(Snapshot(all))
}

func (q Filter) SelectSorted(all []Photo) []Photo {
	if q.From.IsZero() && q.To.IsZero() && q.Kind == "" && q.Folder == "" && !q.Located && q.Favorite == nil && q.Query == "" && len(q.Tags) == 0 {
		same := true
		for i := range all {
			if all[i].Hidden != q.Hidden {
				same = false
				break
			}
		}
		if same {
			return all
		}
	}
	needle := strings.ToLower(q.Query)
	out := []Photo{}
	for _, a := range all {
		if a.Hidden != q.Hidden || q.Favorite != nil && a.Favorite != *q.Favorite || q.Kind != "" && q.Kind != a.Kind || a.Taken.Before(q.From) || !q.To.IsZero() && !a.Taken.Before(q.To) {
			continue
		}
		if q.Folder != "" && a.Folder != q.Folder || q.Located && (a.Exif == nil || a.Exif.Latitude == nil || a.Exif.Longitude == nil) {
			continue
		}
		if needle != "" {
			text := a.FileName + " " + a.Folder + " " + strings.Join(a.Tags, " ")
			if a.Exif != nil {
				text += " " + a.Exif.Model + " " + a.Exif.Lens
			}
			if !strings.Contains(strings.ToLower(text), needle) {
				continue
			}
		}
		ok := true
		for _, tag := range q.Tags {
			found := false
			for _, v := range a.Tags {
				if strings.EqualFold(tag, v) {
					found = true
					break
				}
			}
			if !found {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, a)
		}
	}
	return out
}

type Bucket struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Count string    `json:"count"`
	First string    `json:"firstId"`
}

func Timeline(sorted []Photo, group string, loc *time.Location) []Bucket {
	out := []Bucket{}
	for _, p := range sorted {
		y, m, d := p.Taken.In(loc).Date()
		dy, dm, dd := 0, 0, 1
		switch group {
		case "year":
			m, d = 1, 1
			dy, dd = 1, 0
		case "month":
			d = 1
			dm, dd = 1, 0
		}
		start := time.Date(y, m, d, 0, 0, 0, 0, loc)
		if n := len(out); n > 0 && out[n-1].Start.Equal(start) {
			out[n-1].Count = Next(out[n-1].Count)
		} else {
			out = append(out, Bucket{start, start.AddDate(dy, dm, dd), "1", p.ID})
		}
	}
	return out
}
