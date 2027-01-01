package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	c "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/cinema"
)

func TestCinemaSearchBeforeRename(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/multi":
			if r.URL.Query().Get("query") != "Night Road" {
				t.Error("unexpected query")
			}
			_, _ = w.Write([]byte(`{"results":[{"media_type":"tv","id":42,"name":"夜路剧集","original_name":"Night Road","first_air_date":"2024-01-02"},{"media_type":"movie","id":43,"title":"夜路","original_title":"Night Road","release_date":"2024-01-02","poster_path":"/poster.jpg"}]}`))
		case "/movie/43":
			_, _ = w.Write([]byte(`{"title":"夜路","overview":"旅途记录","release_date":"2024-01-02"}`))
		default:
			t.Error("wrong provider route")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	x := cinemaRun{ctx: t.Context(), cfg: c.Defaults("site")}
	x.cfg.TmdbBase = server.URL
	x.cfg.TmdbKey = "fixture"
	x.cfg.Providers = []string{"tmdb"}
	x.task.Job.Kind = "cinema.scan"
	key := lookupKey{name: "Night Road"}
	if x.lookup(key).match != nil {
		t.Fatal("automatic scan accepted missing year")
	}
	x.task.Job.Kind = "cinema.plan"
	found := x.lookup(key)
	if found.match == nil || found.match.External != "movie:43" || found.status != "review_year" {
		t.Fatal("expected unique movie for review")
	}
	v := c.Record{}
	x.mergeMatch(&v, *found.match, true)
	if v.Name != "夜路" || v.Year != 2024 || v.Image == "" || v.Summary != "旅途记录" || v.External["tmdb"] != "movie:43" {
		t.Fatal("incomplete metadata")
	}
	key.year, key.series = 2024, true
	x.task.Job.Kind = "cinema.scan"
	found = x.lookup(key)
	if found.match == nil || found.match.External != "tv:42" || found.status != "matched" {
		t.Fatal("expected exact series result")
	}
}
