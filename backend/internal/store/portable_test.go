//go:build !openlist_embedded

package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func pairStore(t *testing.T, id string) (*Store, ReplicaConfig) {
	t.Helper()
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "drive.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	site, err := s.SaveSite(ctx, Site{ID: id, Name: "demo", Base: "https://demo.invalid"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Publish(ctx, site, "/", "", "1", []File{{ID: id + "1", Path: "/x", Name: "x", Kind: "audio"}}); err != nil {
		t.Fatal(err)
	}
	cfg := ReplicaConfig{Space: "pair", Public: Replica{ReplicaInput: ReplicaInput{Enabled: true, Device: id, Root: ReplicaPath{Site: id, Path: "/meta"}, Scopes: []string{"tags", "progress", "watched", "highlights", "playlists"}}}}
	if err = s.Batch(ctx, Change{"replica", "config", cfg}); err != nil {
		t.Fatal(err)
	}
	return s, cfg
}

func TestPortableReplay(t *testing.T) {
	ctx := context.Background()
	a, _ := pairStore(t, "a")
	b, cfg := pairStore(t, "b")
	if err := a.Batch(ctx,
		Change{"media:tags", "a1", json.RawMessage(`{"values":["test"]}`)},
		Change{"media:progress", "a1", json.RawMessage(`{"positionMs":12000,"completed":false}`)},
		Change{"data:a:cinema:watched", "a1", json.RawMessage(`{"watched":true}`)},
		Change{"data:a:marks:a1", "note", json.RawMessage(`{"start":0,"end":4,"page":1}`)},
		Change{"data:a:playlists", "a~mix", json.RawMessage(`{"trackIds":["a1"],"name":"mix"}`)},
	); err != nil {
		t.Fatal(err)
	}
	ds, err := All[Delta](ctx, a, "out:pair")
	if err != nil || len(ds) != 5 {
		t.Fatal(err, len(ds))
	}
	if _, err = b.Replay(ctx, cfg, ds[1]); !errors.Is(err, ErrRevision) {
		t.Fatal("accepted gap")
	}
	bad := ds[0]
	bad.Key = "/unindexed"
	if _, err = b.Replay(ctx, cfg, bad); !errors.Is(err, ErrRevision) {
		t.Fatal("accepted missing reference")
	}
	for _, d := range ds {
		for _, want := range []bool{true, false} {
			if changed, err := b.Replay(ctx, cfg, d); err != nil || changed != want {
				t.Fatal(d.Scope, changed, err)
			}
		}
	}
	for bucket, key := range map[string]string{"media:tags": "b1", "media:progress": "b1", "data:b:cinema:watched": "b1", "data:b:marks:b1": "note", "data:b:playlists": "b~mix"} {
		var v struct {
			Rev    string   `json:"rev"`
			Tracks []string `json:"trackIds"`
		}
		if err := b.Load(ctx, bucket, key, &v); err != nil || v.Rev != "1" || key == "b~mix" && (len(v.Tracks) != 1 || v.Tracks[0] != "b1") {
			t.Fatal(bucket, v, err)
		}
	}
	if echo, err := All[Delta](ctx, b, "out:pair"); err != nil || len(echo) != 0 {
		t.Fatal("unexpected echo", err)
	}
	if err = a.Batch(ctx, Change{"data:a:playlists", "a~mix", nil}); err != nil {
		t.Fatal(err)
	}
	ds, err = All[Delta](ctx, a, "out:pair")
	if err != nil || len(ds) != 6 || !ds[5].Deleted {
		t.Fatal("missing tombstone", err)
	}
	if _, err = b.Replay(ctx, cfg, ds[5]); err != nil {
		t.Fatal(err)
	}
	if lists, err := All[json.RawMessage](ctx, b, "data:b:playlists"); err != nil || len(lists) != 0 {
		t.Fatal("delete lost", err)
	}
}
