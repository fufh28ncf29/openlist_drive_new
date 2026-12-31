package cloudfiles

import (
	"errors"
	"testing"
)

func TestReleaseRequiresActualEviction(t *testing.T) {
	for _, tc := range []struct {
		before, after Info
		want          error
	}{
		{Info{InSync: true, Pinned: true, OnDisk: 10}, Info{InSync: true}, nil},
		{Info{InSync: true, OnDisk: 10}, Info{InSync: true, OnDisk: 10}, ErrUnconfirmed},
		{Info{InSync: true, OnDisk: 10, Modified: 1}, Info{}, ErrDirty},
		{Info{OnDisk: 10}, Info{}, ErrDirty},
		{Info{InSync: true, OnDisk: 4}, Info{InSync: true, Pinned: true}, ErrUnconfirmed},
		{Info{InSync: true}, Info{InSync: true}, nil},
	} {
		reads, pins, writes := 0, 0, 0
		err := change("release", 10, func() (Info, error) {
			reads++
			if reads == 1 {
				return tc.before, nil
			}
			return tc.after, nil
		}, func(bool) error { pins++; return nil }, func() error { writes++; return nil })
		if !errors.Is(err, tc.want) || tc.before.Dirty() && (pins != 0 || writes != 0) || !tc.before.Dirty() && reads != 2 || tc.before.OnDisk == 0 && writes != 0 {
			t.Fatal(tc, err, reads, pins, writes)
		}
	}
}

func TestWindowsPaths(t *testing.T) {
	for _, p := range []string{"../a", "a/b.", "/a", "x:y", "aux.txt", `a\b`, "a/NUL", "Lpt1.zip", "x/./y", "x/y "} {
		if validRelative(p) {
			t.Fatal(p)
		}
	}
	if !validRelative("文档/工作笔记.txt") {
		t.Fatal("valid name")
	}
}
