package books

import (
	"bytes"
	"os"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
	"github.com/tidwall/gjson"
)

// Accept only simple child names and non-negative indexes. GJSON queries,
// modifiers and scripts are never passed through from a source.
var childPath = regexp.MustCompile("^[A-Za-z_0-9\\p{Han}-]+(\\.[A-Za-z_0-9\\p{Han}-]+|\\[[0-9]{1,6}\\])*$")
var captureRef = regexp.MustCompile("\\$([0-9])")

type rule struct {
	json    bool
	path    string
	css     cascadia.Selector
	attr    string
	clean   *regexp.Regexp
	replace string
}

func parseRule(key, raw string) (rule, error) {
	var r rule
	fields := strings.Split(raw, "##")
	expr := strings.TrimSpace(fields[0])
	list := key == "bookList" || key == "chapterList"
	if expr == "" || len(raw) > 2048 || len(fields) > 3 || list && len(fields) > 1 {
		return r, os.ErrInvalid
	}
	if len(fields) > 1 {
		re, err := regexp.Compile(fields[1])
		if err != nil || fields[1] == "" || re.NumSubexp() > 9 {
			return r, os.ErrInvalid
		}
		r.clean = re
		if len(fields) == 3 {
			if len(fields[2]) > 256 || strings.Count(fields[2], "$") > 4 {
				return r, os.ErrInvalid
			}
			r.replace = captureRef.ReplaceAllStringFunc(fields[2], func(s string) string {
				return "$" + "{" + s[1:] + "}"
			})
		}
	}
	lower := strings.ToLower(expr)
	if strings.HasPrefix(lower, "@json:") || strings.HasPrefix(expr, "$") {
		r.json = true
		if strings.HasPrefix(lower, "@json:") {
			expr = strings.TrimSpace(expr[6:])
		}
		if list {
			expr = strings.TrimSuffix(expr, "[*]")
		}
		if expr == "$" {
			return r, nil
		}
		if strings.HasPrefix(expr, "$[") {
			expr = strings.TrimPrefix(expr, "$")
		}
		expr = strings.TrimPrefix(expr, "$.")
		if expr == "" || !childPath.MatchString("root"+pathSuffix(expr)) {
			return r, os.ErrInvalid
		}
		r.path = strings.TrimPrefix(strings.NewReplacer("[", ".", "]", "").Replace(expr), ".")
		if strings.Count(r.path, ".") > 24 {
			return r, os.ErrInvalid
		}
		return r, nil
	}
	if strings.HasPrefix(lower, "@css:") {
		expr = expr[5:]
	}
	css, attr, err := selector(expr)
	if err != nil {
		return r, err
	}
	if css != "." {
		r.css, err = cascadia.Compile(css)
	}
	r.attr = attr
	return r, err
}

func pathSuffix(expr string) string {
	if strings.HasPrefix(expr, "[") {
		return expr
	}
	return "." + expr
}

// Cap captures and expanded output even for empty matches on large chapters.
func (r rule) apply(input string, limit int) string {
	if len(input) > limit {
		return ""
	}
	if r.clean == nil {
		return strings.TrimSpace(input)
	}
	matches := r.clean.FindAllStringSubmatchIndex(input, 10001)
	if len(matches) > 10000 {
		return ""
	}
	var out []byte
	last := 0
	for _, m := range matches {
		out = append(out, input[last:m[0]]...)
		out = r.clean.ExpandString(out, r.replace, input, m)
		if len(out) > limit {
			return ""
		}
		last = m[1]
	}
	if len(out)+len(input)-last > limit {
		return ""
	}
	return strings.TrimSpace(string(append(out, input[last:]...)))
}

type sourceNode struct {
	html *goquery.Selection
	data gjson.Result
}

type sourcePage struct {
	base string
	root sourceNode
}

func parsePage(b []byte, base string, jsonMode bool) (*sourcePage, error) {
	page := &sourcePage{base: base}
	if jsonMode {
		if !gjson.ValidBytes(b) {
			return nil, os.ErrInvalid
		}
		page.root.data = gjson.ParseBytes(b)
	} else {
		doc, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		page.root.html = doc.Selection
	}
	return page, nil
}

func (n sourceNode) selectRule(r rule) sourceNode {
	if r.json {
		if r.path != "" {
			return sourceNode{data: n.data.Get(r.path)}
		}
		return n
	}
	if r.css != nil && n.html != nil {
		return sourceNode{html: n.html.FindMatcher(r.css)}
	}
	return n
}

func (n sourceNode) value(r rule, content bool) string {
	v := n.selectRule(r)
	limit := 4096
	if content {
		limit = 2 << 20
	}
	if r.json {
		if v.data.Type == gjson.JSON || v.data.Type == gjson.Null {
			return ""
		}
		return r.apply(v.data.String(), limit)
	}
	if v.html == nil || v.html.Length() == 0 {
		return ""
	}
	first := v.html.First()
	if content {
		return r.apply(Text(first), limit)
	}
	if r.attr != "" && r.attr != "text" {
		return r.apply(first.AttrOr(r.attr, ""), limit)
	}
	return r.apply(first.Text(), limit)
}

func (n sourceNode) each(r rule, visit func(sourceNode) bool) {
	v := n.selectRule(r)
	if r.json {
		if v.data.IsArray() {
			v.data.ForEach(func(_, row gjson.Result) bool { return visit(sourceNode{data: row}) })
		}
	} else if v.html != nil {
		v.html.EachWithBreak(func(_ int, row *goquery.Selection) bool { return visit(sourceNode{html: row}) })
	}
}
