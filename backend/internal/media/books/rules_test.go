package books

import (
	"strings"
	"testing"
)

func TestLegadoJSONAndCleanup(t *testing.T) {
	sources, err := Import([]byte(`{
		"bookSourceName":"Local sample","bookSourceUrl":"https://example.org","enabled":true,
		"searchUrl":"/find?q={{key}}",
		"ruleSearch":{"bookList":"@json:$.data.books[*]","name":"$.title##^书名：","author":"$.authors[0].name","bookUrl":"$.url","coverUrl":"$.cover"},
		"ruleToc":{"chapterList":"$[*]","chapterName":"$.label##^第([0-9]+)章##章节 $1","chapterUrl":"@json:path"},
		"ruleContent":{"content":"$.body##广告"}
	}`))
	if err != nil || len(sources) != 1 || !sources[0].Enabled {
		t.Fatal(sources, err)
	}
	s := sources[0]
	page := func(raw string) *sourcePage {
		p, err := parsePage([]byte(raw), s.Base, true)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	links := s.results(page(`{"data":{"books":[
		{"title":"书名：江河","authors":[{"name":"青山"}],"url":"/one"},
		{"title":"重复","url":"/one"},{"title":"站外","url":"//another.example.org/b"}
	]}}`))
	if len(links) != 1 || links[0].Title != "江河" || links[0].Author != "青山" || links[0].URL != s.Base+"/one" {
		t.Fatal(links)
	}
	parts, err := s.parts(page(`[{"label":"第12章","path":"c12"},{"label":"站外","path":"https://example.net/c"}]`))
	if err != nil || len(parts) != 1 || parts[0].Title != "章节 12" {
		t.Fatal(parts, err)
	}
	body, err := parseRule("content", s.Rules["content"])
	if err != nil || page(`{"body":"广告正文广告"}`).root.value(body, true) != "正文" {
		t.Fatal(err)
	}
	for _, bad := range []string{"$.a..b", "$.a[*].b", "$.a|@keys", "$.name##(", "$.name##x##a##", "@js:doSomething()", "<JS>1</JS>"} {
		s.Unsupported = nil
		s.Enabled = true
		s.Rules["name"] = bad
		s.Validate()
		if s.Enabled || len(s.Unsupported) == 0 {
			t.Fatal(bad)
		}
	}
}

func TestLegadoHTMLCleanupLimits(t *testing.T) {
	doc, err := parsePage([]byte("<article>广告<p>第一段</p><script>unsafe</script>第二段</article>"), "https://example.org", false)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseRule("content", "@css:article@text##广告")
	if err != nil || doc.root.value(r, true) != "第一段\n第二段" {
		t.Fatal(err, doc.root.value(r, true))
	}
	r, err = parseRule("name", "a@text##(.)##$1$1")
	if err != nil || r.apply("123", 4) != "" || r.apply(strings.Repeat("a", 10001), 30000) != "" {
		t.Fatal("unbounded replacement")
	}
	if _, err = parsePage([]byte("<html>"), "", true); err == nil {
		t.Fatal("accepted invalid JSON")
	}
}
