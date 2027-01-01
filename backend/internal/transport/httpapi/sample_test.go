package httpapi

import (
	"strings"
	"testing"
	"unicode/utf8"

	b "github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
)

func TestReadingSample(t *testing.T) {
	parts := b.Append(nil, "起", "", "https://example.org/1")
	parts = b.Append(parts, "终", "", "https://example.org/2")
	res := sampleChapter(parts, strings.Repeat("文", 1900))
	if len(res) != 4 || res["chapter"] != "起" || res["latest"] != "终" || res["count"] != 2 || utf8.RuneCountInString(res["excerpt"].(string)) != 1800 {
		t.Fatal("unexpected sample")
	}
}
