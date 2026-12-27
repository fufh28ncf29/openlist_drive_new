//go:build !openlist_embedded

package store

import _ "modernc.org/sqlite"

func driver() (string, error) { return "sqlite", nil }
