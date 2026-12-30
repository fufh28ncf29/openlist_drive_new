package music

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTimestampExpansion(t *testing.T) {
	v := Parse("[offset:-200]\n[00:01.2][00:00.123]A\n[00:01.20]B", "manual", "1")
	if len(v.Lines) != 2 || v.Offset != -200 || *v.Lines[0].Start != 123 || *v.Lines[1].Start != 1200 || v.Lines[1].Translation != "B" {
		t.Fatal(v)
	}
	v = Parse(strings.Repeat("[00:00]", 4096)+strings.Repeat("X", 1<<15), "manual", "1")
	if len(v.Lines) > 128 {
		t.Fatal("unbounded expanded lyrics")
	}
}

func TestMultiSourceBilingualLyrics(t *testing.T) {
	oldLrc, oldNe, oldQQ := lrclibBase, neteaseBase, qqBase
	t.Cleanup(func() { lrclibBase, neteaseBase, qqBase = oldLrc, oldNe, oldQQ })

	lrcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
	}))
	defer lrcSrv.Close()

	neSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/search/get/web") {
			_, _ = w.Write([]byte(`{"result":{"songs":[{"id":4242}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"lrc":{"lyric":"[00:01.00]Hello World\n[00:05.50]Night Sky"},"tlyric":{"lyric":"[00:01.00]你好世界\n[00:05.50]夜空"}}`))
	}))
	defer neSrv.Close()

	qqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/soso/") {
			_, _ = w.Write([]byte(`{"data":{"song":{"list":[{"songmid":"001XYZ"}]}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"lyric":"[00:02.00]Starlight","trans":"[00:02.00]星光"}`))
	}))
	defer qqSrv.Close()

	lrclibBase, neteaseBase, qqBase = lrcSrv.URL, neSrv.URL, qqSrv.URL

	// Online cascade should fall back from 404 LRCLIB to NetEase with bilingual translation.
	mainLRC, transLRC, src, err := LookupSource(context.Background(), "online", Song{Title: "Hello", Artist: "Singer"})
	if err != nil || src != "netease" {
		t.Fatalf("expected netease cascade hit, got src=%q err=%v", src, err)
	}
	parsed := ParseBilingual(mainLRC, transLRC, src, "1")
	if len(parsed.Lines) != 2 || parsed.Lines[0].Text != "Hello World" || parsed.Lines[0].Translation != "你好世界" {
		t.Fatalf("unexpected bilingual parse: %+v", parsed.Lines)
	}

	// Direct QQ Music lookup with translation.
	qqMain, qqTrans, qqSrc, err := LookupSource(context.Background(), "qq", Song{Title: "Starlight"})
	if err != nil || qqSrc != "qq" {
		t.Fatalf("expected qq hit, got src=%q err=%v", qqSrc, err)
	}
	qqParsed := ParseBilingual(qqMain, qqTrans, qqSrc, "1")
	if len(qqParsed.Lines) != 1 || qqParsed.Lines[0].Translation != "星光" {
		t.Fatalf("unexpected qq parse: %+v", qqParsed.Lines)
	}
}
