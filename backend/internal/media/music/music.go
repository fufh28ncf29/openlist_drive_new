package music

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dhowden/tag"
)

type Song struct {
	ID       string  `json:"id"`
	File     string  `json:"fileId"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Album    string  `json:"album,omitempty"`
	Duration *int64  `json:"durationMs"`
	Cover    *string `json:"coverId"`
	FolderID string  `json:"folderId,omitempty"`
	Dir      string  `json:"folder,omitempty"`
	Revision string  `json:"fileRev,omitempty"`
}
type Track struct {
	Song
	Folder, Embedded, Sibling string
}

func Inspect(name, id string, b []byte) (v Track) {
	v.File = id
	v.ID = id
	v.Title = strings.TrimSuffix(name, path.Ext(name))
	if a, t, ok := strings.Cut(v.Title, " - "); ok {
		v.Artist = a
		v.Title = t
	}
	// A bad tag must not terminate the process that hosts the library scanner.
	defer func() { _ = recover() }()
	m, err := tag.ReadFrom(bytes.NewReader(b))
	if err != nil {
		return
	}
	if m.Title() != "" {
		v.Title = m.Title()
	}
	if m.Artist() != "" {
		v.Artist = m.Artist()
	}
	v.Album = m.Album()
	if l := m.Lyrics(); len(l) <= 1<<20 {
		v.Embedded = l
	}
	return
}

// Only return the embedded artwork, never the audio payload.
func Artwork(data []byte) (picture []byte) {
	defer func() { _ = recover() }()
	m, err := tag.ReadFrom(bytes.NewReader(data))
	if err == nil {
		if p := m.Picture(); p != nil && len(p.Data) <= 4<<20 {
			return p.Data
		}
	}
	return nil
}

type Line struct {
	Start       *int   `json:"startMs"`
	Text        string `json:"text"`
	Translation string `json:"translation,omitempty"`
}
type Lyrics struct {
	Rev    string `json:"rev"`
	Source string `json:"source"`
	Offset int    `json:"offsetMs"`
	Lines  []Line `json:"lines"`
}
type Correction struct {
	Text   string `json:"lrc"`
	Offset *int   `json:"offsetMs"`
}

var stamp = regexp.MustCompile(`^\[(\d{1,4}):([0-5]\d)(?:[.:](\d{1,3}))?\]`)
var offset = regexp.MustCompile(`(?i)^\[offset:([+-]?\d+)\]$`)
var meta = regexp.MustCompile(`(?i)^\[(ar|al|ti|by|length|re|ve|au):`)

func Parse(lrc, source, rev string) Lyrics {
	v := Lyrics{Rev: rev, Source: source, Lines: []Line{}}
	// Bound expanded output as a single line may contain many timestamps.
	remaining := 4 << 20
	seen := map[int]int{}
	for _, raw := range strings.Split(strings.TrimPrefix(lrc, "\ufeff"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || meta.MatchString(line) {
			continue
		}
		if match := offset.FindStringSubmatch(line); match != nil {
			v.Offset, _ = strconv.Atoi(match[1])
			continue
		}
		times := []int{}
		for {
			m := stamp.FindStringSubmatch(line)
			if m == nil {
				break
			}
			min, _ := strconv.Atoi(m[1])
			sec, _ := strconv.Atoi(m[2])
			ms, _ := strconv.Atoi((m[3] + "000")[:3])
			times = append(times, min*60000+sec*1000+ms)
			line = strings.TrimSpace(line[len(m[0]):])
		}
		count := max(1, len(times))
		if count > 16384-len(v.Lines) || len(line) > remaining/count {
			break
		}
		remaining -= count * len(line)
		if len(times) == 0 {
			v.Lines = append(v.Lines, Line{Text: line})
			continue
		}
		for _, t := range times {
			if i, ok := seen[t]; ok && v.Lines[i].Text != line && v.Lines[i].Translation == "" {
				v.Lines[i].Translation = line
				continue
			}
			seen[t] = len(v.Lines)
			v.Lines = append(v.Lines, Line{Start: &t, Text: line})
		}
	}
	sort.SliceStable(v.Lines, func(i, j int) bool {
		a, b := v.Lines[i].Start, v.Lines[j].Start
		return a != nil && (b == nil || *a < *b)
	})
	return v
}

var (
	lrclibBase  = "https://lrclib.net"
	neteaseBase = "https://music.163.com"
	qqBase      = "https://c.y.qq.com"
)

// ParseBilingual merges an optional translated LRC stream onto matching timestamps
// from the primary LRC stream (ported from OpenListDrive-Glass engine-go/internal/lyrics).
func ParseBilingual(raw, rawTranslation, source, rev string) Lyrics {
	v := Parse(raw, source, rev)
	if strings.TrimSpace(rawTranslation) == "" || len(v.Lines) == 0 {
		return v
	}
	trans := Parse(rawTranslation, source, rev)
	byTime := make(map[int]string, len(trans.Lines))
	for _, tl := range trans.Lines {
		if tl.Start != nil && tl.Text != "" {
			byTime[*tl.Start] = tl.Text
		}
	}
	for i := range v.Lines {
		if v.Lines[i].Start == nil || v.Lines[i].Translation != "" {
			continue
		}
		if tr, ok := byTime[*v.Lines[i].Start]; ok && tr != v.Lines[i].Text {
			v.Lines[i].Translation = tr
		}
	}
	return v
}

func lyricsClient() http.Client {
	return http.Client{
		Timeout:       7 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func searchQuery(t Song) string {
	title := strings.TrimSpace(t.Title)
	artist := strings.TrimSpace(t.Artist)
	if title == "" {
		return ""
	}
	if artist != "" {
		return artist + " " + title
	}
	return title
}

// Remote lookup is opt-in. Never send paths, tokens or file bytes.
func Lookup(ctx context.Context, t Song) (string, error) {
	if t.Title == "" || t.Artist == "" {
		return "", os.ErrInvalid
	}
	q := url.Values{"track_name": {t.Title}, "artist_name": {t.Artist}}
	if t.Album != "" {
		q.Set("album_name", t.Album)
	}
	req, e := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(lrclibBase, "/")+"/api/get?"+q.Encode(), nil)
	if e != nil {
		return "", e
	}
	req.Header.Set("User-Agent", "OpenListDrive/1.0")
	client := lyricsClient()
	res, e := client.Do(req)
	if e != nil {
		return "", e
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return "", os.ErrNotExist
	}
	var out struct{ SyncedLyrics, PlainLyrics string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil {
		return "", errors.New("lyrics unavailable")
	}
	if out.SyncedLyrics != "" {
		return out.SyncedLyrics, nil
	}
	return out.PlainLyrics, nil
}

// LookupNetEase fetches synced lyrics and optional Chinese translation from NetEase Cloud Music.
// Ported from OpenListDrive-Glass engine-go/internal/lyrics/lyrics.go.
func LookupNetEase(ctx context.Context, t Song) (mainLRC, transLRC string, err error) {
	q := searchQuery(t)
	if q == "" {
		return "", "", os.ErrInvalid
	}
	client := lyricsClient()
	base := strings.TrimRight(neteaseBase, "/")
	req, e := http.NewRequestWithContext(ctx, "GET", base+"/api/search/get/web?s="+url.QueryEscape(q)+"&type=1&limit=3", nil)
	if e != nil {
		return "", "", e
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", "https://music.163.com/")
	res, e := client.Do(req)
	if e != nil {
		return "", "", e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", "", errors.New("netease search unavailable")
	}
	var sr struct {
		Result struct {
			Songs []struct {
				ID int64 `json:"id"`
			} `json:"songs"`
		} `json:"result"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&sr) != nil || len(sr.Result.Songs) == 0 {
		return "", "", os.ErrNotExist
	}
	lreq, e := http.NewRequestWithContext(ctx, "GET", base+"/api/song/lyric?id="+strconv.FormatInt(sr.Result.Songs[0].ID, 10)+"&lv=1&tv=1", nil)
	if e != nil {
		return "", "", e
	}
	lreq.Header.Set("User-Agent", "Mozilla/5.0")
	lreq.Header.Set("Referer", "https://music.163.com/")
	lres, e := client.Do(lreq)
	if e != nil {
		return "", "", e
	}
	defer lres.Body.Close()
	if lres.StatusCode != 200 {
		return "", "", errors.New("netease lyric unavailable")
	}
	var lr struct {
		Lrc struct {
			Lyric string `json:"lyric"`
		} `json:"lrc"`
		Tlyric struct {
			Lyric string `json:"lyric"`
		} `json:"tlyric"`
	}
	if json.NewDecoder(io.LimitReader(lres.Body, 512<<10)).Decode(&lr) != nil {
		return "", "", errors.New("netease lyric malformed")
	}
	if strings.TrimSpace(lr.Lrc.Lyric) == "" {
		return "", "", os.ErrNotExist
	}
	return lr.Lrc.Lyric, lr.Tlyric.Lyric, nil
}

