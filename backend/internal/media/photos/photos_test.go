package photos

import (
	"encoding/binary"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"strconv"
	"testing"
)

func TestPairScope(t *testing.T) {
	still := Source{File: store.File{ID: "a", Name: "a.heic", Path: "/d/a.heic", Kind: "photo"}}
	mov := Source{File: store.File{ID: "b", Name: "A.MOV", Path: "/d/A.MOV", Kind: "video"}}
	if got := Pair("l", []Source{mov, still}, nil); len(got) != 1 || got[0].Kind != "live" {
		t.Fatal(got)
	}
	if got := Pair("l", []Source{mov, still, still}, nil); len(got) != 3 {
		t.Fatal(got)
	}
	mov.File.Path = "/other/A.MOV"
	if got := Pair("l", []Source{mov, still}, nil); len(got) != 2 {
		t.Fatal(got)
	}
	mov.File.Path = "/d/A.MOV"
	mov.Metadata.Identifier = "a"
	still.Metadata.Identifier = "b"
	if got := Pair("l", []Source{mov, still}, nil); len(got) != 2 {
		t.Fatal(got)
	}
}
func TestQuickTime(t *testing.T) {
	b := make([]byte, 32)
	be := binary.BigEndian
	be.PutUint32(b, 32)
	copy(b[4:], "mvhd")
	be.PutUint32(b[20:], 1000)
	be.PutUint32(b[24:], 3020)
	var m media.Metadata
	movie(b, &m)
	if m.Duration != 3020 {
		t.Fatal(m)
	}
}

func TestLargeAlbumAcrossPages(t *testing.T) {
	items := make([]Source, 10001)
	for i := range items {
		k := strconv.Itoa(i)
		items[i].File = store.File{ID: k, Path: "/set/" + k + ".jpg", Name: k + ".jpg", Kind: "photo"}
	}
	items[99].File = store.File{ID: "still", Path: "/set/p.heic", Name: "p.heic", Kind: "photo"}
	items[10000].File = store.File{ID: "mov", Path: "/set/P.MOV", Name: "P.MOV", Kind: "video"}
	out := Pair("large", items, nil)
	live := 0
	for _, a := range out {
		if a.Kind == "live" {
			live++
		}
	}
	if len(out) != 10000 || live != 1 {
		t.Fatal(len(out), live)
	}
}
