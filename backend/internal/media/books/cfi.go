package books

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"golang.org/x/net/html"
)

var (
	ErrInvalidCFI     = errors.New("invalid EPUB CFI")
	ErrUnconfirmedCFI = errors.New("unconfirmed EPUB CFI mapping")
)

const maxCFILength = 2048

// CFIStep is one /N[id]:offset segment in an EPUB CFI path.
type CFIStep struct {
	Index     int
	ID        string
	Offset    *int
	Side      string
	HasOffset bool
}

// CFI represents a parsed EPUB CFI point or intra-chapter range expression.
type CFI struct {
	PackageStep int
	SpineStep   int
	SpineID     string
	HasLocal    bool
	IsRange     bool
	ParentLocal []CFIStep
	StartLocal  []CFIStep
	EndLocal    []CFIStep
}

// Location is a verified chapter and rune range inside a parsed EPUB.
type Location struct {
	ChapterID    string
	Start        int
	End          int
	CanonicalCFI string
}

// ParseCFI validates and parses an EPUB CFI point or intra-chapter range expression.
// Cross-spine ranges, malformed assertions, and temporal/spatial offsets are rejected.
func ParseCFI(raw string) (CFI, error) {
	if len(raw) == 0 || len(raw) > maxCFILength {
		return CFI{}, ErrInvalidCFI
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return CFI{}, ErrInvalidCFI
		}
	}
	if !strings.HasPrefix(raw, "epubcfi(") || !strings.HasSuffix(raw, ")") {
		return CFI{}, ErrInvalidCFI
	}
	inner := raw[len("epubcfi(") : len(raw)-1]
	if inner == "" {
		return CFI{}, ErrInvalidCFI
	}
	parts, err := splitCFITopLevel(inner, ',')
	if err != nil {
		return CFI{}, err
	}
	var cfi CFI
	switch len(parts) {
	case 1:
		pkg, local, hasLocal, err := splitIndirection(parts[0])
		if err != nil {
			return CFI{}, err
		}
		if err = parsePackageSteps(pkg, &cfi); err != nil {
			return CFI{}, err
		}
		cfi.HasLocal = hasLocal
		if hasLocal {
			steps, err := parseLocalSteps(local, false)
			if err != nil || len(steps) == 0 {
				return CFI{}, ErrInvalidCFI
			}
			cfi.StartLocal = steps
			cfi.EndLocal = cloneSteps(steps)
		}
	case 3:
		pkg, localParent, hasLocal, err := splitIndirection(parts[0])
		if err != nil || !hasLocal {
			return CFI{}, ErrInvalidCFI
		}
		if err = parsePackageSteps(pkg, &cfi); err != nil {
			return CFI{}, err
		}
		if hasTopLevelBang(parts[1]) || hasTopLevelBang(parts[2]) {
			return CFI{}, ErrInvalidCFI
		}
		parentSteps, err := parseLocalSteps(localParent, false)
		if err != nil {
			return CFI{}, err
		}
		startSteps, startOffset, err := parseRangeBranch(parts[1])
		if err != nil {
			return CFI{}, err
		}
		endSteps, endOffset, err := parseRangeBranch(parts[2])
		if err != nil {
			return CFI{}, err
		}
		startFull, err := combineSteps(parentSteps, startSteps, startOffset)
		if err != nil {
			return CFI{}, err
		}
		endFull, err := combineSteps(parentSteps, endSteps, endOffset)
		if err != nil {
			return CFI{}, err
		}
		cfi.HasLocal = true
		cfi.IsRange = true
		cfi.ParentLocal = parentSteps
		cfi.StartLocal = startFull
		cfi.EndLocal = endFull
	default:
		return CFI{}, ErrInvalidCFI
	}
	return cfi, nil
}

