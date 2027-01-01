package cinema

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrUnavailable = errors.New("provider unavailable")

// ProviderConfig holds optional API settings for TMDB v3 & Bangumi official endpoints
// (ported from OpenListDrive-Glass engine-go/internal/scraper/scraper.go).
type ProviderConfig struct {
	TmdbAPIKey    string
	TmdbAPIBase   string
	TmdbImageBase string
	BangumiBase   string
}

func DefaultProviderConfig() ProviderConfig {
	return ProviderConfig{
		TmdbAPIKey:    strings.TrimSpace(os.Getenv("DRIVE_TMDB_API_KEY")),
		TmdbAPIBase:   "https://api.themoviedb.org/3",
		TmdbImageBase: "https://image.tmdb.org/t/p/w500",
		BangumiBase:   "https://api.bgm.tv",
	}
}

func normalizeProviderConfig(cfg ProviderConfig) ProviderConfig {
	def := DefaultProviderConfig()
	if strings.TrimSpace(cfg.TmdbAPIKey) == "" {
		cfg.TmdbAPIKey = def.TmdbAPIKey
	}
	if strings.TrimSpace(cfg.TmdbAPIBase) == "" {
		cfg.TmdbAPIBase = def.TmdbAPIBase
	}
	if strings.TrimSpace(cfg.TmdbImageBase) == "" {
		cfg.TmdbImageBase = def.TmdbImageBase
	}
	if strings.TrimSpace(cfg.BangumiBase) == "" {
		cfg.BangumiBase = def.BangumiBase
	}
	return cfg
}

type Match struct {
	Candidate
	Alias, Image string
}

var ids = map[string]*regexp.Regexp{
	"imdb":    regexp.MustCompile(`^tt[0-9]{5,12}$`),
	"douban":  regexp.MustCompile(`^[0-9]{1,12}$`),
	"bangumi": regexp.MustCompile(`^[0-9]{1,12}$`),
	"tmdb":    regexp.MustCompile(`^(?:(movie|tv):)?[0-9]{1,10}$`),
}

func ValidID(provider, id string) bool { return ids[provider] != nil && ids[provider].MatchString(id) }

var client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var throttle struct {
	sync.Mutex
	next map[string]time.Time
}

