package store

import (
	"path"
	"strings"
)

type Poster struct {
	ID   string  `json:"id"`
	Rev  string  `json:"rev"`
	Name string  `json:"name"`
	Size *string `json:"size"`
}

type mediaPage struct {
	query    Query
	snapshot string
	ids      []string
	posters  map[string]*Poster
}

var imageExts = []string{".jpg", ".jpeg", ".png", ".webp", ".avif", ".tbn"}

var videoPosterSuffixes = []string{
	"-poster", "_poster", ".poster",
	"-cover", "_cover", ".cover",
	"-thumb", "_thumb", ".thumb",
	"-thumbnail", "_thumbnail", ".thumbnail",
	"-still", "_still", ".still",
	"-keyart", "_keyart",
	"-landscape", "_landscape", ".landscape",
	"-fanart", "_fanart", ".fanart",
	"-backdrop", "_backdrop", ".backdrop",
}

var videoExtraArtSuffixes = []string{
	"-banner", "_banner", ".banner",
	"-clearlogo", "_clearlogo", ".clearlogo",
	"-clearart", "_clearart", ".clearart",
	"-logo", "_logo", ".logo",
	"-disc", "_disc", ".disc",
	"-discart", "_discart", ".discart",
	"-extrafanart", "-extrathumbs",
}

var dirArtAlways = map[string]bool{
	"fanart": true, "backdrop": true, "landscape": true, "banner": true,
	"thumb": true, "thumbnail": true, "clearlogo": true, "clearart": true,
	"logo": true, "disc": true, "discart": true, "keyart": true,
	"season-all-poster": true, "season-all-banner": true, "season-all-fanart": true, "season-all-landscape": true,
	"season-specials-poster": true, "season-specials-banner": true, "season-specials-fanart": true, "season-specials-landscape": true,
}

var dirNFOFiles = map[string]bool{
	"movie.nfo":  true,
	"tvshow.nfo": true,
	"season.nfo": true,
}

func isImageExt(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".avif", ".tbn":
		return true
	}
	return false
}

func isDirSeasonArtwork(stem string) bool {
	if !strings.HasPrefix(stem, "season") {
		return false
	}
	for _, suf := range []string{"-poster", "-banner", "-fanart", "-landscape", "-thumb", "-thumbnail"} {
		if strings.HasSuffix(stem, suf) {
			return true
		}
	}
	return false
}

func isNumberedDirArt(stem string) bool {
	for _, base := range []string{"fanart", "backdrop", "extrathumb", "thumb"} {
		if strings.HasPrefix(stem, base) && len(stem) > len(base) {
			rest := stem[len(base):]
			allDigits := true
			for i := 0; i < len(rest); i++ {
				if rest[i] < '0' || rest[i] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				return true
			}
		}
	}
	return false
}

func isVideoNumberedArt(stem, videoStem string) bool {
	for _, mid := range []string{"-fanart", "-backdrop", "-thumb", "-thumbnail", "_fanart", "_backdrop", "_thumb"} {
		prefix := videoStem + mid
		if strings.HasPrefix(stem, prefix) && len(stem) > len(prefix) {
			rest := stem[len(prefix):]
			allDigits := true
			for i := 0; i < len(rest); i++ {
				if rest[i] < '0' || rest[i] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				return true
			}
		}
	}
	return false
}

var folderPosterRank = map[string]int{
	"poster.jpg": 1, "poster.jpeg": 2, "poster.png": 3, "poster.webp": 4, "poster.avif": 5,
	"folder.jpg": 6, "folder.jpeg": 7, "folder.png": 8, "folder.webp": 9,
	"cover.jpg": 10, "cover.jpeg": 11, "cover.png": 12, "cover.webp": 13,
	"thumb.jpg": 14, "thumbnail.jpg": 15, "landscape.jpg": 16, "fanart.jpg": 17, "backdrop.jpg": 18,
}