func (c CFI) String() string {
	var b strings.Builder
	b.WriteString("epubcfi(/")
	b.WriteString(strconv.Itoa(c.PackageStep))
	b.WriteByte('/')
	b.WriteString(strconv.Itoa(c.SpineStep))
	if c.SpineID != "" {
		b.WriteByte('[')
		b.WriteString(escapeCFI(c.SpineID))
		b.WriteByte(']')
	}
	if !c.HasLocal {
		b.WriteByte(')')
		return b.String()
	}
	b.WriteByte('!')
	if !c.IsRange {
		writeSteps(&b, c.StartLocal)
		b.WriteByte(')')
		return b.String()
	}
	parent, relStart, relEnd := factorRange(c.StartLocal, c.EndLocal)
	writeSteps(&b, parent)
	b.WriteByte(',')
	writeSteps(&b, relStart)
	b.WriteByte(',')
	writeSteps(&b, relEnd)
	b.WriteByte(')')
	return b.String()
}

func factorRange(start, end []CFIStep) (parent, relStart, relEnd []CFIStep) {
	n := min(len(start), len(end))
	i := 0
	for i < n && stepsEqualNoOffset(start[i], end[i]) && !start[i].HasOffset && !end[i].HasOffset {
		i++
	}
	if i == len(start) || i == len(end) {
		if i > 0 {
			i--
		}
	}
	return start[:i], start[i:], end[i:]
}

func stepsEqualNoOffset(a, b CFIStep) bool {
	return a.Index == b.Index && a.ID == b.ID && a.Side == b.Side
}

func writeSteps(b *strings.Builder, steps []CFIStep) {
	for _, s := range steps {
		b.WriteByte('/')
		b.WriteString(strconv.Itoa(s.Index))
		if s.ID != "" || s.Side != "" {
			b.WriteByte('[')
			b.WriteString(escapeCFI(s.ID))
			if s.Side != "" {
				b.WriteString(";s=")
				b.WriteString(escapeCFI(s.Side))
			}
			b.WriteByte(']')
		}
		if s.HasOffset && s.Offset != nil {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(*s.Offset))
		}
	}
}

func escapeCFI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '^', '[', ']', '(', ')', ',', ';', '=':
			b.WriteByte('^')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func splitCFITopLevel(s string, sep byte) ([]string, error) {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '^':
			i++
			if i >= len(s) {
				return nil, ErrInvalidCFI
			}
		case '[':
			if depth != 0 {
				return nil, ErrInvalidCFI
			}
			depth = 1
		case ']':
			if depth != 1 {
				return nil, ErrInvalidCFI
			}
			depth = 0
		default:
			if depth == 0 && s[i] == sep {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil, ErrInvalidCFI
	}
	parts = append(parts, s[start:])
	return parts, nil
}

func hasTopLevelBang(s string) bool {
	parts, err := splitCFITopLevel(s, '!')
	return err != nil || len(parts) > 1
}

func splitIndirection(s string) (pkg, local string, hasLocal bool, err error) {
	parts, err := splitCFITopLevel(s, '!')
	if err != nil {
		return "", "", false, err
	}
	switch len(parts) {
	case 1:
		return parts[0], "", false, nil
	case 2:
		return parts[0], parts[1], true, nil
	default:
		return "", "", false, ErrInvalidCFI
	}
}

func parsePackageSteps(pkg string, out *CFI) error {
	steps, err := parseLocalSteps(pkg, true)
	if err != nil || len(steps) != 2 {
		return ErrInvalidCFI
	}
	if steps[0].Index < 2 || steps[0].Index%2 != 0 || steps[0].HasOffset {
		return ErrInvalidCFI
	}
	if steps[1].Index < 2 || steps[1].Index%2 != 0 || steps[1].HasOffset {
		return ErrInvalidCFI
	}
	out.PackageStep = steps[0].Index
	out.SpineStep = steps[1].Index
	out.SpineID = steps[1].ID
	return nil
}

func parseRangeBranch(s string) ([]CFIStep, *int, error) {
	if s == "" {
		return nil, nil, ErrInvalidCFI
	}
	if s[0] == ':' {
		off, rest, err := parseIntPrefix(s[1:])
		if err != nil {
			return nil, nil, ErrInvalidCFI
		}
		if rest != "" {
			// Optional trailing text assertion [...] after :offset.
			if _, _, rem, err := parseAssertion(rest); err != nil || rem != "" {
				return nil, nil, ErrInvalidCFI
			}
		}
		return nil, &off, nil
	}
	steps, err := parseLocalSteps(s, false)
	return steps, nil, err
}

