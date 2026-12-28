package files

import (
	"strings"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func TestNativePlaybackTypes(t *testing.T) {
	for _, ext := range []string{"mp4", "M4V", "mov", "mkv", "webm", "avi", "flac", "mp3", "WAV", "aac", "m4a", "ogg"} {
		name := "clip." + ext
		f := store.File{Name: name, Kind: Kind(name)}
		Describe(&f)
		if (f.Kind != "audio" && f.Kind != "video") || !strings.HasPrefix(f.Mime, f.Kind+"/") {
			t.Errorf("%s cannot pass native media protocol: %s", name, f.Mime)
		}
	}
}
