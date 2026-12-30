package cinema

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestAdapters(t *testing.T) {
	for name, v := range map[string]string{"douban": `[{"id":"3541415","title":"盗梦空间","sub_title":"Inception","year":"2010","type":"movie"}]`, "imdb": `{"d":[{"id":"tt1375666","l":"Inception","y":2010},{"id":"nm42","l":"Actor"}]}`} {
		ms, e := decode(name, []byte(v))
		if e != nil || len(ms) != 1 || ms[0].Year != 2010 {
			t.Fatal(ms, e)
		}
		if os.Getenv("DRIVE_TEST_CINEMA") == "1" {
			ms, e = Search(context.Background(), []string{name}, "Inception", 2010, "")
			if e != nil || len(ms) < 1 || ms[0].Score != 1 {
				t.Errorf("%s %v %v", name, e, ms)
			}
		}
	}
	if _, e := Image(context.Background(), "http://localhost/private"); e == nil {
		t.Fatal("untrusted URL")
	}
}

func TestBangumiAndTMDBAdapters(t *testing.T) {
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v0/search/subjects" {
			_, _ = w.Write([]byte(`{"data":[{"id":328609,"name":"葬送のフリーレン","name_cn":"葬送的芙莉莲","date":"2023-09-29","images":{"large":"https://lain.bgm.tv/pic/cover/l/a.jpg"}}]}`))
			return
		}
		if r.URL.Path == "/v0/subjects/328609" {
			_, _ = w.Write([]byte(`{"id":328609,"name":"葬送のフリーレン","name_cn":"葬送的芙莉莲","summary":"魔法使的旅途","date":"2023-09-29","tags":[{"name":"奇幻"},{"name":"冒险"}]}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer bgmSrv.Close()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/search/multi") {
			_, _ = w.Write([]byte(`{"results":[{"id":27205,"media_type":"movie","title":"盗梦空间","original_title":"Inception","release_date":"2010-07-15","poster_path":"/p.jpg"}]}`))
			return
		}
		if r.URL.Path == "/movie/27205" {
			_, _ = w.Write([]byte(`{"id":27205,"title":"盗梦空间","original_title":"Inception","overview":"梦境窃取","release_date":"2010-07-15","genres":[{"name":"科幻"},{"name":"悬疑"}]}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer tmdbSrv.Close()

	cfg := ProviderConfig{TmdbAPIKey: "test-key", TmdbAPIBase: tmdbSrv.URL, BangumiBase: bgmSrv.URL}

	bgmList, err := SearchWith(context.Background(), cfg, []string{"bangumi"}, "葬送的芙莉莲", 2023, "")
	if err != nil || len(bgmList) != 1 || bgmList[0].External != "328609" || bgmList[0].Score != 1 {
		t.Fatalf("bangumi search failed: %+v (%v)", bgmList, err)
	}
	bgmNFO := DetailWith(context.Background(), cfg, bgmList[0], "zh-CN")
	if bgmNFO.Title != "葬送的芙莉莲" || bgmNFO.Plot != "魔法使的旅途" || len(bgmNFO.Genres) != 2 {
		t.Fatalf("bangumi detail failed: %+v", bgmNFO)
	}

	tmdbList, err := SearchWith(context.Background(), cfg, []string{"tmdb"}, "盗梦空间", 2010, "")
	if err != nil || len(tmdbList) != 1 || tmdbList[0].External != "movie:27205" || tmdbList[0].Score != 1 {
		t.Fatalf("tmdb search failed: %+v (%v)", tmdbList, err)
	}
	tmdbNFO := DetailWith(context.Background(), cfg, tmdbList[0], "zh-CN")
	if tmdbNFO.Title != "盗梦空间" || tmdbNFO.Plot != "梦境窃取" || len(tmdbNFO.Genres) != 2 {
		t.Fatalf("tmdb detail failed: %+v", tmdbNFO)
	}
}
