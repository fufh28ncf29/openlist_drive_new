// Package files owns canonical remote paths and the shared file representation.
package files

import (
	"mime"
	"net/url"
	"path"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func Path(v string) bool {
	if !strings.HasPrefix(v, "/") || strings.ContainsAny(v, "\\\x00\r\n") || path.Clean(v) != v {
		return false
	}
	// A percent-encoded separator or dot segment could be reinterpreted by a proxy.
	decoded, err := url.PathUnescape(v)
	if err == nil && decoded != v && (strings.Count(decoded, "/") != strings.Count(v, "/") || path.Clean(decoded) != decoded || strings.ContainsAny(decoded, "\\\x00")) {
		return false
	}
	return true
}
func Kind(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".heic", ".heif", ".jpg", ".jpeg", ".webp", ".png", ".avif", ".gif":
		return "photo"
	case ".mov", ".mkv", ".mp4", ".webm", ".avi", ".m4v":
		return "video"
	case ".flac", ".mp3", ".wav", ".aac", ".m4a", ".ogg":
		return "audio"
	case ".epub", ".mobi", ".azw3":
		return "book"
	case ".pdf", ".txt", ".md", ".docx", ".xlsx":
		return "document"
	}
	return "other"
}

func Describe(f *store.File) {
	if f.Kind == "folder" {
		f.Actions = []string{"list"}
		return
	}
	f.Actions = []string{"inline", "download"}
	f.Mime = mime.TypeByExtension(strings.ToLower(path.Ext(f.Name)))
	if f.Mime == "" {
		f.Mime = "application/octet-stream"
	}
}
