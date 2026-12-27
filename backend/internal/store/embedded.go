//go:build openlist_embedded

package store

import (
	"database/sql"
	"errors"
	"runtime"
)

// The pinned OpenList host registers its driver before calling mobile.Start.
// Never link a second copy of SQLite or silently switch iOS to modernc.
func driver() (string, error) {
	want := "sqlite"
	if runtime.GOOS == "ios" {
		want = "sqlite3"
	}
	for _, name := range sql.Drivers() {
		if name == want {
			return want, nil
		}
	}
	return "", errors.New("host SQLite driver not registered: " + want)
}
