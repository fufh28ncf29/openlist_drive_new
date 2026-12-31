package books

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
)

type Book struct {
	ID     string  `json:"id"`
	Rev    string  `json:"rev"`
	Title  string  `json:"title"`
	Author string  `json:"author,omitempty"`
	Format string  `json:"format"`
	File   string  `json:"fileId,omitempty"`
	Source string  `json:"sourceId,omitempty"`
	Cover  *string `json:"coverId"`
}
type Chapter struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Ordinal int    `json:"ordinal"`
}
type Part struct {
	Chapter
	Text, URL string
}
type Record struct {
	Book
	Parts                   []Part
	Library, Key, SourceRev string
}
type HighlightInput struct {
	Chapter string `json:"chapterId,omitempty"`
	Page    *int   `json:"page,omitempty"`
	Start   *int   `json:"start"`
	End     *int   `json:"end"`
	Quote   string `json:"quote,omitempty"`
	Note    string `json:"note,omitempty"`
	Color   string `json:"color,omitempty"`
	CFI     string `json:"cfi,omitempty"`
}
type Highlight struct {
	ID  string `json:"id"`
	Rev string `json:"rev"`
	HighlightInput
}

func (v HighlightInput) Valid(parts []Part) bool {
	if v.Start == nil || v.End == nil || *v.Start < 0 || *v.End < *v.Start || len(v.Note) > 65536 || len(v.Quote) > 65536 {
		return false
	}
	if v.CFI != "" {
		if v.Page != nil || ValidateCFI(v.CFI) != nil {
			return false
		}
		if len(parts) == 0 {
			return true
		}
		if v.Chapter == "" {
			return false
		}
	}
	if v.Page != nil {
		return *v.Page >= 0 && v.Chapter == ""
	}
	for _, p := range parts {
		if p.ID == v.Chapter {
			return p.URL != "" || *v.End <= utf8.RuneCountInString(p.Text)
		}
	}
	return false
}
func Supported(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".txt", ".md", ".epub", ".pdf", ".mobi", ".azw3", ".kf8", ".fb2", ".cbz", ".cbr", ".azw", ".markdown":
		return true
	}
	return false
}
func Decode(b []byte) string {
	if bytes.HasPrefix(b, []byte{0xff, 0xfe}) || bytes.HasPrefix(b, []byte{0xfe, 0xff}) {
		out, _ := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(b)
		return string(out)
	}
	if !utf8.Valid(b) {
		out, _ := simplifiedchinese.GB18030.NewDecoder().Bytes(b)
		return string(out)
	}
	return strings.TrimPrefix(string(b), "\ufeff")
}

var heading = regexp.MustCompile(`(?i)^(?:#{1,6}\s+|chapter\s+[0-9ivxlc]+|第[一二三四五六七八九十百千万零〇两0-9]+[章回卷节部篇]|序章|楔子|尾声)`)

func Append(parts []Part, title, text, link string) []Part {
	i := len(parts) + 1
	return append(parts, Part{Chapter{strconv.Itoa(i), title, i}, text, link})
}
func Plain(b []byte, title string) []Part {
	var parts []Part
	lines := strings.Split(strings.ReplaceAll(Decode(b), "\r\n", "\n"), "\n")
	var body strings.Builder
	flush := func() {
		if text := strings.TrimSpace(body.String()); text != "" {
			parts = Append(parts, title, text, "")
		}
		body.Reset()
	}
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if len(parts) < 9999 && len(t) <= 300 && heading.MatchString(t) {
			flush()
			title = strings.TrimLeft(t, "# ")
		}
		body.WriteString(line)
		body.WriteByte('\n')
	}
	flush()
	return parts
}
func Text(node *goquery.Selection) string {
	node = node.Clone()
	node.Find("script,style,iframe,object,svg,noscript,template").Remove()
	node.Find("p,br,div,li,h1,h2,h3,h4").Each(func(_ int, s *goquery.Selection) { s.AfterHtml("\n") })
	return strings.TrimSpace(node.Text())
}

// Parse only manifest entries in spine order. Never extract paths to disk.
func EPUB(b []byte) (Book, []Part, error) {
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(z.File) > 10000 {
		return Book{}, nil, os.ErrInvalid
	}
	files := map[string]*zip.File{}
	for _, v := range z.File {
		files[v.Name] = v
	}
	budget := int64(32 << 20)
	read := func(p string) ([]byte, error) {
		f := files[p]
		if f == nil || f.UncompressedSize64 > uint64(min(budget, 4<<20)) {
			return nil, os.ErrInvalid
		}
		r, e := f.Open()
		if e != nil {
			return nil, e
		}
		defer r.Close()
		data, e := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
		budget -= int64(len(data))
		if e != nil || budget < 0 || len(data) != int(f.UncompressedSize64) {
			return nil, os.ErrInvalid
		}
		return data, nil
	}
	var root struct {
		Files []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	raw, e := read("META-INF/container.xml")
	if e != nil || xml.Unmarshal(raw, &root) != nil || len(root.Files) == 0 {
		return Book{}, nil, errors.New("missing EPUB container")
	}
	opf := root.Files[0].Path
	var pkg struct {
		Title   string `xml:"metadata>title"`
		Creator string `xml:"metadata>creator"`
		Items   []struct {
			ID   string `xml:"id,attr"`
			Href string `xml:"href,attr"`
		} `xml:"manifest>item"`
		Spine []struct {
			ID string `xml:"idref,attr"`
		} `xml:"spine>itemref"`
	}
	raw, e = read(opf)
	if e != nil || xml.Unmarshal(raw, &pkg) != nil {
		return Book{}, nil, os.ErrInvalid
	}
	names := map[string]string{}
	for _, it := range pkg.Items {
		u, e := url.Parse(it.Href)
		if e == nil && !u.IsAbs() && u.Host == "" {
			names[it.ID] = path.Join(path.Dir(opf), u.Path)
		}
	}
	var parts []Part
	if len(pkg.Spine) > 10000 {
		return Book{}, nil, os.ErrInvalid
	}
	for _, it := range pkg.Spine {
		raw, e = read(names[it.ID])
		if e != nil {
			return Book{}, nil, e
		}
		d, e := goquery.NewDocumentFromReader(bytes.NewReader(raw))
		if e != nil {
			return Book{}, nil, e
		}
		title := strings.TrimSpace(d.Find("h1,h2,h3").First().Text())
		if title == "" {
			title = d.Find("title").First().Text()
		}
		if title == "" {
			title = path.Base(names[it.ID])
		}
		parts = Append(parts, title, Text(d.Find("body")), "")
	}
	return Book{Title: pkg.Title, Author: pkg.Creator}, parts, nil
}