func fetchReq(ctx context.Context, key, method, endpoint string, body []byte, contentType string, limit int64) ([]byte, error) {
	throttle.Lock()
	if throttle.next == nil {
		throttle.next = map[string]time.Time{}
	}
	delay := time.Until(throttle.next[key])
	if delay > time.Second {
		throttle.Unlock()
		return nil, ErrUnavailable
	}
	throttle.next[key] = time.Now().Add(max(0, delay) + 250*time.Millisecond)
	throttle.Unlock()
	if delay > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OpenListDrive/1.0")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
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

func fetch(ctx context.Context, key, endpoint string, limit int64) ([]byte, error) {
	return fetchReq(ctx, key, http.MethodGet, endpoint, nil, "", limit)
}

func Image(ctx context.Context, source string) ([]byte, error) {
	u, e := url.Parse(source)
	trustedHost := u != nil && (u.Host == "m.media-amazon.com" ||
		u.Host == "image.tmdb.org" ||
		u.Host == "lain.bgm.tv" ||
		strings.HasSuffix(u.Host, ".doubanio.com"))
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !trustedHost {
		return nil, ErrUnavailable
	}
	return fetch(ctx, "poster", u.String(), 10<<20)
}

func parseYear(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

func decode(provider string, b []byte) ([]Match, error) {
	var matches []Match
	add := func(id, title, alias, img string, year int) {
		if !ValidID(provider, id) || title == "" || len(title) > 512 || len(matches) >= 30 {
			return
		}
		matches = append(matches, Match{Candidate{provider, id, title, year, 0}, alias, img})
	}
	switch provider {
	case "douban":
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
	case "imdb":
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
	case "bangumi":
		var body struct {
			Data []struct {
				ID     int    `json:"id"`
				Name   string `json:"name"`
				NameCN string `json:"name_cn"`
				Date   string `json:"date"`
				Images struct {
					Large string `json:"large"`
				} `json:"images"`
			} `json:"data"`
		}
		if json.Unmarshal(b, &body) != nil {
			return nil, ErrUnavailable
		}
		for _, it := range body.Data {
			title := strings.TrimSpace(it.NameCN)
			if title == "" {
				title = strings.TrimSpace(it.Name)
			}
			add(strconv.Itoa(it.ID), title, strings.TrimSpace(it.Name), it.Images.Large, parseYear(it.Date))
		}
	case "tmdb":
		var body struct {
			Results []struct {
				ID           int    `json:"id"`
				MediaType    string `json:"media_type"`
				Title        string `json:"title"`
				Name         string `json:"name"`
				OrigTitle    string `json:"original_title"`
				OrigName     string `json:"original_name"`
				ReleaseDate  string `json:"release_date"`
				FirstAirDate string `json:"first_air_date"`
				PosterPath   string `json:"poster_path"`
			} `json:"results"`
		}
		if json.Unmarshal(b, &body) != nil {
			return nil, ErrUnavailable
		}
		for _, r := range body.Results {
			if r.MediaType != "" && r.MediaType != "movie" && r.MediaType != "tv" {
				continue
			}
			kind := r.MediaType
			title, orig, date := r.Title, r.OrigTitle, r.ReleaseDate
			if kind == "tv" || (title == "" && r.Name != "") {
				kind = "tv"
				title, orig, date = r.Name, r.OrigName, r.FirstAirDate
			} else if kind == "" {
				kind = "movie"
			}
			extID := fmt.Sprintf("%s:%d", kind, r.ID)
			img := ""
			if r.PosterPath != "" {
				img = "https://image.tmdb.org/t/p/w500" + r.PosterPath
			}
			add(extID, strings.TrimSpace(title), strings.TrimSpace(orig), img, parseYear(date))
		}
	default:
		return nil, ErrUnavailable
	}
	return matches, nil
}

func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }

// Suggestions never authorize a write. For automated matches require an exact
// normalized title and year, or the exact external ID from an existing NFO.
func Search(ctx context.Context, providers []string, q string, year int, external string) ([]Match, error) {
	return SearchWith(ctx, DefaultProviderConfig(), providers, q, year, external)
}

func SearchWith(ctx context.Context, cfg ProviderConfig, providers []string, q string, year int, external string) ([]Match, error) {
	cfg = normalizeProviderConfig(cfg)
	out := []Match{}
	success := false
	for _, provider := range providers {
		term := strings.TrimSpace(q)
		if external != "" && !ValidID(provider, external) {
			continue
		}
		if provider == "tmdb" && cfg.TmdbAPIKey == "" {
			continue
		}
		if external != "" && term == "" {
			m := Match{Candidate: Candidate{Provider: provider, External: external, Score: 1}}
			n := DetailWith(ctx, cfg, m, "zh-CN")
			if n.Title != "" {
				m.Title = n.Title
				m.Year = n.Year
				out = append(out, m)
				success = true
				continue
			}
			term = external
		}
		if term == "" || len(term) > 512 {
			continue
		}
		var b []byte
		var err error
		switch provider {
		case "douban":
			b, err = fetch(ctx, provider, "https://movie.douban.com/j/subject_suggest?q="+url.QueryEscape(term), 1<<20)
		case "imdb":
			b, err = fetch(ctx, provider, "https://v3.sg.media-imdb.com/suggestion/x/"+url.PathEscape(term)+".json", 1<<20)
		case "bangumi":
			payload, _ := json.Marshal(map[string]any{"keyword": term, "filter": map[string]any{"type": []int{2}}})
			endpoint := strings.TrimRight(cfg.BangumiBase, "/") + "/v0/search/subjects?limit=8"
			b, err = fetchReq(ctx, provider, http.MethodPost, endpoint, payload, "application/json", 1<<20)
		case "tmdb":
			endpoint := fmt.Sprintf("%s/search/multi?api_key=%s&language=zh-CN&include_adult=false&query=%s",
				strings.TrimRight(cfg.TmdbAPIBase, "/"), url.QueryEscape(cfg.TmdbAPIKey), url.QueryEscape(term))
			b, err = fetch(ctx, provider, endpoint, 1<<20)
		default:
			continue
		}
		if err != nil {
			continue
		}
		list, err := decode(provider, b)
		if err != nil {
			continue
		}
		success = true
		for _, m := range list {
			if external != "" && m.External != external && !strings.HasSuffix(m.External, ":"+external) {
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
	return DetailWith(ctx, DefaultProviderConfig(), m, language)
}

func DetailWith(ctx context.Context, cfg ProviderConfig, m Match, language string) NFO {
	cfg = normalizeProviderConfig(cfg)
	n := NFO{Title: m.Title, Original: m.Alias, Year: m.Year, IDs: []UniqueID{{m.Provider, m.External}}}
	if !ValidID(m.Provider, m.External) {
		return NFO{}
	}
	if !strings.HasPrefix(strings.ToLower(language), "zh") && m.Alias != "" {
		n.Title = m.Alias
		n.Original = m.Title
	}
	switch m.Provider {
	case "bangumi":
		endpoint := fmt.Sprintf("%s/v0/subjects/%s", strings.TrimRight(cfg.BangumiBase, "/"), m.External)
		b, err := fetch(ctx, "bangumi", endpoint, 2<<20)
		if err != nil {
			return n
		}
		var it struct {
			Name    string `json:"name"`
			NameCN  string `json:"name_cn"`
			Summary string `json:"summary"`
			Date    string `json:"date"`
			Tags    []struct {
				Name string `json:"name"`
			} `json:"tags"`
		}
		if json.Unmarshal(b, &it) == nil {
			if strings.HasPrefix(strings.ToLower(language), "zh") && strings.TrimSpace(it.NameCN) != "" {
				n.Title = strings.TrimSpace(it.NameCN)
				n.Original = strings.TrimSpace(it.Name)
			} else if strings.TrimSpace(it.Name) != "" {
				n.Title = strings.TrimSpace(it.Name)
			}
			if n.Year == 0 {
				n.Year = parseYear(it.Date)
			}
			if strings.TrimSpace(it.Summary) != "" {
				n.Plot = strings.TrimSpace(it.Summary)
			}
			for i, tag := range it.Tags {
				if i >= 6 {
					break
				}
				if t := strings.TrimSpace(tag.Name); t != "" {
					n.Genres = append(n.Genres, t)
				}
			}
		}
		return n
	case "tmdb":
		if cfg.TmdbAPIKey == "" {
			return n
		}
		kind, rawID := "movie", m.External
		if k, idPart, ok := strings.Cut(m.External, ":"); ok {
			kind, rawID = k, idPart
		}
		lang := language
		if lang == "" {
			lang = "zh-CN"
		}
		endpoint := fmt.Sprintf("%s/%s/%s?api_key=%s&language=%s",
			strings.TrimRight(cfg.TmdbAPIBase, "/"), kind, rawID, url.QueryEscape(cfg.TmdbAPIKey), url.QueryEscape(lang))
		b, err := fetch(ctx, "tmdb", endpoint, 2<<20)
		if err != nil {
			return n
		}
		var r struct {
			Title        string `json:"title"`
			Name         string `json:"name"`
			OrigTitle    string `json:"original_title"`
			OrigName     string `json:"original_name"`
			Overview     string `json:"overview"`
			ReleaseDate  string `json:"release_date"`
			FirstAirDate string `json:"first_air_date"`
			Genres       []struct {
				Name string `json:"name"`
			} `json:"genres"`
		}
		if json.Unmarshal(b, &r) == nil {
			title, orig, date := r.Title, r.OrigTitle, r.ReleaseDate
			if kind == "tv" || (title == "" && r.Name != "") {
				title, orig, date = r.Name, r.OrigName, r.FirstAirDate
			}
			if strings.TrimSpace(title) != "" {
				n.Title = strings.TrimSpace(title)
			}
			if strings.TrimSpace(orig) != "" {
				n.Original = strings.TrimSpace(orig)
			}
			if n.Year == 0 {
				n.Year = parseYear(date)
			}
			if strings.TrimSpace(r.Overview) != "" {
				n.Plot = strings.TrimSpace(r.Overview)
			}
			for _, g := range r.Genres {
				if name := strings.TrimSpace(g.Name); name != "" {
					n.Genres = append(n.Genres, name)
				}
			}
		}
		return n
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

// Pick ranks within one provider. Do not use the first result to break a
// tie. Only explicit review can accept an exact title lacking a source year.
func Pick(list []Match, series, review bool) (*Match, string) {
	var best *Match
	tied := false
	for i := range list {
		m := &list[i]
		if m.Provider == "tmdb" && (series && strings.HasPrefix(m.External, "movie:") || !series && strings.HasPrefix(m.External, "tv:")) {
			continue
		}
		if m.Score < 1 && !(review && m.Score >= 0.85 && m.Year > 0) {
			continue
		}
		if best == nil || best.Score < m.Score {
			best, tied = m, false
		} else if best.Score == m.Score && best.External != m.External {
			tied = true
		}
	}
	if tied {
		return nil, "multiple"
	}
	if best == nil {
		return nil, "no_match"
	}
	if best.Score < 1 {
		return best, "review_year"
	}
	return best, "matched"
}
