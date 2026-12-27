package ios

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestContainerRelocation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := []byte(`{"database":{"db_file":"/old/Library/Application Support/OpenList/data.db"},"temp_dir":"/custom/tmp"}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if drivePrepare(dir) == nil {
		t.Fatal("accepted missing database")
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, raw) {
		t.Fatal("overwrote original")
	}
	if err := os.WriteFile(filepath.Join(dir, "data.db"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := drivePrepare(dir); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if bytes.Contains(got, []byte("/old/")) || !bytes.Contains(got, []byte("/custom/tmp")) {
		t.Fatal("incorrect rewrite")
	}
}

func TestSynchronousFatal(t *testing.T) {
	defer func() { boot.attempted = false }()
	var exit func(int)
	var restored bool
	err := Guard(t.TempDir(), func(f func(int)) func(bool) {
		exit = f
		return func(ok bool) { restored = !ok }
	}, func() error { exit(1); return nil })
	if err == nil || !restored {
		t.Fatal("exit was not guarded")
	}
}
