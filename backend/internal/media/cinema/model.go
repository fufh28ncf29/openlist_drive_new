package cinema

import (
	"encoding/xml"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	ptn "github.com/middelink/go-parse-torrent-name"
	"github.com/moistari/rls"
)

type Input struct {
	Providers []string `json:"providers"`
	Movie     string   `json:"moviePattern"`
	Episode   string   `json:"episodePattern"`
	ScanFetch bool     `json:"autoScrape,omitempty"`
	Auto      bool     `json:"autoOrganize"`
	Write     bool     `json:"writeback"`
	Language  string   `json:"language"`
	TmdbKey   string   `json:"tmdbApiKey,omitempty"`
	TmdbBase  string   `json:"tmdbApiBase,omitempty"`
}
type Settings struct {
	Input
	HasTmdbKey bool   `json:"hasTmdbKey,omitempty"`
	Rev        string `json:"rev"`
	Site       string `json:"siteId"`
}

func Defaults(site string) Settings {
	return Settings{Input: Input{Providers: []string{}, Movie: "{title} ({year})", Episode: "{title} - S{season}E{episode}", Language: "zh-CN"}, Rev: "0", Site: site}
}
func Providers(names []string) bool {
	if names == nil || len(names) > 4 {
		return false
	}
	for i, v := range names {
		if v != "imdb" && v != "douban" && v != "tmdb" && v != "bangumi" || slices.Contains(names[:i], v) {
			return false
		}
	}
	return true
}
func (i Input) Valid() bool {
	if !Providers(i.Providers) || !regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`).MatchString(i.Language) || len(i.Language) > 32 {
		return false
	}
	if len(i.TmdbKey) > 256 || len(i.TmdbBase) > 256 {
		return false
	}
	if i.TmdbBase != "" && !strings.HasPrefix(i.TmdbBase, "https://") {
		return false
	}
	for _, s := range []string{i.Movie, i.Episode} {
		rest := strings.NewReplacer("{title}", "", "{year}", "", "{season}", "", "{episode}", "").Replace(s)
		if len(s) > 180 || !strings.Contains(s, "{title}") || strings.ContainsAny(rest, "{}\\/:*?\"<>|\x00\r\n") {
			return false
		}
	}
	return !strings.Contains(i.Movie, "{season}") && !strings.Contains(i.Movie, "{episode}") && strings.Contains(i.Episode, "{season}") && strings.Contains(i.Episode, "{episode}")
}

type Resume struct {
	File     string `json:"fileId"`
	Position int64  `json:"positionMs"`
	Duration int64  `json:"durationMs"`
	Updated  string `json:"updatedAt"`
	Finished bool   `json:"completed"`
}

type Title struct {
	Resume   *Resume           `json:"resume,omitempty"`
	ID       string            `json:"id"`
	Rev      string            `json:"rev"`
	Library  string            `json:"libraryId"`
	Name     string            `json:"name"`
	Original string            `json:"originalName,omitempty"`
	Year     int               `json:"year,omitempty"`
	Summary  string            `json:"summary,omitempty"`
	Genres   []string          `json:"genres"`
	Poster   *string           `json:"posterId"`
	Files    []string          `json:"fileIds"`
	External map[string]string `json:"externalIds"`
	Locked   []string          `json:"locked"`
	Watched  bool              `json:"watched"`
}
type Episode struct {
	ID      string `json:"id"`
	Season  int    `json:"season"`
	Number  int    `json:"number"`
	Title   string `json:"title"`
	File    string `json:"fileId"`
	Watched bool   `json:"watched"`
}
type Record struct {
	Title
	Episodes []Episode
	Image    string
}
type Patch struct {
	Name    *string   `json:"name"`
	Year    *int      `json:"year"`
	Summary *string   `json:"summary"`
	Genres  *[]string `json:"genres"`
	Poster  *string   `json:"posterId"`
	Locked  []string  `json:"locked"`
}

func (r *Record) Edit(p Patch) bool {
	if p.Name == nil && p.Year == nil && p.Summary == nil && p.Genres == nil && p.Poster == nil && p.Locked == nil {
		return false
	}
	if p.Locked != nil {
		r.Locked = []string{}
		for _, v := range p.Locked {
			if !slices.Contains([]string{"name", "year", "summary", "genres", "posterId"}, v) || slices.Contains(r.Locked, v) {
				return false
			}
			r.Locked = append(r.Locked, v)
		}
	}
	lock := func(k string) {
		if !slices.Contains(r.Locked, k) {
			r.Locked = append(r.Locked, k)
		}
	}
	if p.Name != nil {
		r.Name = strings.TrimSpace(*p.Name)
		if r.Name == "" || len(r.Name) > 512 {
			return false
		}
		lock("name")
	}
	if p.Year != nil {
		if *p.Year < 1800 || *p.Year > 2200 {
			return false
		}
		r.Year = *p.Year
		lock("year")
	}
	if p.Summary != nil {
		r.Summary = *p.Summary
		lock("summary")
	}
	if p.Genres != nil {
		r.Genres = *p.Genres
		lock("genres")
	}
	if p.Poster != nil {
		r.Poster = p.Poster
		lock("posterId")
	}
	return true
}

type Watched struct {
	Watched bool   `json:"watched"`
	Rev     string `json:"rev,omitempty"`
}
type Request struct {
	Library string   `json:"libraryId"`
	Files   []string `json:"fileIds,omitempty"`
}
type Apply struct {
	MetadataOnly  bool   `json:"metadataOnly,omitempty"`
	Rev           string `json:"rev"`
	Scrape        bool   `json:"scrape"`
	Write         bool   `json:"writeback"`
	SkipConflicts bool   `json:"skipConflicts,omitempty"`
}
type Candidate struct {
	Provider string  `json:"provider"`
	External string  `json:"externalId"`
	Title    string  `json:"title"`
	Year     int     `json:"year,omitempty"`
	Score    float64 `json:"score"`
}
type Scrape struct {
	Files     []string   `json:"fileIds"`
	Providers []string   `json:"providers"`
	Match     *Candidate `json:"match,omitempty"`
	Overwrite bool       `json:"overwrite"`
}
type Writeback struct {
	Files     []string `json:"fileIds"`
	Kinds     []string `json:"kinds"`
	Overwrite bool     `json:"overwrite"`
}
type Ref struct {
	ID  string `json:"id"`
	Rev string `json:"rev"`
}
type Proposal struct {
	Parsed
	Basis  string
	Lookup string
	Match  *Match
}

type Rename struct {
	Group    string        `json:"groupId"`
	Basis    string        `json:"basis"`
	Lookup   string        `json:"lookup,omitempty"`
	Source   Ref           `json:"source"`
	From     transfer.Path `json:"from"`
	To       transfer.Path `json:"to"`
	Sidecar  bool          `json:"sidecar"`
	Conflict string        `json:"conflict,omitempty"`
}
type Plan struct {
	Proposals                                               map[string]Proposal
	ID, Rev, Library, LibraryRev, SettingsRev, Owner, Claim string
	Expires                                                 time.Time
	Files                                                   []string
	Rows                                                    []Rename
	Snapshot                                                string
}
type Parsed struct {
	Name                 string
	Year, Season, Number int
	Ambiguous            bool
}

var episode = regexp.MustCompile(`(?i)(?:(?:^|[ ._\-\[])(?:s(\d{1,2})[ ._\-]*e(\d{1,4})|(\d{1,2})x(\d{1,4}))|第\s*(\d{1,2})\s*季[ ._\-]*第?\s*(\d{1,4})\s*[集話话])`)
var simpleEpisode = regexp.MustCompile(`(?i)(?:第\s*(\d{1,4})\s*[集話话]|[ ._\-]+ep[ ._-]*(\d{1,4})(?:\D|$))`)
var multi = regexp.MustCompile(`(?i)e\d+(?:[-_. ]?e|-)\d+`)
var year = regexp.MustCompile(`(?:^|[ ._\-(\[])(18\d\d|19\d\d|20\d\d)(?:$|[ ._\-)\]])`)
var quality = regexp.MustCompile(`(?i)[ ._\-\[]+(?:2160p|1080[pi]|720p|4k|web[ ._-]?dl|bluray|blu-ray|remux|x26[45]|h\.?26[45]|hevc|hdr10?|webrip)\b`)
var sep = regexp.MustCompile(`[._\s]+`)

func Stem(s string) string { return strings.TrimSuffix(s, path.Ext(s)) }

// A malformed release name must not terminate the shared jobs worker.
func Parse(name string) (parsed Parsed) {
	defer func() {
		if recover() != nil {
			parsed = Parsed{Name: Stem(name), Ambiguous: true}
		}
	}()
	s := Stem(name)
	p := Parsed{}
	release := rls.ParseString(s)
	cut := len(s)
	if m := episode.FindStringSubmatchIndex(s); m != nil {
		for j := 2; j < len(m); j += 4 {
			if m[j] >= 0 {
				p.Season, _ = strconv.Atoi(s[m[j]:m[j+1]])
				p.Number, _ = strconv.Atoi(s[m[j+2]:m[j+3]])
				break
			}
		}
		cut = m[0]
		p.Ambiguous = multi.MatchString(s) || len(episode.FindAllString(s, 2)) > 1
	}
	if p.Number == 0 {
		if m := simpleEpisode.FindStringSubmatchIndex(s); m != nil {
			k := 2
			if m[k] < 0 {
				k = 4
			}
			p.Number, _ = strconv.Atoi(s[m[k]:m[k+1]])
			p.Season = 1
			cut = m[0]
			p.Ambiguous = len(simpleEpisode.FindAllString(s, 2)) > 1 || multi.MatchString(s)
		}
	}
	if m := year.FindStringSubmatchIndex(s[:cut]); m != nil && m[0] > 0 {
		p.Year, _ = strconv.Atoi(s[m[2]:m[3]])
		cut = m[0]
	}
	if m := quality.FindStringIndex(s[:cut]); m != nil {
		cut = m[0]
	}
	// Use rls for tagged releases, preserving the original text for regional
	// episode syntax and leaving untagged personal names alone.
	if release.Title != "" && (release.Resolution != "" || release.Source != "" || len(release.Codec) > 0) {
		if p.Year == 0 && release.Year >= 1800 && release.Year <= 2200 {
			p.Year = release.Year
		}
		if p.Number == 0 && release.Series > 0 && release.Episode > 0 {
			p.Season, p.Number = release.Series, release.Episode
		}
		if !strings.Contains(s, "第") && (cut == len(s) || strings.HasPrefix(s, "[") || release.Year == p.Year && p.Year != 0 && p.Number == 0) {
			s = release.Title
			cut = len(s)
		}
	} else if cut == len(s) {
		if t, err := ptn.Parse(name); err == nil && t != nil && t.Title != "" && (t.Resolution != "" || t.Quality != "" || t.Codec != "") {
			s = t.Title
			cut = len(s)
			p.Year = t.Year
		}
	}
	p.Name = strings.Trim(sep.ReplaceAllString(s[:cut], " "), " -[]()")
	if p.Name == "" {
		p.Name = Stem(name)
		p.Ambiguous = true
	}
	return p
}
func (p Parsed) Target(i Input) string {
	pattern := i.Movie
	if p.Number != 0 {
		pattern = i.Episode
	}
	y := ""
	if p.Year > 0 {
		y = strconv.Itoa(p.Year)
	}
	s := strings.NewReplacer("{title}", p.Name, "{year}", y, "{season}", fmt.Sprintf("%02d", p.Season), "{episode}", fmt.Sprintf("%02d", p.Number)).Replace(pattern)
	return strings.TrimSpace(strings.ReplaceAll(s, "()", ""))
}

type UniqueID struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}
type NFOStreamVideo struct {
	Codec  string `xml:"codec,omitempty"`
	Width  int    `xml:"width,omitempty"`
	Height int    `xml:"height,omitempty"`
	Secs   int    `xml:"durationinseconds,omitempty"`
}
type NFOStreamAudio struct {
	Codec    string `xml:"codec,omitempty"`
	Channels int    `xml:"channels,omitempty"`
}
type NFOStreamDetails struct {
	Video *NFOStreamVideo `xml:"video,omitempty"`
	Audio *NFOStreamAudio `xml:"audio,omitempty"`
}
type NFOFileInfo struct {
	StreamDetails *NFOStreamDetails `xml:"streamdetails,omitempty"`
}
type PersonalInfo struct {
	RecordedAt string
	DurationMs int64
	Width      int
	Height     int
	VideoCodec string
	AudioCodec string
	Channels   int
}
type NFO struct {
	XMLName   xml.Name
	Title     string       `xml:"title"`
	Show      string       `xml:"showtitle,omitempty"`
	Original  string       `xml:"originaltitle,omitempty"`
	Year      int          `xml:"year,omitempty"`
	Premiered string       `xml:"premiered,omitempty"`
	Runtime   int          `xml:"runtime,omitempty"`
	Plot      string       `xml:"plot,omitempty"`
	Genres    []string     `xml:"genre"`
	Tags      []string     `xml:"tag,omitempty"`
	IDs       []UniqueID   `xml:"uniqueid"`
	IMDb      string       `xml:"imdbid,omitempty"`
	Season    int          `xml:"season,omitempty"`
	Number    int          `xml:"episode,omitempty"`
	FileInfo  *NFOFileInfo `xml:"fileinfo,omitempty"`
}

func Decode(b []byte) (NFO, error) {
	var v NFO
	if err := xml.Unmarshal(b, &v); err != nil {
		return NFO{}, err
	}
	if !slices.Contains([]string{"movie", "episodedetails", "tvshow"}, v.XMLName.Local) {
		return NFO{}, fmt.Errorf("invalid NFO")
	}
	return v, nil
}
func (r Record) Encode(id string) ([]byte, error) {
	n := NFO{XMLName: xml.Name{Local: "movie"}, Title: r.Name, Year: r.Year, Plot: r.Summary, Genres: r.Genres, Original: r.Original}
	for _, e := range r.Episodes {
		if e.File == id {
			n.XMLName.Local = "episodedetails"
			n.Show = r.Name
			n.Title = e.Title
			n.Season = e.Season
			n.Number = e.Number
		}
	}
	for _, k := range []string{"tmdb", "imdb", "douban", "bangumi"} {
		if v := r.External[k]; v != "" {
			n.IDs = append(n.IDs, UniqueID{k, v})
		}
	}
	b, err := xml.MarshalIndent(n, "", "  ")
	return append([]byte(xml.Header), b...), err
}

// EncodePersonal produces a Kodi/Emby/Glass-compatible local NFO for personal
// videos without querying any external scraper (ported from Glass personal.mjs).
func (r Record) EncodePersonal(info PersonalInfo) ([]byte, error) {
	yearVal := r.Year
	premiered := ""
	if info.RecordedAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, info.RecordedAt); err == nil {
			premiered = t.Format("2006-01-02")
			if yearVal == 0 {
				yearVal = t.Year()
			}
		} else if len(info.RecordedAt) >= 10 {
			premiered = info.RecordedAt[:10]
			if yearVal == 0 {
				yearVal, _ = strconv.Atoi(info.RecordedAt[:4])
			}
		}
	}
	n := NFO{
		XMLName:   xml.Name{Local: "movie"},
		Title:     r.Name,
		Year:      yearVal,
		Premiered: premiered,
		Plot:      r.Summary,
		Genres:    r.Genres,
		Tags:      []string{"个人视频"},
	}
	if info.DurationMs > 0 {
		n.Runtime = max(1, int((info.DurationMs+30000)/60000))
	}
	var sd NFOStreamDetails
	if info.Width > 0 || info.Height > 0 || info.DurationMs > 0 || info.VideoCodec != "" {
		sd.Video = &NFOStreamVideo{
			Codec:  info.VideoCodec,
			Width:  info.Width,
			Height: info.Height,
			Secs:   int(info.DurationMs / 1000),
		}
	}
	if info.AudioCodec != "" || info.Channels > 0 {
		sd.Audio = &NFOStreamAudio{
			Codec:    info.AudioCodec,
			Channels: info.Channels,
		}
	}
	if sd.Video != nil || sd.Audio != nil {
		n.FileInfo = &NFOFileInfo{StreamDetails: &sd}
	}
	b, err := xml.MarshalIndent(n, "", "  ")
	return append([]byte(xml.Header), b...), err
}
func (r *Record) Merge(n NFO, poster *store.File, overwrite bool) {
	can := func(key string) bool { return !slices.Contains(r.Locked, key) }
	if n.Show != "" {
		n.Title = n.Show
	} else if n.XMLName.Local == "episodedetails" {
		n.Title = ""
	}
	if can("name") && n.Title != "" && (overwrite || r.Name == "") {
		r.Name = n.Title
	}
	if n.Original != "" && (overwrite || r.Original == "") {
		r.Original = n.Original
	}
	if can("year") && n.Year > 0 && (overwrite || r.Year == 0) {
		r.Year = n.Year
	}
	if can("summary") && n.Plot != "" && (overwrite || r.Summary == "") {
		r.Summary = n.Plot
	}
	if can("genres") && len(n.Genres) > 0 && (overwrite || len(r.Genres) == 0) {
		r.Genres = n.Genres
	}
	if can("posterId") && poster != nil && (overwrite || r.Poster == nil) {
		id := poster.ID
		r.Poster = &id
	}
	if n.IMDb != "" {
		n.IDs = append(n.IDs, UniqueID{"imdb", n.IMDb})
	}
	for _, v := range n.IDs {
		if v.Value != "" && (overwrite || r.External[v.Type] == "") {
			r.External[v.Type] = v.Value
		}
	}
}