// LookupQQ fetches synced lyrics and optional translation from QQ Music.
// Ported from OpenListDrive-Glass engine-go/internal/lyrics/lyrics.go.
func LookupQQ(ctx context.Context, t Song) (mainLRC, transLRC string, err error) {
	q := searchQuery(t)
	if q == "" {
		return "", "", os.ErrInvalid
	}
	client := lyricsClient()
	base := strings.TrimRight(qqBase, "/")
	req, e := http.NewRequestWithContext(ctx, "GET", base+"/soso/fcgi-bin/client_search_cp?w="+url.QueryEscape(q)+"&p=1&n=3&format=json", nil)
	if e != nil {
		return "", "", e
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", "https://y.qq.com/")
	res, e := client.Do(req)
	if e != nil {
		return "", "", e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", "", errors.New("qq search unavailable")
	}
	var sr struct {
		Data struct {
			Song struct {
				List []struct {
					SongMid string `json:"songmid"`
				} `json:"list"`
			} `json:"song"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&sr) != nil || len(sr.Data.Song.List) == 0 || sr.Data.Song.List[0].SongMid == "" {
		return "", "", os.ErrNotExist
	}
	lreq, e := http.NewRequestWithContext(ctx, "GET", base+"/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid="+url.QueryEscape(sr.Data.Song.List[0].SongMid)+"&format=json&nobase64=1", nil)
	if e != nil {
		return "", "", e
	}
	lreq.Header.Set("User-Agent", "Mozilla/5.0")
	lreq.Header.Set("Referer", "https://y.qq.com/")
	lres, e := client.Do(lreq)
	if e != nil {
		return "", "", e
	}
	defer lres.Body.Close()
	if lres.StatusCode != 200 {
		return "", "", errors.New("qq lyric unavailable")
	}
	var lr struct {
		Lyric string `json:"lyric"`
		Trans string `json:"trans"`
	}
	if json.NewDecoder(io.LimitReader(lres.Body, 512<<10)).Decode(&lr) != nil {
		return "", "", errors.New("qq lyric malformed")
	}
	if strings.TrimSpace(lr.Lyric) == "" {
		return "", "", os.ErrNotExist
	}
	return lr.Lyric, lr.Trans, nil
}

// LookupSource dispatches opt-in remote lyrics retrieval across lrclib, netease, qq, or online cascade.
func LookupSource(ctx context.Context, source string, t Song) (mainLRC, transLRC, resolved string, err error) {
	switch source {
	case "lrclib":
		text, e := Lookup(ctx, t)
		return text, "", "lrclib", e
	case "netease":
		m, tr, e := LookupNetEase(ctx, t)
		return m, tr, "netease", e
	case "qq":
		m, tr, e := LookupQQ(ctx, t)
		return m, tr, "qq", e
	case "online":
		var lastErr error
		if t.Artist != "" {
			if text, e := Lookup(ctx, t); e == nil && strings.TrimSpace(text) != "" {
				return text, "", "lrclib", nil
			} else if e != nil && !errors.Is(e, os.ErrNotExist) {
				lastErr = e
			}
		}
		if m, tr, e := LookupNetEase(ctx, t); e == nil && strings.TrimSpace(m) != "" {
			return m, tr, "netease", nil
		} else if e != nil && !errors.Is(e, os.ErrNotExist) {
			lastErr = e
		}
		if m, tr, e := LookupQQ(ctx, t); e == nil && strings.TrimSpace(m) != "" {
			return m, tr, "qq", nil
		} else if e != nil && !errors.Is(e, os.ErrNotExist) {
			lastErr = e
		}
		if lastErr != nil {
			return "", "", "none", lastErr
		}
		return "", "", "none", os.ErrNotExist
	default:
		return "", "", "none", os.ErrInvalid
	}
}

type PlaylistInput struct {
	Site   string   `json:"siteId"`
	Name   string   `json:"name"`
	Tracks []string `json:"trackIds"`
}
type Playlist struct {
	ID  string `json:"id"`
	Rev string `json:"rev"`
	PlaylistInput
}