func combineSteps(parent, branch []CFIStep, offset *int) ([]CFIStep, error) {
	full := cloneSteps(parent)
	if offset != nil {
		if len(full) == 0 || full[len(full)-1].HasOffset || full[len(full)-1].Index%2 == 0 {
			return nil, ErrInvalidCFI
		}
		v := *offset
		full[len(full)-1].HasOffset = true
		full[len(full)-1].Offset = &v
		return full, nil
	}
	if len(branch) == 0 {
		return nil, ErrInvalidCFI
	}
	if len(full) > 0 && full[len(full)-1].HasOffset {
		return nil, ErrInvalidCFI
	}
	full = append(full, branch...)
	return full, nil
}

func cloneSteps(in []CFIStep) []CFIStep {
	out := make([]CFIStep, len(in))
	for i, s := range in {
		out[i] = s
		if s.Offset != nil {
			v := *s.Offset
			out[i].Offset = &v
		}
	}
	return out
}

func parseLocalSteps(s string, packageOnly bool) ([]CFIStep, error) {
	if s == "" {
		return nil, nil
	}
	var steps []CFIStep
	for len(s) > 0 {
		if s[0] != '/' {
			return nil, ErrInvalidCFI
		}
		s = s[1:]
		n, rest, err := parseIntPrefix(s)
		if err != nil || n < 0 {
			return nil, ErrInvalidCFI
		}
		s = rest
		step := CFIStep{Index: n}
		if len(s) > 0 && s[0] == '[' {
			id, side, rem, err := parseAssertion(s)
			if err != nil {
				return nil, ErrInvalidCFI
			}
			if n%2 == 0 {
				step.ID = id
			}
			step.Side = side
			s = rem
		}
		if len(s) > 0 && s[0] == ':' {
			if packageOnly || n%2 == 0 {
				return nil, ErrInvalidCFI
			}
			off, rem, err := parseIntPrefix(s[1:])
			if err != nil || off < 0 {
				return nil, ErrInvalidCFI
			}
			step.HasOffset = true
			step.Offset = &off
			s = rem
			if len(s) > 0 && s[0] == '[' {
				// Optional text assertion [pre,post;s=...] after character offset.
				_, side, rem, err := parseAssertion(s)
				if err != nil {
					return nil, ErrInvalidCFI
				}
				if side != "" {
					step.Side = side
				}
				s = rem
			}
			if s != "" {
				return nil, ErrInvalidCFI
			}
		}
		if len(s) > 0 && s[0] != '/' {
			// Reject spatial @, temporal ~, or unexpected syntax.
			return nil, ErrInvalidCFI
		}
		if n%2 != 0 && s != "" {
			// A text node cannot have child steps.
			return nil, ErrInvalidCFI
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func parseIntPrefix(s string) (int, string, error) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i > 9 {
		return 0, "", ErrInvalidCFI
	}
	n, err := strconv.Atoi(s[:i])
	if err != nil {
		return 0, "", ErrInvalidCFI
	}
	return n, s[i:], nil
}

func parseAssertion(s string) (id, side, rest string, err error) {
	if len(s) < 2 || s[0] != '[' {
		return "", "", "", ErrInvalidCFI
	}
	var raw strings.Builder
	params := false
	var paramBuf strings.Builder
	closed := false
	i := 1
	for ; i < len(s); i++ {
		ch := s[i]
		if ch == '^' {
			i++
			if i >= len(s) {
				return "", "", "", ErrInvalidCFI
			}
			if params {
				paramBuf.WriteByte(s[i])
			} else {
				raw.WriteByte(s[i])
			}
			continue
		}
		if ch == ']' {
			closed = true
			i++
			break
		}
		if ch == ';' {
			if params {
				if err = applyParam(paramBuf.String(), &side); err != nil {
					return "", "", "", err
				}
				paramBuf.Reset()
			} else {
				params = true
			}
			continue
		}
		if params {
			paramBuf.WriteByte(ch)
		} else {
			raw.WriteByte(ch)
		}
	}
	if !closed {
		return "", "", "", ErrInvalidCFI
	}
	if params {
		if err = applyParam(paramBuf.String(), &side); err != nil {
			return "", "", "", err
		}
	}
	if raw.Len() == 0 && !params {
		return "", "", "", ErrInvalidCFI
	}
	return raw.String(), side, s[i:], nil
}

func applyParam(p string, side *string) error {
	k, v, ok := strings.Cut(p, "=")
	if !ok || k == "" || v == "" {
		return ErrInvalidCFI
	}
	if k == "s" {
		if v != "a" && v != "b" {
			return ErrInvalidCFI
		}
		*side = v
	}
	return nil
}

type spineEntry struct {
	ordinal   int
	chapterID string
	step      int
	itemRefID string
	idRef     string
	href      string
}

type textSegment struct {
	node         *html.Node
	rawRuneStart int
	rawRuneEnd   int
	runeCount    int
}

type chapterDOM struct {
	doc          *html.Node
	htmlElem     *html.Node
	bodyElem     *html.Node
	text         string
	trimmedRunes int
	leadTrim     int
	segments     []textSegment
	nodeSeg      map[*html.Node]textSegment
	elemStart    map[*html.Node]int
	stripped     map[*html.Node]bool
}

// EPUBIndex holds parsed OPF spine structure and lazily-parsed XHTML chapters for
// verified, reversible CFI <-> chapter/offset conversion.
type EPUBIndex struct {
	files     map[string]*zip.File
	budget    int64
	spineStep int
	spine     []spineEntry
	chapters  map[string]*chapterDOM
}

// ParseEPUBIndex reads container.xml and the OPF package without extracting to disk.
func ParseEPUBIndex(b []byte) (*EPUBIndex, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) > 10000 {
		return nil, os.ErrInvalid
	}
	files := make(map[string]*zip.File, len(z.File))
	for _, v := range z.File {
		files[v.Name] = v
	}
	idx := &EPUBIndex{
		files:    files,
		budget:   32 << 20,
		chapters: make(map[string]*chapterDOM),
	}
	raw, err := idx.readFile("META-INF/container.xml")
	if err != nil {
		return nil, errors.New("missing EPUB container")
	}
	var root struct {
		Files []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if xml.Unmarshal(raw, &root) != nil || len(root.Files) == 0 {
		return nil, errors.New("missing EPUB container")
	}
	opfPath := root.Files[0].Path
	raw, err = idx.readFile(opfPath)
	if err != nil {
		return nil, os.ErrInvalid
	}
	if err = idx.parseOPF(opfPath, raw); err != nil {
		return nil, err
	}
	return idx, nil
}

func (idx *EPUBIndex) readFile(p string) ([]byte, error) {
	f := idx.files[p]
	if f == nil || f.UncompressedSize64 > uint64(min(idx.budget, 4<<20)) {
		return nil, os.ErrInvalid
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
	idx.budget -= int64(len(data))
	if err != nil || idx.budget < 0 || len(data) != int(f.UncompressedSize64) {
		return nil, os.ErrInvalid
	}
	return data, nil
}

func (idx *EPUBIndex) parseOPF(opfPath string, raw []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	manifest := make(map[string]string)
	depth := 0
	pkgChild := 0
	inPackage := false
	inManifest := false
	inSpine := false
	type rawRef struct {
		id    string
		idRef string
	}
	var refs []rawRef
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return os.ErrInvalid
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			local := t.Name.Local
			if depth == 1 && local == "package" {
				inPackage = true
			} else if depth == 2 && inPackage {
				pkgChild++
				switch local {
				case "manifest":
					inManifest = true
				case "spine":
					inSpine = true
					idx.spineStep = pkgChild * 2
				}
			} else if depth == 3 && inManifest && local == "item" {
				var id, href string
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "id":
						id = a.Value
					case "href":
						href = a.Value
					}
				}
				if id != "" && href != "" {
					if u, e := url.Parse(href); e == nil && !u.IsAbs() && u.Host == "" {
						manifest[id] = path.Join(path.Dir(opfPath), u.Path)
					}
				}
			} else if depth == 3 && inSpine && local == "itemref" {
				var ref rawRef
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "id":
						ref.id = a.Value
					case "idref":
						ref.idRef = a.Value
					}
				}
				refs = append(refs, ref)
				if len(refs) > 10000 {
					return os.ErrInvalid
				}
			}
		case xml.EndElement:
			if depth == 2 {
				inManifest = false
				inSpine = false
			}
			if depth == 1 {
				inPackage = false
			}
			depth--
		}
	}
	if idx.spineStep == 0 || len(refs) == 0 {
		return os.ErrInvalid
	}
	idx.spine = make([]spineEntry, 0, len(refs))
	for i, r := range refs {
		href := manifest[r.idRef]
		if href == "" {
			return os.ErrInvalid
		}
		ordinal := i + 1
		idx.spine = append(idx.spine, spineEntry{
			ordinal:   ordinal,
			chapterID: strconv.Itoa(ordinal),
			step:      ordinal * 2,
			itemRefID: r.id,
			idRef:     r.idRef,
			href:      href,
		})
	}
	return nil
}

