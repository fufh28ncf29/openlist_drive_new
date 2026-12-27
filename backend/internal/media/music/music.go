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

// Remote lookup is opt-in. Never send paths, tokens or file bytes.
func Lookup(ctx context.Context, t Song) (string, error) {
	if t.Title == "" || t.Artist == "" {
		return "", os.ErrInvalid
	}
	q := url.Values{"track_name": {t.Title}, "artist_name": {t.Artist}}
	if t.Album != "" {
		q.Set("album_name", t.Album)
	}
	req, e := http.NewRequestWithContext(ctx, "GET", "https://lrclib.net/api/get?"+q.Encode(), nil)
	if e != nil {
		return "", e
	}
	req.Header.Set("User-Agent", "OpenListDrive/1.0")
	client := http.Client{Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
