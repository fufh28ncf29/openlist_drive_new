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
	case ".epub", ".mobi", ".azw3", ".azw", ".kf8", ".fb2", ".cbz", ".cbr", ".markdown":
		return "book"
	case ".pdf", ".txt", ".md", ".docx", ".xlsx":
		return "document"
	}
	return "other"
}

// Desktop registries and mobile MIME tables differ. The native media
// protocol only forwards audio/* and video/*, so resolve known types here.
var mediaTypes = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime",
	".mkv": "video/x-matroska", ".webm": "video/webm", ".avi": "video/x-msvideo",
	".flac": "audio/flac", ".mp3": "audio/mpeg", ".wav": "audio/wav",
	".aac": "audio/aac", ".m4a": "audio/mp4", ".ogg": "audio/ogg",
}

func Describe(f *store.File) {
	if f.Kind == "folder" {
		f.Actions = []string{"list", "download"}
		return
	}
	f.Actions = []string{"inline", "download"}
	ext := strings.ToLower(path.Ext(f.Name))
	f.Mime = mediaTypes[ext]
	if f.Mime == "" {
		f.Mime = mime.TypeByExtension(ext)
	}
	if f.Mime == "" {
		f.Mime = "application/octet-stream"
	}
}