func (idx *EPUBIndex) loadChapter(entry spineEntry) (*chapterDOM, error) {
	if cached, ok := idx.chapters[entry.chapterID]; ok {
		return cached, nil
	}
	raw, err := idx.readFile(entry.href)
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	htmlElem := firstElement(doc, "html")
	bodyElem := firstElement(htmlElem, "body")
	if htmlElem == nil || bodyElem == nil {
		return nil, ErrUnconfirmedCFI
	}
	dom := buildChapterDOM(doc, htmlElem, bodyElem)
	idx.chapters[entry.chapterID] = dom
	return dom, nil
}

func firstElement(n *html.Node, tag string) *html.Node {
	if n == nil {
		return nil
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, tag) {
			return c
		}
	}
	return nil
}

func isStrippedTag(tag string) bool {
	switch strings.ToLower(tag) {
	case "script", "style", "iframe", "object", "svg", "noscript", "template":
		return true
	}
	return false
}

func isBlockBreakTag(tag string) bool {
	switch strings.ToLower(tag) {
	case "p", "br", "div", "li", "h1", "h2", "h3", "h4":
		return true
	}
	return false
}

func buildChapterDOM(doc, htmlElem, bodyElem *html.Node) *chapterDOM {
	dom := &chapterDOM{
		doc:       doc,
		htmlElem:  htmlElem,
		bodyElem:  bodyElem,
		nodeSeg:   make(map[*html.Node]textSegment),
		elemStart: make(map[*html.Node]int),
		stripped:  make(map[*html.Node]bool),
	}
	var raw strings.Builder
	rawRunes := 0
	var walk func(n *html.Node, stripped bool)
	walk = func(n *html.Node, stripped bool) {
		if n.Type == html.ElementNode && isStrippedTag(n.Data) {
			stripped = true
		}
		if stripped {
			dom.stripped[n] = true
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, true)
			}
			return
		}
		switch n.Type {
		case html.ElementNode:
			dom.elemStart[n] = rawRunes
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, false)
			}
			if isBlockBreakTag(n.Data) {
				raw.WriteByte('\n')
				rawRunes++
			}
		case html.TextNode:
			count := len([]rune(n.Data))
			seg := textSegment{
				node:         n,
				rawRuneStart: rawRunes,
				rawRuneEnd:   rawRunes + count,
				runeCount:    count,
			}
			dom.segments = append(dom.segments, seg)
			dom.nodeSeg[n] = seg
			raw.WriteString(n.Data)
			rawRunes += count
		}
	}
	for c := bodyElem.FirstChild; c != nil; c = c.NextSibling {
		walk(c, false)
	}
	rawStr := raw.String()
	trimmed := strings.TrimSpace(rawStr)
	lead := 0
	for _, r := range rawStr {
		if !unicode.IsSpace(r) {
			break
		}
		lead++
	}
	if trimmed == "" {
		lead = 0
	}
	dom.text = trimmed
	dom.trimmedRunes = len([]rune(trimmed))
	dom.leadTrim = lead
	return dom
}

