//go:build openlist_embedded

package store

import (
	"database/sql"
	"testing"
)

func TestMissingHostDriver(t *testing.T) {
	if len(sql.Drivers()) != 0 {
		t.Fatal("unexpected bundled driver")
	}
	if _, err := driver(); err == nil {
		t.Fatal("accepted missing host driver")
	}
}
