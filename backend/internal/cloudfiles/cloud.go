// Package cloudfiles adapts the Windows Cloud Filter API. The drive service
// owns the remote namespace, credentials, revisions and task lifecycle.
package cloudfiles

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrUnavailable = errors.New("cloud files unavailable")
	ErrConflict    = errors.New("cloud placeholder conflict")
	ErrDirty       = errors.New("local edits not synchronized")
	ErrUnconfirmed = errors.New("cloud state not confirmed")
)

type Fetch func(ctx context.Context, identity string, offset, length int64) (io.ReadCloser, error)

type Root interface {
	Watch(func(context.Context, string, string)) error
	Create(relative, identity string, size int64) error
	Inspect(relative, identity string) (Info, error)
	Change(relative, identity, action string, size int64) error
	OpenEdits(relative, identity string) (*os.File, int64, error)
	Close()
}

type Info struct {
	OnDisk   int64 `json:"onDiskBytes"`
	Modified int64 `json:"modifiedBytes"`
	Pinned   bool  `json:"pinned"`
	Unpinned bool  `json:"unpinned"`
	InSync   bool  `json:"inSync"`
}

func (s Info) Dirty() bool { return !s.InSync || s.Modified != 0 }

func (s Info) State(size int64) string {
	switch {
	case s.Dirty():
		return "dirty"
	case s.Pinned && s.OnDisk >= size:
		return "pinned"
	case s.OnDisk == 0:
		return "online"
	case s.OnDisk < size:
		return "partial"
	default:
		return "local"
	}
}

// Recheck under the very handle used for the operation, then require a
// second observation. A pin flag alone says nothing about occupied bytes.
func change(action string, size int64, inspect func() (Info, error), pin func(bool) error, apply func() error) error {
	before, err := inspect()
	if err != nil {
		return err
	}
	if before.Dirty() {
		return ErrDirty
	}
	if action != "release" && action != "pin" || size < 0 {
		return ErrConflict
	}
	want := action == "pin"
	if err := pin(want); err != nil {
		return err
	}
	if size > 0 && (want && before.OnDisk < size || !want && before.OnDisk > 0) {
		if err := apply(); err != nil {
			_ = pin(before.Pinned)
			return err
		}
	}
	after, err := inspect()
	if err != nil {
		return err
	}
	if after.Dirty() || after.Pinned != want || want && after.OnDisk < size || !want && after.OnDisk != 0 {
		return ErrUnconfirmed
	}
	return nil
}

func ValidName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.TrimRight(name, " .") != name || strings.ContainsAny(name, `<>:"/\|?*`) {
		return false
	}
	for _, ch := range name {
		if ch < 32 {
			return false
		}
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch strings.TrimSpace(base) {
	case "AUX", "CON", "NUL", "PRN", "CONIN$", "CONOUT$":
		return false
	}
	return !(len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9') && filepath.IsLocal(name)
}

func validRelative(rel string) bool {
	if !fs.ValidPath(rel) || !filepath.IsLocal(rel) {
		return false
	}
	for _, name := range strings.Split(rel, "/") {
		if !ValidName(name) {
			return false
		}
	}
	return true
}