func (dom *chapterDOM) rawToTrimmed(rawPos int) int {
	pos := rawPos - dom.leadTrim
	if pos < 0 {
		return 0
	}
	if pos > dom.trimmedRunes {
		return dom.trimmedRunes
	}
	return pos
}

func (idx *EPUBIndex) resolveSpine(c CFI) (spineEntry, error) {
	if c.PackageStep != idx.spineStep {
		return spineEntry{}, ErrUnconfirmedCFI
	}
	ordinal := c.SpineStep / 2
	var byStep *spineEntry
	if ordinal >= 1 && ordinal <= len(idx.spine) {
		byStep = &idx.spine[ordinal-1]
	}
	if c.SpineID == "" {
		if byStep == nil {
			return spineEntry{}, ErrUnconfirmedCFI
		}
		return *byStep, nil
	}
	if byStep != nil && (byStep.itemRefID == c.SpineID || byStep.idRef == c.SpineID) {
		return *byStep, nil
	}
	var itemMatches []spineEntry
	var refMatches []spineEntry
	for _, s := range idx.spine {
		if s.itemRefID == c.SpineID {
			itemMatches = append(itemMatches, s)
		}
		if s.idRef == c.SpineID {
			refMatches = append(refMatches, s)
		}
	}
	if len(itemMatches) == 1 {
		return itemMatches[0], nil
	}
	if len(itemMatches) == 0 && len(refMatches) == 1 {
		return refMatches[0], nil
	}
	return spineEntry{}, ErrUnconfirmedCFI
}

