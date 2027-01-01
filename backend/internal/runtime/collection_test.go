//go:build !openlist_embedded

package runtime_test

import (
	"fmt"
	b "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	m "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/music"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestMusicQueueAndPlaylists(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	mustWrite(t, f.remote, "Alice - Sample.mp3", "fixture")
	mustWrite(t, f.remote, "Alice - Sample.lrc", "[offset:12]\n[00:01.20][00:03]test\n[00:01.20]translation")
	l := f.libraryOf("music")
	f.scanMovie(l)
	var songs struct{ Items []m.Song }
	f.call("GET", "/music/tracks?libraryId="+l.ID+"&artist=Alice", "", 200, &songs)
	if len(songs.Items) != 1 {
		t.Fatal(songs)
	}
	var groups struct {
		Items []struct {
			ID    string
			Count int
		}
	}
	group := "/music/tracks?libraryId=" + l.ID + "&group=artists"
	f.call("GET", group, "", 200, &groups)
	if len(groups.Items) != 1 || groups.Items[0].Count != 1 {
		t.Fatal("missing artist group")
	}
	f.call("GET", group+"&groupKey="+groups.Items[0].ID, "", 200, &songs)
	if len(songs.Items) != 1 || songs.Items[0].Artist != "Alice" {
		t.Fatal("wrong group members", songs)
	}
	id := songs.Items[0].ID
	var lyrics m.Lyrics
	route := "/music/tracks/" + id + "/lyrics"
	f.call("GET", route, "", 200, &lyrics)
	if len(lyrics.Lines) != 2 || lyrics.Lines[0].Translation != "translation" || *lyrics.Lines[0].Start != 1200 || lyrics.Offset != 12 {
		t.Fatal(lyrics)
	}
	f.call("PUT", route, `{"lrc":"manual","offsetMs":100}`, 200, nil)
	var playlist m.Playlist
	f.call("POST", "/music/playlists", fmt.Sprintf(`{"name":"test","siteId":%q,"trackIds":[%q]}`, f.site, id), 201, &playlist)
	var q m.Queue
	f.call("POST", "/music/queue/actions", fmt.Sprintf(`{"rev":"0","action":"replace","trackIds":[%q,%q]}`, id, id), 200, &q)
	if len(q.Entries) != 2 || q.Session == nil {
		t.Fatal(q)
	}
	event := fmt.Sprintf(`{"entryId":%q,"sessionId":%q,"state":"ended","seq":"1","positionMs":100}`, *q.Current, *q.Session)
	f.call("POST", "/music/queue/events", event, 200, &q)
	rev := q.Rev
	f.call("POST", "/music/queue/events", event, 200, &q)
	if q.Rev != rev || *q.Current != q.Entries[1].ID {
		t.Fatal(q)
	}
	f.restart()
	f.call("GET", route, "", 200, &lyrics)
	if lyrics.Source != "manual" {
		t.Fatal(lyrics)
	}
	f.call("GET", "/music/playlists/"+playlist.ID, "", 200, &playlist)
	f.call("POST", "/music/queue/actions", `{"action":"clear","rev":"0"}`, 412, nil)
}
func TestBooksAndSources(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	mustWrite(t, f.remote, "Book.txt", "第一章\n文字\n第二章\n测试")
	l := f.libraryOf("books")
	f.scanMovie(l)
	var list struct{ Items []b.Book }
	f.call("GET", "/books?libraryId="+l.ID, "", 200, &list)
	if len(list.Items) != 1 {
		t.Fatal(list)
	}
	id := list.Items[0].ID
	f.call("GET", "/books?libraryId="+l.ID+"&category=pdf", "", 200, &list)
	if len(list.Items) != 0 {
		t.Fatal("text included in PDF category")
	}
	p := "/books/" + id
	var parts struct{ Items []b.Chapter }
	f.call("GET", p+"/chapters", "", 200, &parts)
	if len(parts.Items) != 2 {
		t.Fatal(parts)
	}
	f.call("GET", p+"/chapters/2", "", 200, nil)
	f.call("PUT", p+"/progress", `{"completed":false,"chapterId":"1","offset":2}`, 200, nil)
	var pos struct{ Offset int }
	f.call("GET", "/media/"+id+"/progress", "", 200, &pos)
	if pos.Offset != 2 {
		t.Fatal(pos)
	}
	var shelf struct {
		Items []struct {
			ID      string
			Reading struct{ ChapterID string }
		}
	}
	f.call("GET", "/books?libraryId="+l.ID+"&category=reading", "", 200, &shelf)
	if len(shelf.Items) != 1 || shelf.Items[0].ID != id || shelf.Items[0].Reading.ChapterID != "1" {
		t.Fatal(shelf)
	}
	f.call("GET", "/books?libraryId="+l.ID+"&category=online", "", 200, &shelf)
	if len(shelf.Items) != 0 {
		t.Fatal("local book in subscription shelf")
	}
	var mark b.Highlight
	f.call("POST", p+"/highlights", `{"chapterId":"2","start":0,"end":2,"note":"note"}`, 201, &mark)
	q := req(f.app.Info, "DELETE", p+"/highlights/"+mark.ID, "")
	q.Header.Set("If-Match", strconv.Quote(mark.Rev))
	check(t, q, 200)
	src := `[{"bookSourceName":"bad","bookSourceUrl":"https://127.0.0.1","enabled":true,"searchUrl":"javascript:blocked","jsLib":"blocked"}]`
	if e := os.WriteFile(filepath.Join(f.local, "list.json"), []byte(src), 0600); e != nil {
		t.Fatal(e)
	}
	f.run("/book-sources/import", `{"source":{"rootId":"r","relative":"list.json"},"replace":false}`)
	var sources struct{ Items []b.Source }
	f.call("GET", "/book-sources", "", 200, &sources)
	if len(sources.Items) != 1 || sources.Items[0].Enabled || len(sources.Items[0].Unsupported) == 0 {
		t.Fatal(sources)
	}
}

func TestWebSourceImport(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	var preview []struct {
		Duplicate   bool
		Unsupported []string
	}
	f.call("POST", "/book-sources/preview", `{"content":[{"name":"one","baseUrl":"https://example.org"},{"name":"two","baseUrl":"https://example.org"}]}`, 200, &preview)
	if len(preview) != 2 || preview[0].Duplicate || !preview[1].Duplicate || len(preview[0].Unsupported) == 0 {
		t.Fatal(preview)
	}
	var before struct{ Items []b.Source }
	f.call("GET", "/book-sources", "", 200, &before)
	if len(before.Items) != 0 {
		t.Fatal("preview wrote sources")
	}
	f.call("POST", "/book-sources/import", `{"content":[],"replace":false}`, 422, nil)
	f.run("/book-sources/import", `{"content":[{"name":"unsupported","baseUrl":"https://example.org","enabled":true,"rules":{}}],"replace":false}`)
	var page struct{ Items []b.Source }
	f.call("GET", "/book-sources", "", 200, &page)
	if len(page.Items) != 1 || page.Items[0].Enabled || len(page.Items[0].Unsupported) == 0 {
		t.Fatal(page)
	}
}
