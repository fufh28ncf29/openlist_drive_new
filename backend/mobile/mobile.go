// Package mobile is the gomobile binding surface. No domain SDK lives here.
package mobile

import (
	"errors"
	"sync"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
)

var mu sync.Mutex
var active *runtime.Runtime

func Start(dataDir string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if active != nil {
		return "", errors.New("already started")
	}
	r, err := runtime.Start(dataDir)
	if err != nil {
		return "", err
	}
	reply, err := r.Info.JSON()
	if err != nil {
		r.Stop()
		return "", err
	}
	active = r
	return reply, nil
}

func Suspend() {
	mu.Lock()
	defer mu.Unlock()
	if active != nil {
		active.Suspend()
	}
}

func Resume() {
	mu.Lock()
	defer mu.Unlock()
	if active != nil {
		active.Resume()
	}
}

func Stop() error {
	mu.Lock()
	defer mu.Unlock()
	if active == nil {
		return nil
	}
	err := active.Stop()
	active = nil
	return err
}