// ResolveCFI maps a Glass/EPUB CFI to a verified chapter ID and rune range inside this EPUB.
// Returns an error if the spine position, ID assertion, DOM path, or text offset cannot be confirmed.
func (idx *EPUBIndex) ResolveCFI(raw string) (Location, error) {
	parsed, err := ParseCFI(raw)
	if err != nil {
		return Location{}, err
	}
	entry, err := idx.resolveSpine(parsed)
	if err != nil {
		return Location{}, err
	}
	if !parsed.HasLocal {
		return Location{
			ChapterID:    entry.chapterID,
			Start:        0,
			End:          0,
			CanonicalCFI: parsed.String(),
		}, nil
	}
	dom, err := idx.loadChapter(entry)
	if err != nil {
		return Location{}, err
	}
	start, err := dom.resolveSteps(parsed.StartLocal)
	if err != nil {
		return Location{}, err
	}
	end := start
	if parsed.IsRange {
		end, err = dom.resolveSteps(parsed.EndLocal)
		if err != nil || end < start {
			return Location{}, ErrUnconfirmedCFI
		}
	}
	return Location{
		ChapterID:    entry.chapterID,
		Start:        start,
		End:          end,
		CanonicalCFI: parsed.String(),
	}, nil
}

// ChapterToCFI encodes a verified chapter ID and rune range into a canonical EPUB CFI.
func (idx *EPUBIndex) ChapterToCFI(chapterID string, start, end int) (string, error) {
	if start < 0 || end < start {
		return "", ErrUnconfirmedCFI
	}
	var entry *spineEntry
	for i := range idx.spine {
		if idx.spine[i].chapterID == chapterID {
			entry = &idx.spine[i]
			break
		}
	}
	if entry == nil {
		return "", ErrUnconfirmedCFI
	}
	dom, err := idx.loadChapter(*entry)
	if err != nil {
		return "", err
	}
	if end > dom.trimmedRunes {
		return "", ErrUnconfirmedCFI
	}
	c := CFI{
		PackageStep: idx.spineStep,
		SpineStep:   entry.step,
		SpineID:     entry.itemRefID,
	}
	if dom.trimmedRunes == 0 {
		return c.String(), nil
	}
	startSteps, err := dom.stepsForTrimmedRune(start, false)
	if err != nil {
		return "", err
	}
	c.HasLocal = true
	c.StartLocal = startSteps
	if end == start {
		c.EndLocal = cloneSteps(startSteps)
		return c.String(), nil
	}
	endSteps, err := dom.stepsForTrimmedRune(end, true)
	if err != nil {
		return "", err
	}
	c.IsRange = true
	c.EndLocal = endSteps
	return c.String(), nil
}

