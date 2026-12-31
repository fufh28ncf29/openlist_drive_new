//go:build windows && amd64 && !openlist_embedded

package runtime_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"golang.org/x/sys/windows"
)

func TestWindowsCloudDrive(t *testing.T) {
	remote := t.TempDir()
	if err := os.Mkdir(filepath.Join(remote, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	content := strings.Repeat("cloud", 4096)
	mustWrite(t, remote, "docs/test.txt", content)
	f := fixtureAt(t, remote)
	first := func(dir string) store.File {
		var page struct{ Items []store.File }
		f.call("GET", "/files?siteId="+f.site+"&path="+dir, "", 200, &page)
		if len(page.Items) != 1 {
			t.Fatal("unexpected listing", len(page.Items))
		}
		return page.Items[0]
	}
	type view struct {
		State, RootID, Rev string
		OnDiskBytes        int64
	}
	status := func(file store.File) view {
		var v view
		f.call("GET", "/cloud-files?siteId="+f.site+"&fileId="+file.ID, "", 200, &v)
		return v
	}
	body := func(file store.File, action string) string {
		return fmt.Sprintf(`{"fileId":%q,"rev":%q,"action":%q,"confirm":true}`, file.ID, file.Rev, action)
	}
	folder := first("/")
	f.run("/cloud-files", body(folder, "register"))
	file := first("/docs")
	v := status(file)
	if v.State != "online" || len(v.RootID) != 64 || v.OnDiskBytes != 0 {
		t.Fatal("initial state", v)
	}
	dir := filepath.Join(f.home, "CloudFiles", v.RootID)
	t.Cleanup(func() {
		_ = f.app.Stop()
		name, _ := windows.UTF16PtrFromString(dir)
		windows.NewLazySystemDLL("cldapi.dll").NewProc("CfUnregisterSyncRoot").Call(uintptr(unsafe.Pointer(name)))
	})
	f.run("/cloud-files", body(file, "pin"))
	if v = status(file); v.State != "pinned" || v.OnDiskBytes == 0 {
		t.Fatal("pinned", v)
	}
	mustRead(t, dir, file.Name, content)
	// A separate Win32 handle changes only the pin attribute. The actual
	// runtime must notice the intent and show zero occupied bytes via HTTP.
	name, _ := windows.UTF16PtrFromString(filepath.Join(dir, file.Name))
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	code, _, _ := windows.NewLazySystemDLL("cldapi.dll").NewProc("CfSetPinState").Call(uintptr(h), 2, 0, 0)
	windows.CloseHandle(h)
	if int32(code) < 0 {
		t.Fatal("external unpin failed")
	}
	for i := 0; i < 100; i++ {
		if v = status(file); v.State == "online" && v.OnDiskBytes == 0 {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if v.State != "online" || v.OnDiskBytes != 0 {
		t.Fatal("shell release not reconciled", v)
	}
	f.run("/cloud-files", body(file, "pin"))
	f.run("/cloud-files", body(file, "release"))
	f.restart()
	if v = status(file); v.State != "online" || v.OnDiskBytes != 0 {
		t.Fatal("after restart", v)
	}
	mustRead(t, dir, file.Name, content)
	mustWrite(t, dir, file.Name, "external edit")
	if v = status(file); v.State != "dirty" {
		t.Fatal("edits were not detected", v)
	}
	var attempt jobs.Job
	f.call("POST", "/cloud-files", body(file, "release"), 202, &attempt)
	for i := 0; i < 100; i++ {
		f.call("GET", "/jobs/"+attempt.ID, "", 200, &attempt)
		if attempt.State == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if attempt.State != "failed" || attempt.Problem == nil || attempt.Problem.Code != "cloud_dirty" {
		t.Fatal("dirty release must fail", attempt.State, attempt.Problem)
	}
	mustRead(t, dir, file.Name, "external edit")
	copyJob := f.run("/cloud-files", body(file, "copy"))
	mustRead(t, remote, "docs/test (本地编辑-"+copyJob.ID+").txt", "external edit")
	mustRead(t, remote, "docs/test.txt", content)
	var other store.File
	f.call("POST", "/directories", fmt.Sprintf(`{"siteId":%q,"path":"/second"}`, f.site), 201, &other)
	mustWrite(t, remote, "second/test.txt", content)
	f.run("/cloud-files", body(other, "register"))
	second := status(other)
	if second.RootID == v.RootID || len(second.RootID) != 64 || second.State != "connected" {
		t.Fatal("second root", second)
	}
	t.Cleanup(func() {
		_ = f.app.Stop()
		name, _ := windows.UTF16PtrFromString(filepath.Join(f.home, "CloudFiles", second.RootID))
		windows.NewLazySystemDLL("cldapi.dll").NewProc("CfUnregisterSyncRoot").Call(uintptr(unsafe.Pointer(name)))
	})
	var roots []view
	f.call("GET", "/cloud-files?siteId="+f.site, "", 200, &roots)
	if len(roots) != 2 {
		t.Fatal("missing roots")
	}
	// Refreshing the parent after the copy may have revised the folder.
	folder.Rev = status(folder).Rev
	stale := folder
	stale.Rev = "outdated"
	f.call("POST", "/cloud-files", body(stale, "pause"), 409, nil)
	f.run("/cloud-files", body(folder, "pause"))
	f.restart()
	if status(folder).State != "paused" || status(other).State != "connected" {
		t.Fatal("roots did not restore independently")
	}
	// A live remote version change must protect the previously cached file.
	sibling := first("/second")
	f.run("/cloud-files", body(sibling, "pin"))
	mustWrite(t, remote, "second/test.txt", "new remote version")
	var release jobs.Job
	f.call("POST", "/cloud-files", body(sibling, "release"), 202, &release)
	for i := 0; i < 150; i++ {
		f.call("GET", "/jobs/"+release.ID, "", 200, &release)
		if release.State == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if release.State != "failed" || release.Problem == nil || release.Problem.Code != "cloud_conflict" || status(sibling).State != "pinned" {
		t.Fatal("changed remote version did not block release", release.State, release.Problem)
	}
	// A refresh must neither replace the existing file nor report the
	// whole directory as current if the matching cloud version changed.
	other.Rev = status(other).Rev
	var refresh jobs.Job
	f.call("POST", "/cloud-files", body(other, "register"), 202, &refresh)
	for i := 0; i < 150; i++ {
		f.call("GET", "/jobs/"+refresh.ID, "", 200, &refresh)
		if refresh.State == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if refresh.State != "failed" || status(other).State != "incomplete" {
		t.Fatal("refresh hid a conflict", refresh.State, status(other))
	}
	mustRead(t, filepath.Join(f.home, "CloudFiles", second.RootID), "test.txt", content)
}
