package books

import (
	"archive/zip"
	"bytes"
	"github.com/PuerkitoBio/goquery"
	"net/url"
	"strings"
	"testing"
)

func TestEPUBAndLegado(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range map[string]string{"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/main.opf"/></rootfiles></container>`, "OPS/main.opf": `<package><metadata><title>Demo</title></metadata><manifest><item href="a.html" id="a"/></manifest><spine><itemref idref="a"/></spine></package>`, "OPS/a.html": `<body><h1>start</h1><p>body</p><script>blocked</script></body>`} {
		f, _ := z.Create(name)
		f.Write([]byte(body))
	}
	z.Close()
	v, parts, e := EPUB(buf.Bytes())
	if e != nil || v.Title != "Demo" || len(parts) != 1 || strings.Contains(parts[0].Text, "blocked") {
		t.Fatal(v, parts, e)
	}
	sources, e := Import([]byte(`{"bookSourceName":"example","bookSourceUrl":"https://example.org","enabled":true,"searchUrl":"/?q={{key}}","ruleSearch":{"bookList":".item","name":"a@text","bookUrl":"a@href"},"ruleToc":{"chapterList":"li","chapterName":"a@text","chapterUrl":"a@href"},"ruleContent":{"content":"article@text"}}`))
	if e != nil || !sources[0].Enabled {
		t.Fatal(sources, e)
	}
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<div class="item"><a href="/book">Test</a></div>`))
	doc.Url, _ = url.Parse("https://example.org")
	out := sources[0].results(doc)
	if len(out) != 1 || out[0].URL != "https://example.org/book" {
		t.Fatal(out)
	}
	if _, e = sources[0].resolve(doc.Url.String(), "//127.0.0.1/"); e == nil {
		t.Fatal("unsafe redirect")
	}
}
