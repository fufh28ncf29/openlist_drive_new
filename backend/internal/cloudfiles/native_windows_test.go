//go:build windows && amd64

package cloudfiles

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestSDKLayout(t *testing.T) {
	if unsafe.Sizeof(registration{}) != 72 || unsafe.Sizeof(placeholder{}) != 88 ||
		unsafe.Offsetof(standard{}.Identity) != 60 || unsafe.Offsetof(rootStandard{}.Identity) != 1056 ||
		unsafe.Sizeof(callbackInfo{}) != 152 || unsafe.Offsetof(callbackInfo{}.Transfer) != 112 ||
		unsafe.Offsetof(callbackParameters{}.Offset) != 16 || unsafe.Sizeof(operation{}) != 48 || unsafe.Sizeof(transferData{}) != 40 {
		t.Fatal("Windows SDK layout changed")
	}
}

func TestCloudFilterRoundTrip(t *testing.T) {
	if !Available() {
		t.Skip("CldApi unavailable")
	}
	dir := filepath.Join(t.TempDir(), "cloud")
	content := bytes.Repeat([]byte("drive"), 4096)
	size := int64(len(content))
	fetch := func(ctx context.Context, identity string, start, length int64) (io.ReadCloser, error) {
		if identity != "one" || start < 0 || length > size-start {
			return nil, ErrConflict
		}
		return io.NopCloser(bytes.NewReader(content[start : start+length])), nil
	}
	root, err := Connect(dir, "roundtrip", true, fetch)
	if err != nil {
		if os.Getenv("DRIVE_REQUIRE_CFAPI") == "1" {
			t.Fatal("register", err)
		}
		t.Skipf("Cloud Filter registration unavailable on this host: %v", err)
	}
	name, _ := windows.UTF16PtrFromString(dir)
	defer cld.NewProc("CfUnregisterSyncRoot").Call(uintptr(unsafe.Pointer(name)))
	defer func() {
		if root != nil {
			root.Close()
		}
	}()
	const rel = "docs/test.txt"
	if err = root.Create(rel, "one", size); err != nil {
		t.Fatal("placeholder", err)
	}
	if _, err := root.Inspect(rel, "unrelated"); err == nil {
		t.Fatal("foreign identity accepted")
	}
	if err = root.Change(rel, "one", "pin", size); err != nil {
		t.Fatal("pin", err)
	}
	full := filepath.Join(dir, rel)
	if data, err := os.ReadFile(full); err != nil || !bytes.Equal(data, content) {
		t.Fatal("hydrate", err)
	}
	if err = root.Change(rel, "one", "release", size); err != nil {
		t.Fatal("release", err)
	}
	if err = root.Change(rel, "one", "pin", size); err != nil {
		t.Fatal("repin", err)
	}
	// A different handle simulates Explorer changing only the pin state.
	result := make(chan error, 1)
	watched := root
	if err := root.Watch(func(_ context.Context, name, action string) {
		if name == rel && action == "release" {
			select {
			case result <- watched.Change(name, "one", "shell."+action, size):
			default:
			}
		}
	}); err != nil {
		t.Fatal("start watcher", err)
	}
	p, _ := windows.UTF16PtrFromString(full)
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = hr(setPin, uintptr(h), 2, 0, 0)
	windows.CloseHandle(h)
	if err != nil {
		t.Fatal("external unpin", err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal("external release", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no external pin change received")
	}
	root.Close()
	root = nil
	reopened, err := Connect(dir, "roundtrip", false, fetch)
	if err != nil {
		t.Fatal("reconnect", err)
	}
	root = reopened
	info, err := root.Inspect(rel, "one")
	if err != nil || info.State(size) != "online" {
		t.Fatal("released file not online-only after reconnect", info, err)
	}
	if data, err := os.ReadFile(full); err != nil || !bytes.Equal(data, content) {
		t.Fatal("on-demand read", err)
	}
	if err = os.WriteFile(full, []byte("local edits"), 0600); err != nil {
		t.Fatal(err)
	}
	edited, length, err := root.OpenEdits(rel, "one")
	if err != nil {
		t.Fatal("edit open", err)
	}
	read, err := io.ReadAll(edited)
	edited.Close()
	if err != nil || int64(len(read)) != length || string(read) != "local edits" {
		t.Fatal("edit read", length, err)
	}
	if root.Change(rel, "one", "release", size) == nil {
		t.Fatal("released dirty file")
	}
	if data, err := os.ReadFile(full); err != nil || string(data) != "local edits" {
		t.Fatal("changed local file", err)
	}
}
