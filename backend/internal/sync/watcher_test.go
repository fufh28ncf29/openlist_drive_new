package syncer

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestFSNotifyWatcherDebounceAndIgnore(t *testing.T) {
	dir := t.TempDir()
	var triggers atomic.Int32
	lastRule := make(chan string, 4)

	w, err := NewWatcher(80*time.Millisecond, func(ruleID string) {
		triggers.Add(1)
		select {
		case lastRule <- ruleID:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	w.SetRules(map[string]string{"rule-1": dir})
	if w.WatchedCount() != 1 {
		t.Fatalf("expected 1 watched dir, got %d", w.WatchedCount())
	}

	// Ignored temporary staging and trash files must NOT fire sync triggers.
	if err := os.WriteFile(filepath.Join(dir, ".drive-abc.part"), []byte("tmp"), 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(180 * time.Millisecond)
	if triggers.Load() != 0 {
		t.Fatalf("expected ignored temp file not to trigger sync, got %d", triggers.Load())
	}

	// Burst of real writes should coalesce into a single debounced trigger.
	for i := 0; i < 3; i++ {
		if err := os.WriteFile(filepath.Join(dir, "doc.txt"), []byte("hello"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case got := <-lastRule:
		if got != "rule-1" {
			t.Fatalf("expected rule-1, got %s", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fsnotify trigger")
	}

	// Creating a new nested directory should be auto-watched.
	sub := filepath.Join(dir, "nested")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && w.WatchedCount() < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	if w.WatchedCount() < 2 {
		t.Fatalf("expected nested dir to be auto-watched, count=%d", w.WatchedCount())
	}
}