func (dom *chapterDOM) resolveSteps(steps []CFIStep) (int, error) {
	if len(steps) == 0 {
		return 0, ErrUnconfirmedCFI
	}
	cur := dom.htmlElem
	for i, step := range steps {
		if step.Index%2 == 0 {
			if step.Index == 0 {
				return 0, ErrUnconfirmedCFI
			}
			next, err := dom.stepElement(cur, step)
			if err != nil {
				return 0, err
			}
			cur = next
			if i == len(steps)-1 {
				if cur == dom.htmlElem || !isDescendantOrSame(dom.bodyElem, cur) || dom.stripped[cur] {
					return 0, ErrUnconfirmedCFI
				}
				if cur == dom.bodyElem {
					return 0, nil
				}
				rawPos, ok := dom.elemStart[cur]
				if !ok {
					return 0, ErrUnconfirmedCFI
				}
				return dom.rawToTrimmed(rawPos), nil
			}
			continue
		}
		// Odd step: text chunk inside cur.
		if i != len(steps)-1 || !isDescendantOrSame(dom.bodyElem, cur) || dom.stripped[cur] {
			return 0, ErrUnconfirmedCFI
		}
		chunk, ok := textChunkAt(cur, step.Index)
		if !ok {
			return 0, ErrUnconfirmedCFI
		}
		utf16Off := 0
		if step.HasOffset && step.Offset != nil {
			utf16Off = *step.Offset
		}
		return dom.chunkUTF16ToTrimmed(chunk, utf16Off)
	}
	return 0, ErrUnconfirmedCFI
}

func (dom *chapterDOM) stepElement(parent *html.Node, step CFIStep) (*html.Node, error) {
	nth := step.Index / 2
	var byIndex *html.Node
	count := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			count++
			if count == nth {
				byIndex = c
				break
			}
		}
	}
	if step.ID == "" {
		if byIndex == nil {
			return nil, ErrUnconfirmedCFI
		}
		return byIndex, nil
	}
	if byIndex != nil && elemAttr(byIndex, "id") == step.ID {
		return byIndex, nil
	}
	// EPUB CFI spec: ID assertion overrides index if it uniquely identifies a descendant/document element.
	var matches []*html.Node
	var find func(n *html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode && elemAttr(n, "id") == step.ID {
			matches = append(matches, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(dom.htmlElem)
	if len(matches) == 1 && !dom.stripped[matches[0]] {
		if parent == dom.htmlElem || isDescendantOrSame(dom.bodyElem, matches[0]) {
			return matches[0], nil
		}
	}
	return nil, ErrUnconfirmedCFI
}

func textChunkAt(parent *html.Node, oddStep int) ([]*html.Node, bool) {
	if oddStep < 1 || oddStep%2 == 0 {
		return nil, false
	}
	targetGap := (oddStep - 1) / 2
	gap := 0
	var nodes []*html.Node
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.ElementNode:
			if gap == targetGap {
				return nodes, true
			}
			gap++
		case html.TextNode:
			if gap == targetGap {
				nodes = append(nodes, c)
			}
		}
	}
	if gap == targetGap {
		return nodes, true
	}
	return nil, false
}

func (dom *chapterDOM) chunkUTF16ToTrimmed(chunk []*html.Node, targetUTF16 int) (int, error) {
	if targetUTF16 < 0 || len(chunk) == 0 {
		return 0, ErrUnconfirmedCFI
	}
	seenUTF16 := 0
	for _, n := range chunk {
		seg, ok := dom.nodeSeg[n]
		if !ok {
			return 0, ErrUnconfirmedCFI
		}
		runes := []rune(n.Data)
		u16Len := utf16Len(runes)
		if targetUTF16 <= seenUTF16+u16Len {
			relUTF16 := targetUTF16 - seenUTF16
			relRune, ok := utf16OffsetToRune(runes, relUTF16)
			if !ok {
				return 0, ErrUnconfirmedCFI
			}
			return dom.rawToTrimmed(seg.rawRuneStart + relRune), nil
		}
		seenUTF16 += u16Len
	}
	return 0, ErrUnconfirmedCFI
}

