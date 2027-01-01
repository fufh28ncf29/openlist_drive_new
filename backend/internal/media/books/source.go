package books

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

type SourceInput struct {
	Name    string            `json:"name"`
	Base    string            `json:"baseUrl"`
	Enabled bool              `json:"enabled"`
	Rules   map[string]string `json:"rules"`
}
type Source struct {
	ID  string `json:"id"`
	Rev string `json:"rev"`
	SourceInput
	Unsupported []string `json:"unsupported"`
}
type Result struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Author string `json:"author,omitempty"`
}
type Link struct {
	Result
	URL, Rev string
}

var required = []string{"searchUrl", "bookList", "name", "bookUrl", "chapterList", "chapterName", "chapterUrl", "content"}
var names = map[string]map[string]string{
	"ruleSearch":   {"bookList": "bookList", "name": "name", "author": "author", "bookUrl": "bookUrl"},
	"ruleBookInfo": {"tocUrl": "tocUrl"},
	"ruleToc":      {"chapterList": "chapterList", "chapterName": "chapterName", "chapterUrl": "chapterUrl"},
	"ruleContent":  {"content": "content", "replaceRegex": "replaceRegex"},
}

func Import(raw []byte) ([]Source, error) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		list = []json.RawMessage{raw}
	}
	if len(list) == 0 || len(list) > 500 {
		return nil, os.ErrInvalid
	}
	out := []Source{}
	for _, b := range list {
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil || m == nil {
			return nil, os.ErrInvalid
		}
		var s Source
		s.Rules = map[string]string{}
		s.Unsupported = []string{}
		if _, ok := m["bookSourceUrl"]; !ok {
			if json.Unmarshal(b, &s.SourceInput) != nil {
				return nil, os.ErrInvalid
			}
		} else {
			_ = json.Unmarshal(m["bookSourceName"], &s.Name)
			_ = json.Unmarshal(m["bookSourceUrl"], &s.Base)
			_ = json.Unmarshal(m["enabled"], &s.Enabled)
			var search string
			_ = json.Unmarshal(m["searchUrl"], &search)
			s.Rules["searchUrl"] = search
			for _, k := range []string{"loginUrl", "loginUi", "jsLib", "header", "loginCheckJs", "respondTimeJs"} {
				if len(m[k]) > 0 && string(m[k]) != "null" && string(m[k]) != "\"\"" {
					s.Unsupported = append(s.Unsupported, k)
				}
			}
			for section, keys := range names {
				if len(m[section]) == 0 {
					continue
				}
				var group map[string]json.RawMessage
				rawGroup := m[section]
				var encoded string
				if json.Unmarshal(rawGroup, &encoded) == nil && encoded != "" {
					rawGroup = []byte(encoded)
				}
				if json.Unmarshal(rawGroup, &group) != nil {
					s.Unsupported = append(s.Unsupported, section)
					continue
				}
				for k, v := range group {
					if string(v) == "null" || string(v) == "\"\"" {
						continue
					}
					// Presentation-only metadata is not evaluated or persisted.
					if (section == "ruleSearch" || section == "ruleBookInfo") && slices.Contains([]string{"intro", "coverUrl", "kind", "lastChapter", "wordCount", "updateTime"}, k) {
						continue
					}
					if section == "ruleBookInfo" && (k == "name" || k == "author") {
						continue
					}
					dest, ok := keys[k]
					var val string
					if !ok || json.Unmarshal(v, &val) != nil {
						s.Unsupported = append(s.Unsupported, section+"."+k)
						continue
					}
					s.Rules[dest] = val
				}
			}
		}
		s.Validate()
		out = append(out, s)
	}
	return out, nil
}
func (s *Source) Validate() {
	if s.Unsupported == nil {
		s.Unsupported = []string{}
	}
	if s.Name == "" || len(s.Name) > 256 {
		s.Unsupported = append(s.Unsupported, "name")
	}
	if _, e := s.resolve(s.Base, ""); e != nil {
		s.Unsupported = append(s.Unsupported, "baseUrl")
	}
	for _, k := range required {
		if s.Rules[k] == "" {
			s.Unsupported = append(s.Unsupported, k)
		}
	}
	modes := map[string]bool{}
	for k, v := range s.Rules {
		bad := len(v) > 2048 || v == "" || strings.ContainsAny(v, "\r\n") || strings.Contains(strings.ToLower(v), "js:") || strings.Contains(strings.ToLower(v), "<js") || strings.Contains(strings.ToLower(v), "<webjs")
		if k == "searchUrl" {
			_, e := s.resolve(s.Base, strings.ReplaceAll(v, "{{key}}", "test"))
			bad = bad || e != nil || strings.Contains(v, "##") || !strings.Contains(v, "{{key}}") || strings.ContainsAny(strings.ReplaceAll(v, "{{key}}", ""), "{}")
		} else if k == "replaceRegex" {
			_, e := contentCleaner(v, "chapter")
			bad = bad || e != nil
		} else {
			r, e := parseRule(k, v)
			modes[k] = r.json
			bad = bad || e != nil || (!slices.Contains(required, k) && k != "author" && k != "tocUrl")
		}
		if bad {
			s.Unsupported = append(s.Unsupported, k)
		}
	}
	for list, keys := range map[string][]string{"bookList": {"name", "author", "bookUrl"}, "chapterList": {"chapterName", "chapterUrl"}} {
		for _, key := range keys {
			if s.Rules[key] != "" && modes[key] != modes[list] {
				s.Unsupported = append(s.Unsupported, key)
			}
		}
	}
	slices.Sort(s.Unsupported)
	s.Unsupported = slices.Compact(s.Unsupported)
	if len(s.Unsupported) > 0 {
		s.Enabled = false
	}
}
func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, cidr := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "64:ff9b::/96", "2001:db8::/32", "2002::/16"} {
		if netip.MustParsePrefix(cidr).Contains(ip) {
			return false
		}
	}
	return ip.Is4() || netip.MustParsePrefix("2000::/3").Contains(ip)
}
func (s Source) resolve(base, ref string) (string, error) {
	root, e := url.Parse(s.Base)
	if e != nil || root.Scheme != "https" || root.Hostname() == "" || root.User != nil || root.Port() != "" && root.Port() != "443" || !strings.Contains(root.Hostname(), ".") {
		return "", os.ErrPermission
	}
	if ip, err := netip.ParseAddr(root.Hostname()); err == nil && !public(ip) {
		return "", os.ErrPermission
	}
	u, e := url.Parse(base)
	if e != nil {
		return "", e
	}
	u, e = u.Parse(ref)
	if e != nil || u.Scheme != root.Scheme || !strings.EqualFold(root.Host, u.Host) || u.User != nil {
		return "", os.ErrPermission
	}
	u.Fragment = ""
	return u.String(), nil
}
func (s Source) get(ctx context.Context, raw, key string) (*sourcePage, error) {
	if !s.Enabled || len(s.Unsupported) != 0 {
		return nil, os.ErrPermission
	}
	endpoint, e := s.resolve(s.Base, raw)
	if e != nil {
		return nil, e
	}
	// Check the exact address used by Dial, including after each same-origin redirect.
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(address)
		if e != nil {
			return nil, e
		}
		ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if e != nil {
			return nil, e
		}
		for _, ip := range ips {
			if !public(ip) {
				return nil, os.ErrPermission
			}
		}
		for _, ip := range ips {
			conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, os.ErrNotExist
	}}
	cl := &http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return os.ErrPermission
		}
		_, err := s.resolve(s.Base, req.URL.String())
		return err
	}}
	req, e := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if e != nil {
		return nil, e
	}
	res, e := cl.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, os.ErrNotExist
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if e != nil || len(b) > 2<<20 {
		return nil, os.ErrInvalid
	}
	r, err := parseRule(key, s.Rules[key])
	if key != "" && err != nil {
		return nil, err
	}
	return parsePage(b, res.Request.URL.String(), r.json)
}

