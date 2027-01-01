package kernel

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOfficialProfileStartup(t *testing.T) {
	bin := os.Getenv("DRIVE_OPENLIST")
	if bin == "" {
		t.Skip("requires packaged official OpenList")
	}
	for _, tc := range []struct {
		name  string
		path  string
		delay int
	}{
		{"subpath", "/drive", 0},
		{"delayed", "", 27},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "已有配置 OpenList")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			cfg := filepath.Join(dir, "config.json")
			data, err := json.Marshal(map[string]any{"site_url": tc.path, "delayed_start": tc.delay})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cfg, data, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			p := NewProcess(bin)
			defer p.Stop(context.Background())
			start := time.Now()
			ready := false
			err = p.Start(ctx, dir, func(h Health) {
				t.Logf("%v %s/%s", time.Since(start).Round(time.Millisecond), h.State, h.Stage)
				if h.State == "ready" {
					ready = true
				}
			})
			if err != nil || !ready {
				t.Fatalf("official kernel did not become ready after %v: %v", time.Since(start), err)
			}
			raw, err := os.ReadFile(cfg)
			var saved struct {
				Path  string `json:"site_url"`
				Delay int    `json:"delayed_start"`
			}
			if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Path != tc.path || saved.Delay != tc.delay {
				t.Fatal("profile settings changed during startup")
			}
		})
	}
}
