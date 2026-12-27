//go:build !openlist_embedded

package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
)

func TestBootstrapAndParentEOF(t *testing.T) {
	in, writer := io.Pipe()
	out, reply := io.Pipe()
	defer writer.Close()
	defer out.Close()
	done := make(chan error, 1)
	dir := t.TempDir()
	go func() { defer reply.Close(); done <- run(dir, in, reply) }()
	var b runtime.Bootstrap
	if err := json.NewDecoder(out).Decode(&b); err != nil {
		t.Fatal(err)
	}
	if b.Token == "" || b.InstanceID == "" || b.APIVersion != "v1" || !strings.HasPrefix(b.WSURL, "ws://127.0.0.1:") {
		t.Fatal("bad bootstrap")
	}
	writer.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("no exit on EOF")
	}
}
