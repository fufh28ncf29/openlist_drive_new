//go:build !openlist_embedded

package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestSnapshotAndUndo(t *testing.T) {
	ctx := context.Background()
	a, _ := pairStore(t, "a")
	b, _ := pairStore(t, "b")
	site := Site{ID: "b", Name: "target", Rev: "1"}
	if err := a.Batch(ctx, Change{"data:a:favorites", "/x", "/x"}, Change{"media:tags", "a1", json.RawMessage(`{"values":["local"]}`)}, Change{"vault", "a", "secret"}, Change{"data:a:libraries", "a~one", json.RawMessage(`{"kind":"photos","root":{"siteId":"a","path":"/"},"exclude":[],"recursive":true}`)}); err != nil {
		t.Fatal(err)
	}
	p, err := a.ExportProfile(ctx, Site{ID: "a", Name: "source"})
	if err != nil || len(p.Entries) != 3 {
		t.Fatal("export", err, len(p.Entries))
	}
	p.Prefs.Parallel = 17
	stage := func() {
		plan, err := b.RestoreProfile(ctx, site, p, true, "")
		if err != nil || plan.Added != 3 {
			t.Fatal("preview", plan, err)
		}
		if _, err = b.RestoreProfile(ctx, site, p, true, "stale"); !errors.Is(err, ErrRevision) {
			t.Fatal("stale preview", err)
		}
		if _, err = b.RestoreProfile(ctx, site, p, true, plan.Token); err != nil {
			t.Fatal(err)
		}
		repeat, err := b.RestoreProfile(ctx, site, p, true, "")
		if err != nil || repeat.Added != 0 || repeat.Conflicts != 3 {
			t.Fatal("duplicate", repeat, err)
		}
	}
	stage()
	if err = b.UndoProfile(ctx, "b"); err != nil {
		t.Fatal("undo", err)
	}
	stage()
	if err = b.Batch(ctx, Change{"media:tags", "b1", json.RawMessage(`{"values":["new"]}`)}); err != nil {
		t.Fatal(err)
	}
	if err = b.UndoProfile(ctx, "b"); !errors.Is(err, ErrRevision) {
		t.Fatal("overwrote later edits", err)
	}
	var name string
	if err = b.Load(ctx, "data:b:favorites", "/x", &name); err != nil || name != "/x" {
		t.Fatal("partial rollback", err)
	}
}