func (s Source) Check(ctx context.Context) bool {
	_, e := s.get(ctx, s.Base, "")
	return e == nil
}

func (s Source) Search(ctx context.Context, q string) ([]Link, error) {
	doc, e := s.get(ctx, strings.ReplaceAll(s.Rules["searchUrl"], "{{key}}", url.QueryEscape(q)), "bookList")
	if e != nil {
		return nil, e
	}
	return s.results(doc), nil
}
func (s Source) results(doc *sourcePage) []Link {
	list, _ := parseRule("bookList", s.Rules["bookList"])
	name, _ := parseRule("name", s.Rules["name"])
	author, _ := parseRule("author", s.Rules["author"])
	href, _ := parseRule("bookUrl", s.Rules["bookUrl"])
	out := []Link{}
	seen := map[string]bool{}
	doc.root.each(list, func(n sourceNode) bool {
		title, link := n.value(name, false), n.value(href, false)
		u, err := s.resolve(doc.base, link)
		if title != "" && link != "" && err == nil && !seen[u] && len(u) < 4096 {
			seen[u] = true
			key := fmt.Sprintf("%x", sha256.Sum256([]byte(s.ID+"\x00"+u)))
			var by string
			if s.Rules["author"] != "" {
				by = n.value(author, false)
			}
			out = append(out, Link{Result{key, title, by}, u, s.Rev})
		}
		return len(out) < 200
	})
	return out
}
func (s Source) Chapters(ctx context.Context, link Link) ([]Part, error) {
	key := "chapterList"
	if s.Rules["tocUrl"] != "" {
		key = "tocUrl"
	}
	doc, e := s.get(ctx, link.URL, key)
	if e != nil {
		return nil, e
	}
	if s.Rules["tocUrl"] != "" {
		toc, _ := parseRule("tocUrl", s.Rules["tocUrl"])
		ref := doc.root.value(toc, false)
		if ref == "" {
			return nil, os.ErrInvalid
		}
		u, e := s.resolve(doc.base, ref)
		if e != nil {
			return nil, e
		}
		doc, e = s.get(ctx, u, "chapterList")
		if e != nil {
			return nil, e
		}
	}
	return s.parts(doc)
}

