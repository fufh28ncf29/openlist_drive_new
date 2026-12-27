package cinema

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrUnavailable = errors.New("provider unavailable")

type Match struct {
	Candidate
	Alias, Image string
}

var ids = map[string]*regexp.Regexp{"imdb": regexp.MustCompile(`^tt[0-9]{5,12}$`), "douban": regexp.MustCompile(`^[0-9]{1,12}$`)}

func ValidID(provider, id string) bool { return ids[provider] != nil && ids[provider].MatchString(id) }

var client = &http.Client{Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var throttle struct {
	sync.Mutex
	next map[string]time.Time
}

func fetch(ctx context.Context, key, endpoint string, limit int64) ([]byte, error) {
	throttle.Lock()
	if throttle.next == nil {
		throttle.next = map[string]time.Time{}
	}
	delay := time.Until(throttle.next[key])
	if delay > time.Second {
		throttle.Unlock()
		return nil, ErrUnavailable
	}
	throttle.next[key] = time.Now().Add(max(0, delay) + 500*time.Millisecond)
	throttle.Unlock()
	if delay > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OpenListDrive/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 || resp.StatusCode == 403 {
		throttle.Lock()
		throttle.next[key] = time.Now().Add(time.Minute)
		throttle.Unlock()
	}
	if resp.StatusCode != 200 {
		return nil, ErrUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, ErrUnavailable
	}
	return b, nil
}
func Image(ctx context.Context, source string) ([]byte, error) {
	u, e := url.Parse(source)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !(u.Host == "m.media-amazon.com" || strings.HasSuffix(u.Host, ".doubanio.com")) {
		return nil, ErrUnavailable
	}
	return fetch(ctx, "poster", u.String(), 10<<20)
}
func decode(provider string, b []byte) ([]Match, error) {
	var matches []Match
	add := func(id, title, alias, img string, year int) {
		if !ValidID(provider, id) || title == "" || len(title) > 512 || len(matches) >= 30 {
			return
		}
		matches = append(matches, Match{Candidate{provider, id, title, year, 0}, alias, img})
	}
	if provider == "douban" {
		var items []struct {
			ID, Title, Img, Year, Type string
			Alias                      string `json:"sub_title"`
		}
		if json.Unmarshal(b, &items) != nil {
			return nil, ErrUnavailable
		}
		for _, x := range items {
			if x.Type == "movie" || x.Type == "tv" {
				y, _ := strconv.Atoi(x.Year)
				add(x.ID, x.Title, x.Alias, x.Img, y)
			}
		}
	} else {
		var response struct {
			D []struct {
				ID, L string
				Y     int
				I     struct{ ImageURL string }
			}
		}
		if json.Unmarshal(b, &response) != nil || response.D == nil {
			return nil, ErrUnavailable
		}
		for _, x := range response.D {
			add(x.ID, x.L, "", x.I.ImageURL, x.Y)
		}
	}
	return matches, nil
}
func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }

// Suggestions never authorize a write. For automated matches require an exact
// normalized title and year, or the exact external ID from an existing NFO.
func Search(ctx context.Context, providers []string, q string, year int, external string) ([]Match, error) {
	out := []Match{}
	success := false
	for _, provider := range providers {
		term := strings.TrimSpace(q)
		if external != "" && !ValidID(provider, external) {
			continue
		}
		if external != "" && term == "" {
			m := Match{Candidate: Candidate{Provider: provider, External: external, Score: 1}}
			n := Detail(ctx, m, "zh-CN")
			if n.Title != "" {
				m.Title = n.Title
				m.Year = n.Year
				out = append(out, m)
				success = true
				continue
			}
			if term == "" {
				term = external
			}
		}
		if term == "" || len(term) > 512 {
			continue
		}
		endpoint := "https://movie.douban.com/j/subject_suggest?q=" + url.QueryEscape(term)
		if provider == "imdb" {
			endpoint = "https://v3.sg.media-imdb.com/suggestion/x/" + url.PathEscape(term) + ".json"
		}
		b, err := fetch(ctx, provider, endpoint, 1<<20)
		if err != nil {
			continue
		}
		list, err := decode(provider, b)
		if err != nil {
			continue
		}
		success = true
		for _, m := range list {
			if external != "" && m.External != external {
				continue
			}
			if external == "" && year != 0 && m.Year != 0 && year != m.Year {
				continue
			}
			m.Score = 0.35
			if normalize(m.Title) == normalize(q) || m.Alias != "" && normalize(m.Alias) == normalize(q) {
				m.Score = 0.85
				if year != 0 && m.Year == year {
					m.Score = 1
				}
			}
			if external != "" {
				m.Score = 1
			}
			out = append(out, m)
		}
	}
	if !success {
		return nil, ErrUnavailable
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out, nil
}

var ld = regexp.MustCompile(`(?is)<script[^>]*type=["']application/ld\+json["'][^>]*>(.*?)</script>`)

func Detail(ctx context.Context, m Match, language string) NFO {
	n := NFO{Title: m.Title, Original: m.Alias, Year: m.Year, IDs: []UniqueID{{m.Provider, m.External}}}
	if !ValidID(m.Provider, m.External) {
		return NFO{}
	}
	if !strings.HasPrefix(strings.ToLower(language), "zh") && m.Alias != "" {
		n.Title = m.Alias
		n.Original = m.Title
	}
	endpoint := "https://movie.douban.com/subject/" + m.External + "/"
	if m.Provider == "imdb" {
		endpoint = "https://www.imdb.com/title/" + m.External + "/"
	}
	b, err := fetch(ctx, m.Provider, endpoint, 4<<20)
	if err != nil {
		return n
	}
	for _, group := range ld.FindAllSubmatch(b, 8) {
		var d struct {
			Type          string `json:"@type"`
			Name          string
			DatePublished string
			Description   string
			Genre         json.RawMessage
		}
		if json.Unmarshal(group[1], &d) != nil || !slices.Contains([]string{"Movie", "TVSeries", "TVEpisode", "VideoObject"}, d.Type) {
			continue
		}
		if n.Title == "" {
			n.Title = d.Name
		}
		if n.Year == 0 && len(d.DatePublished) >= 4 {
			n.Year, _ = strconv.Atoi(d.DatePublished[:4])
		}
		n.Plot = d.Description
		if json.Unmarshal(d.Genre, &n.Genres) != nil {
			var one string
			if json.Unmarshal(d.Genre, &one) == nil && one != "" {
				n.Genres = []string{one}
			}
		}
		break
	}
	return n
}
