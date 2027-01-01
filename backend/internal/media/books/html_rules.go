package books

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
)

type htmlStep struct {
	match   cascadia.Selector
	index   bool
	exclude bool
	start   int
	end     int
}

var indexSuffix = regexp.MustCompile(`(?:\[(!?)(-?[0-9]{1,6})(?::(-?[0-9]{1,6}))?\]|([.!])(-?[0-9]{1,6})(?::(-?[0-9]{1,6}))?)$`)

func htmlSelector(expr string, list bool) ([]htmlStep, string, error) {
	explicit := strings.HasPrefix(strings.ToLower(expr), "@css:")
	if explicit {
		expr = expr[5:]
	}
	tokens := strings.Split(expr, "@")
	if len(tokens) > 16 {
		return nil, "", os.ErrInvalid
	}
	attr := ""
	last := tokens[len(tokens)-1]
	if !list && slices.Contains([]string{"text", "href", "src", "title", "content", "ownText", "html"}, last) &&
		(len(tokens) > 1 || !explicit && last != "title" && last != "content") {
		attr = last
		tokens = tokens[:len(tokens)-1]
	}
	var steps []htmlStep
	for i, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "." || token == "" && i == 0 && attr != "" {
			continue
		}
		if token == "" || i > 0 && !strings.HasPrefix(token, "tag.") && !strings.HasPrefix(token, "class.") && !strings.HasPrefix(token, "id.") {
			return nil, "", os.ErrInvalid
		}
		var step htmlStep
		if !explicit {
			if m := indexSuffix.FindStringSubmatch(token); m != nil {
				token = strings.TrimSuffix(token, m[0])
				step.index = true
				step.exclude = m[1] == "!" || m[4] == "!"
				step.start, _ = strconv.Atoi(m[2] + m[5])
				step.end = step.start
				if end := m[3] + m[6]; end != "" {
					step.end, _ = strconv.Atoi(end)
				}
			}
			switch {
			case strings.HasPrefix(token, "id."):
				token = "#" + token[3:]
			case strings.HasPrefix(token, "class."):
				token = "." + strings.Join(strings.Fields(token[6:]), ".")
			case strings.HasPrefix(token, "tag."):
				token = token[4:]
			}
		}
		matcher, err := cascadia.Compile(token)
		if err != nil {
			return nil, "", os.ErrInvalid
		}
		step.match = matcher
		steps = append(steps, step)
	}
	return steps, attr, nil
}

func (s htmlStep) selectFrom(root *goquery.Selection) *goquery.Selection {
	all := root.FindMatcher(s.match)
	n := all.Length()
	if !s.index || n == 0 {
		return all
	}
	start, end := s.start, s.end
	if start < 0 {
		start += n
	}
	if end < 0 {
		end += n
	}
	lo, hi := max(0, min(start, end)), min(n-1, max(start, end))
	if s.exclude {
		return all.FilterFunction(func(i int, _ *goquery.Selection) bool { return i < lo || i > hi })
	}
	if hi < lo {
		return all.Slice(0, 0)
	}
	selected := all.Slice(lo, hi+1)
	if start > end {
		selected.Nodes = slices.Clone(selected.Nodes)
		slices.Reverse(selected.Nodes)
	}
	return selected
}

func contentCleaner(raw, title string) (rule, error) {
	if !strings.HasPrefix(raw, "##") || strings.Contains(strings.ReplaceAll(raw, "{{book.durChapterTitle}}", ""), "{{") {
		return rule{}, os.ErrInvalid
	}
	pattern, replacement, _ := strings.Cut(raw[2:], "##")
	if strings.Contains(replacement, "{{") {
		return rule{}, os.ErrInvalid
	}
	literal := strings.ReplaceAll(regexp.QuoteMeta(title), "#", `\x23`)
	return parseRule("content", ".##"+strings.ReplaceAll(pattern, "{{book.durChapterTitle}}", literal)+"##"+replacement)
}
