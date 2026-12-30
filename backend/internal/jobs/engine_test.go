//go:build !openlist_embedded

package jobs

import (
	"context"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"path/filepath"
	"testing"
	"time"
)

func TestPauseCancelRetry(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "drive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bus := events.New("test")
	defer bus.Close()
	e, err := New(db, bus, func(ctx context.Context, _ Task, _ Report) error { <-ctx.Done(); return ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	j, err := e.Apply("create", nil, func() (Task, string, error) { return Create("test", "", nil, nil) })
	if err != nil {
		t.Fatal(err)
	}
	wait := func(state string) {
		for i := 0; i < 200; i++ {
			task, _ := e.Get(j.ID)
			if task.Job.State == state {
				j = task.Job
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal(state)
	}
	action := func(a string) {
		j, err = e.Apply(a, nil, func() (Task, string, error) { return e.Action(j.ID, j.Rev, a) })
		if err != nil {
			t.Fatal(a, err)
		}
	}
	wait("running")
	action("pause")
	wait("paused")
	action("resume")
	wait("running")
	action("cancel")
	wait("cancelled")
	id := j.ID
	action("retry")
	if j.Parent != id || j.ID == id {
		t.Fatal("retry identity")
	}
}

func TestCentersDoNotWaitForEachOther(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "drive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bus := events.New("test")
	defer bus.Close()
	started := make(chan int, 8)
	e, err := New(db, bus, func(ctx context.Context, task Task, _ Report) error {
		started <- lane(task)
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	for i, kind := range []string{"library.scan", "cinema.scan", "collection.scan", "collection.scan", "transfer"} {
		center := []string{"photos", "personal", "music", "books", "files"}[i]
		_, err := e.Apply(center, nil, func() (Task, string, error) {
			return Create(kind, "site", map[string]string{"Center": center}, nil)
		})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-started:
			if got != (i+1)%5 {
				t.Fatal("wrong queue", got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("blocked behind previous scan", center)
		}
	}
}
