//go:build !openlist_embedded

package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

func TestDuplicateScopesUnresolvedCFIAndInvalidPrefs(t *testing.T) {
	ctx := context.Background()
	b, _ := pairStore(t, "b")
	site := Site{ID: "b", Name: "target", Rev: "1"}
	// Existing library under an unrelated random ID covering (photos, /Photos).
	if err := b.Batch(ctx, Change{
		"data:b:libraries", "b~existing-random-id",
		json.RawMessage(`{"id":"b~existing-random-id","rev":"1","count":"0","kind":"photos","root":{"siteId":"b","path":"/Photos"},"exclude":[],"recursive":true}`),
	}); err != nil {
		t.Fatal(err)
	}

	// Invalid preferences must fail upfront at preview, before any write token is issued.
	badPrefs := Profile{Source: "bad", Prefs: &Preferences{Parallel: 999, Cache: "100"}, Entries: []Entry{}}
	if _, err := b.RestoreProfile(ctx, site, badPrefs, true, ""); !errors.Is(err, ErrRevision) {
		t.Fatalf("expected invalid prefs error at preview, got %v", err)
	}

	p := Profile{
		Source: "Glass mixed",
		Entries: []Entry{
			// Duplicate of existing (photos, /Photos) under a different key -> duplicate_scope conflict.
			{Scope: "libraries", Key: "glass-photos-1", Value: json.RawMessage(`{"kind":"photos","root":{"path":"/Photos"},"recursive":true,"exclude":[]}`)},
			// Same path /Photos with a DIFFERENT kind (personal) -> allowed!
			{Scope: "libraries", Key: "glass-personal-1", Value: json.RawMessage(`{"kind":"personal","root":{"path":"/Photos"},"recursive":true,"exclude":[]}`)},
			// Two duplicate (movies, /Movies) scopes in the same archive with different keys -> 1 added, 1 duplicate_scope!
			{Scope: "libraries", Key: "glass-movies-a", Value: json.RawMessage(`{"kind":"movies","root":{"path":"/Movies"},"recursive":true,"exclude":[]}`)},
			{Scope: "libraries", Key: "glass-movies-b", Value: json.RawMessage(`{"kind":"movies","root":{"path":"/Movies"},"recursive":true,"exclude":[]}`)},
			// Unresolved CFI highlight (missing chapterId/start/end) -> MUST be rejected at store layer!
			{Scope: "highlights", Key: "rawcfi:/x", Value: json.RawMessage(`{"cfi":"epubcfi(/6/4!/4/2/1:0)","note":"unconfirmed"}`)},
			// Unresolved CFI progress (missing chapterId/positionMs/page) -> MUST be rejected at store layer!
			{Scope: "progress", Key: "/x", Value: json.RawMessage(`{"cfi":"epubcfi(/6/4!/4/2/1:0)","completed":false}`)},
			// Confirmed highlight WITH valid reversible CFI -> accepted!
			{Scope: "highlights", Key: "okcfi:/x", Value: json.RawMessage(`{"chapterId":"2","start":0,"end":5,"cfi":"epubcfi(/6/4!/4/2,/1:0,/1:5)","note":"verified"}`)},
		},
	}

	plan, err := b.RestoreProfile(ctx, site, p, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Added != 3 || plan.Conflicts != 2 || plan.Skipped != 2 {
		t.Fatalf("unexpected plan counts: %+v", plan)
	}
	if plan.Reasons["duplicate_scope"] != 2 || plan.Reasons["invalid_entry"] != 2 {
		t.Fatalf("unexpected plan reasons: %+v", plan.Reasons)
	}
	if _, err = b.RestoreProfile(ctx, site, p, false, plan.Token); err != nil {
		t.Fatal(err)
	}

	// Verify exact library count: 1 existing + 2 added = 3 (zero duplicate scopes!).
	libs, err := All[json.RawMessage](ctx, b, "data:b:libraries")
	if err != nil || len(libs) != 3 {
		t.Fatalf("expected 3 unique library scopes, got %d (%v)", len(libs), err)
	}
	// Verify confirmed CFI highlight survived and round-trips through ExportProfile.
	exported, err := b.ExportProfile(ctx, site)
	if err != nil {
		t.Fatal(err)
	}
	foundCFI := false
	for _, e := range exported.Entries {
		if e.Scope == "highlights" && e.Key == "okcfi:/x" {
			var h struct {
				Chapter string `json:"chapterId"`
				CFI     string `json:"cfi"`
			}
			if json.Unmarshal(e.Value, &h) == nil && h.Chapter == "2" && h.CFI == "epubcfi(/6/4!/4/2,/1:0,/1:5)" {
				foundCFI = true
			}
		}
		if e.Scope == "highlights" && e.Key == "rawcfi:/x" {
			t.Fatal("unresolved CFI highlight was written")
		}
	}
	if !foundCFI {
		t.Fatalf("confirmed CFI highlight missing from export: %+v", exported.Entries)
	}
}

func TestPowerLossWALRecoveryAndRestart(t *testing.T) {
	ctx := context.Background()
	liveDir := t.TempDir()
	dbPath := filepath.Join(liveDir, "drive.db")
	s, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	site, err := s.SaveSite(ctx, Site{ID: "s1", Name: "demo", Base: "https://demo.invalid"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Publish(ctx, site, "/", "", "1", []File{{ID: "f1", Path: "/book.epub", Name: "book.epub", Kind: "book"}}); err != nil {
		t.Fatal(err)
	}

	p := Profile{
		Source: "Glass crash-test",
		Prefs:  &Preferences{Parallel: 12, Cache: "2097152"},
		Entries: []Entry{
			{Scope: "favorites", Key: "/book.epub", Value: json.RawMessage(`"/book.epub"`)},
			{Scope: "libraries", Key: "books1", Value: json.RawMessage(`{"kind":"books","root":{"path":"/"},"recursive":true,"exclude":[]}`)},
			{Scope: "progress", Key: "/book.epub", Value: json.RawMessage(`{"chapterId":"2","offset":4,"cfi":"epubcfi(/6/4!/4/2/1:4)","completed":false}`)},
			{Scope: "highlights", Key: "h1:/book.epub", Value: json.RawMessage(`{"chapterId":"2","start":4,"end":9,"cfi":"epubcfi(/6/4!/4/2,/1:4,/1:9)","note":"keep"}`)},
		},
	}
	plan, err := s.RestoreProfile(ctx, site, p, true, "")
	if err != nil || plan.Added != 4 {
		t.Fatalf("preview failed: %+v %v", plan, err)
	}
	if _, err = s.RestoreProfile(ctx, site, p, true, plan.Token); err != nil {
		t.Fatalf("restore failed: %v", err)
	}

	// Snapshot live DB + uncheckpointed WAL WITHOUT closing s (simulating sudden power cut before checkpoint; -shm lost).
	mainBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	walBytes, err := os.ReadFile(dbPath + "-wal")
	if err != nil || len(walBytes) == 0 {
		t.Fatalf("expected non-empty live WAL before close: len=%d err=%v", len(walBytes), err)
	}

	verifyRecovered := func(t *testing.T, extraTornTail []byte) {
		t.Helper()
		dir := t.TempDir()
		recoveredPath := filepath.Join(dir, "drive.db")
		if err := os.WriteFile(recoveredPath, mainBytes, 0600); err != nil {
			t.Fatal(err)
		}
		walCopy := append(append([]byte{}, walBytes...), extraTornTail...)
		if err := os.WriteFile(recoveredPath+"-wal", walCopy, 0600); err != nil {
			t.Fatal(err)
		}
		reopened, err := Open(ctx, recoveredPath)
		if err != nil {
			t.Fatalf("reopen after simulated power loss: %v", err)
		}
		defer reopened.Close()

		// Verify all committed items and preferences survived with exact counts and paths.
		settings, err := reopened.Settings(ctx)
		if err != nil || settings.Parallel != 12 || settings.CacheBytes != "2097152" {
			t.Fatalf("preferences lost after power loss: %+v %v", settings, err)
		}
		exported, err := reopened.ExportProfile(ctx, site)
		if err != nil || len(exported.Entries) != 4 {
			t.Fatalf("expected 4 restored entries after power loss, got %d (%v)", len(exported.Entries), err)
		}
		// Re-previewing the same archive must report 0 added, 4 conflicts (idempotent retry).
		again, err := reopened.RestoreProfile(ctx, site, p, true, "")
		if err != nil || again.Added != 0 || again.Conflicts != 4 {
			t.Fatalf("expected idempotent re-preview after crash, got %+v %v", again, err)
		}
		// Stale commit token from before crash must be rejected.
		if _, err = reopened.RestoreProfile(ctx, site, p, true, plan.Token); !errors.Is(err, ErrRevision) {
			t.Fatalf("expected stale token rejection after crash, got %v", err)
		}
		// Atomic undo must still succeed cleanly after restart.
		if err = reopened.UndoProfile(ctx, site.ID); err != nil {
			t.Fatalf("undo after crash recovery failed: %v", err)
		}
		afterUndo, err := reopened.ExportProfile(ctx, site)
		if err != nil || len(afterUndo.Entries) != 0 {
			t.Fatalf("expected 0 entries after post-crash undo, got %d (%v)", len(afterUndo.Entries), err)
		}
	}

	t.Run("uncheckpointed_wal_without_shm", func(t *testing.T) {
		verifyRecovered(t, nil)
	})
	t.Run("torn_uncommitted_wal_tail", func(t *testing.T) {
		verifyRecovered(t, []byte("partial-torn-wal-frame-bytes-after-commit"))
	})
}
