package ios

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
	if err := os.WriteFile(filepath.Join(dir, "data.db"), []byte("existing"), 0600); err != nil {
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

func TestProfileRelocation(t *testing.T) {
	const suffix = "/Library/Application Support/app.openlist.drive.unified/profile/OpenList"
	dir := t.TempDir() + suffix
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "config.json")
	raw := []byte(`{"database":{"db_file":"/old` + suffix + `/data.db"},"log":{"name":"/custom/log/log.log"}}`)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "data.db")
	if os.WriteFile(db, nil, 0600) != nil || drivePrepare(dir) == nil {
		t.Fatal("accepted empty relocated database")
	}
	if os.WriteFile(db, []byte("existing"), 0600) != nil || drivePrepare(dir) != nil || drivePrepare(dir) != nil {
		t.Fatal("profile relocation failed")
	}
	now, _ := os.ReadFile(file)
	if bytes.Contains(now, []byte("/old/")) || !bytes.Contains(now, []byte("/custom/log/log.log")) {
		t.Fatal("unexpected profile rewrite")
	}
}

func TestLiveContainerResignedBundleRelocation(t *testing.T) {
	dir := t.TempDir() + "/Library/Application Support/test.resign.lc/profile/OpenList"
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "config.json")
	raw := []byte(`{"database":{"db_file":"/var/mobile/Containers/Data/Application/OLD-UUID/Library/Application Support/app.openlist.drive.unified/profile/OpenList/data.db"},"temp_dir":"/var/mobile/Containers/Data/Application/OLD-UUID/Library/Application Support/app.openlist.drive.unified/profile/OpenList/temp"}`)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data.db"), []byte("sqlite"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := PrepareDir(dir); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(file)
	var cfg struct {
		Database struct {
			DBFile string `json:"db_file"`
		} `json:"database"`
		TempDir string `json:"temp_dir"`
	}
	if err := json.Unmarshal(now, &cfg); err != nil {
		t.Fatalf("invalid rewritten config.json: %v", err)
	}
	gotDB := filepath.ToSlash(cfg.Database.DBFile)
	gotTmp := filepath.ToSlash(cfg.TempDir)
	if bytes.Contains(now, []byte("OLD-UUID")) ||
		!strings.HasSuffix(gotDB, "test.resign.lc/profile/OpenList/data.db") ||
		!strings.HasSuffix(gotTmp, "test.resign.lc/profile/OpenList/temp") {
		t.Fatalf("LiveContainer resigned bundle relocation failed: db=%q temp=%q", gotDB, gotTmp)
	}
}