func (s *Store) attachFolderPosters(site string, folders map[string]string, posters map[string]*Poster) error {
	if len(folders) == 0 {
		return nil
	}
	paths := make([]string, 0, len(folders))
	for p := range folders {
		paths = append(paths, p)
	}
	bestRank := make(map[string]int, len(folders))
	const chunkSize = 180
	for start := 0; start < len(paths); start += chunkSize {
		end := min(len(paths), start+chunkSize)
		batch := paths[start:end]
		args := make([]any, 0, len(batch)+1)
		args = append(args, site)
		for _, p := range batch {
			args = append(args, p)
		}
		q := "SELECT parent,id,rev,name,size FROM files WHERE site=? AND kind='photo' AND parent IN (?" +
			strings.Repeat(",?", len(batch)-1) +
			") AND lower(name) IN ('poster.jpg','poster.jpeg','poster.png','poster.webp','poster.avif','folder.jpg','folder.jpeg','folder.png','folder.webp','cover.jpg','cover.jpeg','cover.png','cover.webp','thumb.jpg','thumbnail.jpg','landscape.jpg','fanart.jpg','backdrop.jpg')"
		rows, err := s.query(q, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var parent string
			var p Poster
			if err := rows.Scan(&parent, &p.ID, &p.Rev, &p.Name, &p.Size); err != nil {
				rows.Close()
				return err
			}
			folderID := folders[parent]
			if folderID == "" {
				continue
			}
			rank := folderPosterRank[strings.ToLower(p.Name)]
			if rank == 0 {
				continue
			}
			if prev, ok := bestRank[folderID]; !ok || rank < prev || (rank == prev && p.Name < posters[folderID].Name) {
				copyP := p
				posters[folderID] = &copyP
				bestRank[folderID] = rank
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}
	return nil
}

// Called with the catalog gate held. Group only sibling files and do so
// before pagination. The raw index stays intact for transfers and scans.
func (s *Store) groupMedia(q Query, snapshot, sql string, args []any) error {
	q.Offset, q.Limit = 0, 0
	if s.art != nil && s.art.snapshot == snapshot && s.art.query == q {
		return nil
	}
	m := &mediaPage{query: q, snapshot: snapshot}
	var candidate bool
	if err := s.queryRow(
		"SELECT EXISTS(SELECT 1 FROM files WHERE site=? AND parent=? AND (kind IN ('video','folder') OR lower(name) IN ('movie.nfo','tvshow.nfo','season.nfo')))",
		q.Site, q.Dir,
	).Scan(&candidate); err != nil {
		return err
	}
	if !candidate {
		s.art = m
		return nil
	}
	rows, err := s.query("SELECT id,rev,name,size,kind,path FROM files "+sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var all []string
	videos := map[string]string{}
	videoFull := map[string]string{}
	folders := map[string]string{}
	names := map[string][]*Poster{}
	images := []*Poster{}
	for rows.Next() {
		var f Poster
		var kind, filePath string
		if err := rows.Scan(&f.ID, &f.Rev, &f.Name, &f.Size, &kind, &filePath); err != nil {
			return err
		}
		all = append(all, f.ID)
		name := strings.ToLower(f.Name)
		switch kind {
		case "video":
			videos[f.ID] = strings.TrimSuffix(name, path.Ext(name))
			videoFull[f.ID] = name
		case "folder":
			folders[filePath] = f.ID
		default:
			ext := path.Ext(name)
			if ext == ".nfo" || ext == ".vsmeta" || ext == ".bif" || ext == ".xml" || ext == ".metathumb" || isImageExt(ext) {
				copyF := f
				names[name] = append(names[name], &copyF)
				if isImageExt(ext) {
					images = append(images, &copyF)
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	hidden := map[string]bool{}
	m.posters = map[string]*Poster{}
	hasDirNFO := false
	for nfoName := range dirNFOFiles {
		if len(names[nfoName]) > 0 {
			hasDirNFO = true
			break
		}
	}
	singleOrDirNFO := len(videos) == 1 || hasDirNFO

	for id, stem := range videos {
		nfo := names[stem+".nfo"]
		for _, f := range nfo {
			hidden[f.ID] = true
		}
		// Synology Video Station / Jellyfin / MediaInfo per-video sidecars.
		for _, metaName := range []string{
			stem + ".vsmeta",
			videoFull[id] + ".vsmeta",
			stem + ".bif",
			stem + "-mediainfo.xml",
			stem + ".metathumb",
			stem + ".tbn",
		} {
			for _, f := range names[metaName] {
				hidden[f.ID] = true
			}
		}
		for _, k := range ArtworkKeys(stem, len(nfo) != 0, singleOrDirNFO) {
			for _, ext := range imageExts {
				for _, p := range names[k+ext] {
					hidden[p.ID] = true
					if m.posters[id] == nil || strings.ToLower(m.posters[id].Name) == k+ext && p.Name < m.posters[id].Name {
						m.posters[id] = p
					}
				}
			}
		}
		for _, suf := range videoExtraArtSuffixes {
			for _, ext := range imageExts {
				for _, p := range names[stem+suf+ext] {
					hidden[p.ID] = true
				}
			}
		}
		for _, img := range images {
			low := strings.ToLower(img.Name)
			imgStem := strings.TrimSuffix(low, path.Ext(low))
			if isVideoNumberedArt(imgStem, stem) {
				hidden[img.ID] = true
			}
		}
	}

	// Hide directory-level NFOs and artwork (e.g. movie.nfo, tvshow.nfo, season.nfo,
	// fanart.jpg, backdrop.jpg, thumbnail.jpg, season01-poster.jpg).
	if len(videos) > 0 || hasDirNFO {
		for nfoName := range dirNFOFiles {
			for _, f := range names[nfoName] {
				hidden[f.ID] = true
			}
		}
		for _, img := range images {
			low := strings.ToLower(img.Name)
			imgStem := strings.TrimSuffix(low, path.Ext(low))
			if dirArtAlways[imgStem] || isDirSeasonArtwork(imgStem) || isNumberedDirArt(imgStem) {
				hidden[img.ID] = true
				continue
			}
			if singleOrDirNFO && (imgStem == "poster" || imgStem == "folder" || imgStem == "cover") {
				hidden[img.ID] = true
			}
		}
	}

	if err := s.attachFolderPosters(q.Site, folders, m.posters); err != nil {
		return err
	}
	if len(hidden) > 0 {
		m.ids = all[:0]
		for _, id := range all {
			if !hidden[id] {
				m.ids = append(m.ids, id)
			}
		}
	}
	s.art = m
	return nil
}

// ArtworkKeys is shared by the read-only browser and cinema scan. Matching
// an ordinary photo to a video by stem alone could swallow a Live Photo.
func ArtworkKeys(stem string, nfo, single bool) []string {
	keys := make([]string, 0, len(videoPosterSuffixes)+10)
	keys = append(keys, stem+"-poster", stem+"_poster", stem+".poster")
	if nfo {
		keys = append(keys, stem)
	}
	keys = append(keys, videoPosterSuffixes[3:]...)
	for i := range keys {
		if i >= 3 && !(nfo && i == 3) {
			keys[i] = stem + keys[i]
		}
	}
	if single {
		keys = append(keys, "poster", "folder", "cover", "thumb", "thumbnail", "landscape", "fanart", "backdrop")
	}
	return keys
}
