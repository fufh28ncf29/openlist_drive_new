package syncer

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Watcher monitors authorized local sync rule directories using fsnotify and
// debounces bursts of file modifications before triggering an incremental sync run.
type Watcher struct {
	mu       sync.Mutex
	fsw      *fsnotify.Watcher
	debounce time.Duration
	onChange func(ruleID string)
	roots    map[string]string // ruleID -> clean absolute dir
	dirOwner map[string]string // watched dir -> ruleID
	timers   map[string]*time.Timer
	stopCh   chan struct{}
	doneCh   chan struct{}
	closed   bool
}

const maxWatchedDirs = 512

// NewWatcher creates and starts a background fsnotify directory watcher.
func NewWatcher(debounce time.Duration, onChange func(ruleID string)) (*Watcher, error) {
	if debounce <= 0 {
		debounce = 1500 * time.Millisecond
	}
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &Watcher{
		fsw:      fsw,
		debounce: debounce,
		onChange: onChange,
		roots:    map[string]string{},
		dirOwner: map[string]string{},
		timers:   map[string]*time.Timer{},
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
	go w.loop()
	return w, nil
}

func ignoreWatchPath(name string) bool {
	base := filepath.Base(name)
	if base == "" || base == "." {
		return false
	}
	if base == ".drive-trash" || base == ".git" || base == ".DS_Store" || base == "Thumbs.db" {
		return true
	}
	if strings.HasPrefix(base, ".drive-") && strings.HasSuffix(base, ".part") {
		return true
	}
	return false
}

// SetRules reconciles watched directories against the provided ruleID -> localDir map.
func (w *Watcher) SetRules(rules map[string]string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	nextRoots := map[string]string{}
	for id, dir := range rules {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			nextRoots[id] = filepath.Clean(dir)
		}
	}
	nextDirs := map[string]string{}
	for id, root := range nextRoots {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if p != root && ignoreWatchPath(p) {
				return filepath.SkipDir
			}
			if len(nextDirs) >= maxWatchedDirs {
				return fs.SkipAll
			}
			nextDirs[filepath.Clean(p)] = id
			return nil
		})
	}
	for oldDir := range w.dirOwner {
		if _, keep := nextDirs[oldDir]; !keep {
			_ = w.fsw.Remove(oldDir)
			delete(w.dirOwner, oldDir)
		}
	}
	for dir, id := range nextDirs {
		if _, exists := w.dirOwner[dir]; !exists {
			if err := w.fsw.Add(dir); err == nil {
				w.dirOwner[dir] = id
			}
		} else {
			w.dirOwner[dir] = id
		}
	}
	w.roots = nextRoots
}

// WatchedCount returns the number of directories currently monitored by fsnotify.
func (w *Watcher) WatchedCount() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.dirOwner)
}

func (w *Watcher) ownerFor(path string) string {
	clean := filepath.Clean(path)
	if id, ok := w.dirOwner[clean]; ok {
		return id
	}
	if id, ok := w.dirOwner[filepath.Dir(clean)]; ok {
		return id
	}
	bestLen, bestID := 0, ""
	for id, root := range w.roots {
		if clean == root || strings.HasPrefix(clean, root+string(os.PathSeparator)) {
			if len(root) > bestLen {
				bestLen, bestID = len(root), id
			}
		}
	}
	return bestID
}

func (w *Watcher) schedule(ruleID string) {
	if ruleID == "" || w.onChange == nil || w.closed {
		return
	}
	if old, ok := w.timers[ruleID]; ok {
		old.Reset(w.debounce)
		return
	}
	w.timers[ruleID] = time.AfterFunc(w.debounce, func() {
		w.mu.Lock()
		delete(w.timers, ruleID)
		closed := w.closed
		cb := w.onChange
		w.mu.Unlock()
		if !closed && cb != nil {
			cb(ruleID)
		}
	})
}

func (w *Watcher) loop() {
	defer close(w.doneCh)
	for {
		select {
		case <-w.stopCh:
			return
		case ev, ok := <-w.fsw.Events:
			if !ok {
				return
			}
			if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) == 0 {
				continue
			}
			if ignoreWatchPath(ev.Name) {
				continue
			}
			w.mu.Lock()
			if !w.closed {
				ruleID := w.ownerFor(ev.Name)
				if ruleID != "" {
					if ev.Has(fsnotify.Create) && len(w.dirOwner) < maxWatchedDirs {
						if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
							clean := filepath.Clean(ev.Name)
							if _, exists := w.dirOwner[clean]; !exists {
								if w.fsw.Add(clean) == nil {
									w.dirOwner[clean] = ruleID
								}
							}
						}
					}
					w.schedule(ruleID)
				}
			}
			w.mu.Unlock()
		case _, ok := <-w.fsw.Errors:
			if !ok {
				return
			}
		}
	}
}

// Close stops all pending debounce timers and releases OS watch descriptors.
func (w *Watcher) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	for id, t := range w.timers {
		t.Stop()
		delete(w.timers, id)
	}
	w.mu.Unlock()
	close(w.stopCh)
	_ = w.fsw.Close()
	<-w.doneCh
}
