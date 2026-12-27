package cinema

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

func Companion(video, other store.File) (string, string) {
	if video.ID == other.ID || other.Kind == "folder" || path.Dir(video.Path) != path.Dir(other.Path) {
		return "", ""
	}
	base := Stem(video.Name)
	if len(other.Name) <= len(base) || !strings.EqualFold(other.Name[:len(base)], base) {
		return "", ""
	}
	suffix := other.Name[len(base):]
	ext := strings.ToLower(path.Ext(suffix))
	stem := strings.ToLower(Stem(suffix))
	switch ext {
	case ".nfo":
		if stem == "" {
			return "nfo", suffix
		}
	case ".srt", ".ass", ".ssa", ".vtt", ".sub", ".idx", ".sup":
		if stem == "" || strings.HasPrefix(stem, ".") || strings.HasPrefix(stem, "-") {
			return "subtitle", suffix
		}
	case ".jpg", ".jpeg", ".png", ".webp":
		switch stem {
		case "", "-poster", ".poster":
			return "poster", suffix
		case "-thumb", ".thumb":
			return "thumb", suffix
		case "-fanart", "-banner", "-landscape":
			return "art", suffix
		}
	}
	return "", ""
}
func Fingerprint(dirs map[string][]store.File) string {
	h := sha256.New()
	// Ignore user favorites. The listing order is deterministic across scans.
	enc := json.NewEncoder(h)
	paths := make([]string, 0, len(dirs))
	for d := range dirs {
		paths = append(paths, d)
	}
	slices.Sort(paths)
	for _, d := range paths {
		_ = enc.Encode(d)
		for _, f := range dirs[d] {
			_ = enc.Encode([]string{f.ID, f.Rev, f.Path})
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
func Preview(library, libRev string, settings Settings, videos []store.File, dirs map[string][]store.File) Plan {
	p := Plan{Library: library, LibraryRev: libRev, SettingsRev: settings.Rev, Snapshot: Fingerprint(dirs), Rows: []Rename{}, Files: []string{}}
	occupied := map[string]bool{}
	counts := map[string]int{}
	claims := map[string]int{}
	for _, list := range dirs {
		for _, f := range list {
			occupied[strings.ToLower(f.Path)] = true
		}
	}
	for _, video := range videos {
		p.Files = append(p.Files, video.ID)
		parsed := Parse(video.Name)
		base := parsed.Target(settings.Input)
		conflict := ""
		if parsed.Ambiguous || parsed.Number == 0 && parsed.Year == 0 {
			conflict = "ambiguous"
		}
		add := func(f store.File, suffix string, side bool) {
			name := base + suffix
			target := path.Join(path.Dir(video.Path), name)
			reason := conflict
			if base == "" || len(name) > 255 || strings.ContainsAny(name, "\\/:*?\"<>|\x00\n\r") || strings.TrimSpace(name) != name {
				reason = "invalid_name"
			}
			key := strings.ToLower(target)
			if occupied[key] && target != f.Path {
				reason = "exists"
			}
			counts[key]++
			claims[f.ID]++
			p.Rows = append(p.Rows, Rename{Ref{f.ID, f.Rev}, transfer.Path{Site: f.Site, Path: f.Path}, transfer.Path{Site: f.Site, Path: target}, side, reason})
		}
		add(video, path.Ext(video.Name), false)
		for _, peer := range dirs[path.Dir(video.Path)] {
			if kind, suffix := Companion(video, peer); kind != "" {
				add(peer, suffix, true)
			}
		}
	}
	for i, row := range p.Rows {
		if counts[strings.ToLower(row.To.Path)] > 1 || claims[row.Source.ID] > 1 {
			p.Rows[i].Conflict = "ambiguous"
		}
	}
	return p
}
func (p Plan) Safe() bool {
	if len(p.Rows) == 0 {
		return false
	}
	for _, r := range p.Rows {
		if r.Conflict != "" {
			return false
		}
	}
	return true
}