func (dom *chapterDOM) stepsForTrimmedRune(trimmedPos int, preferEnd bool) ([]CFIStep, error) {
	rawPos := trimmedPos + dom.leadTrim
	for _, seg := range dom.segments {
		if preferEnd {
			if rawPos >= seg.rawRuneStart && rawPos <= seg.rawRuneEnd && seg.runeCount > 0 {
				return dom.stepsToTextNode(seg.node, rawPos-seg.rawRuneStart)
			}
		} else {
			if rawPos >= seg.rawRuneStart && rawPos < seg.rawRuneEnd {
				return dom.stepsToTextNode(seg.node, rawPos-seg.rawRuneStart)
			}
		}
	}
	// Exact boundary (e.g., end of chapter or right on a synthetic block-break newline):
	// anchor to the end of the nearest preceding text segment whose rawRuneEnd <= rawPos,
	// or the start of the next text segment if none precedes it.
	var best *textSegment
	for i := range dom.segments {
		seg := &dom.segments[i]
		if seg.runeCount == 0 {
			continue
		}
		if seg.rawRuneEnd <= rawPos {
			best = seg
		} else if best == nil {
			return dom.stepsToTextNode(seg.node, 0)
		}
	}
	if best != nil {
		return dom.stepsToTextNode(best.node, best.runeCount)
	}
	return nil, ErrUnconfirmedCFI
}

func (dom *chapterDOM) stepsToTextNode(node *html.Node, runeOffset int) ([]CFIStep, error) {
	parent := node.Parent
	if parent == nil || parent.Type != html.ElementNode {
		return nil, ErrUnconfirmedCFI
	}
	gap := 0
	u16Before := 0
	found := false
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c == node {
			found = true
			break
		}
		switch c.Type {
		case html.ElementNode:
			gap++
			u16Before = 0
		case html.TextNode:
			u16Before += utf16Len([]rune(c.Data))
		}
	}
	if !found {
		return nil, ErrUnconfirmedCFI
	}
	runes := []rune(node.Data)
	if runeOffset < 0 || runeOffset > len(runes) {
		return nil, ErrUnconfirmedCFI
	}
	off := u16Before + utf16Len(runes[:runeOffset])
	rev := []CFIStep{{Index: gap*2 + 1, Offset: &off, HasOffset: true}}
	for cur := parent; cur != nil && cur != dom.htmlElem; cur = cur.Parent {
		p := cur.Parent
		if p == nil {
			return nil, ErrUnconfirmedCFI
		}
		nth := 0
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				nth++
				if c == cur {
					break
				}
			}
		}
		if nth == 0 {
			return nil, ErrUnconfirmedCFI
		}
		rev = append(rev, CFIStep{Index: nth * 2, ID: elemAttr(cur, "id")})
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev, nil
}

func elemAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func isDescendantOrSame(ancestor, node *html.Node) bool {
	for cur := node; cur != nil; cur = cur.Parent {
		if cur == ancestor {
			return true
		}
	}
	return false
}

func utf16Len(runes []rune) int {
	n := 0
	for _, r := range runes {
		n += utf16.RuneLen(r)
	}
	return n
}

func utf16OffsetToRune(runes []rune, target int) (int, bool) {
	if target == 0 {
		return 0, true
	}
	acc := 0
	for i, r := range runes {
		acc += utf16.RuneLen(r)
		if acc == target {
			return i + 1, true
		}
		if acc > target {
			// Target split a surrogate pair.
			return 0, false
		}
	}
	return 0, false
}

// ValidateCFI checks whether raw is a syntactically valid EPUB CFI.
func ValidateCFI(raw string) error {
	_, err := ParseCFI(raw)
	return err
}

// ChapterText returns the extracted plain text of a loaded chapter (used in tests/verification).
func (idx *EPUBIndex) ChapterText(chapterID string) (string, error) {
	for _, entry := range idx.spine {
		if entry.chapterID == chapterID {
			dom, err := idx.loadChapter(entry)
			if err != nil {
				return "", err
			}
			return dom.text, nil
		}
	}
	return "", fmt.Errorf("chapter %q: %w", chapterID, ErrUnconfirmedCFI)
}