func (s Source) parts(doc *sourcePage) ([]Part, error) {
	list, _ := parseRule("chapterList", s.Rules["chapterList"])
	title, _ := parseRule("chapterName", s.Rules["chapterName"])
	href, _ := parseRule("chapterUrl", s.Rules["chapterUrl"])
	out := []Part{}
	doc.root.each(list, func(n sourceNode) bool {
		name, ref := n.value(title, false), n.value(href, false)
		u, e := s.resolve(doc.base, ref)
		if name != "" && ref != "" && e == nil && len(u) < 4096 {
			out = Append(out, name, "", u)
			out[len(out)-1].ID = fmt.Sprintf("%x", sha256.Sum256([]byte(u)))
		}
		return len(out) < 10000
	})
	if len(out) == 0 {
		return nil, os.ErrInvalid
	}
	return out, nil
}
func (s Source) Content(ctx context.Context, u string, title ...string) (string, error) {
	doc, e := s.get(ctx, u, "content")
	if e != nil {
		return "", e
	}
	r, _ := parseRule("content", s.Rules["content"])
	text := doc.root.value(r, true)
	if raw := s.Rules["replaceRegex"]; raw != "" {
		clean, err := contentCleaner(raw, strings.Join(title, ""))
		if err != nil {
			return "", err
		}
		text = clean.apply(text, 2<<20)
	}
	if text == "" {
		return "", os.ErrInvalid
	}
	return text, nil
}
