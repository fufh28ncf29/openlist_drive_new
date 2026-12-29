//go:build !openlist_embedded

package runtime_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	syncer "github.com/fufh28ncf29/openlist_drive_new/backend/internal/sync"
)

func TestSyncPreviewConflictAndDeletion(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	mustWrite(t, f.local, "a.txt", "first")
	mustWrite(t, f.remote, "b.txt", "second")
	mustWrite(t, f.local, "skip.tmp", "excluded")
	var rule syncer.Rule
	input := fmt.Sprintf(`{"name":"both","local":{"rootId":"r","relative":"."},"remote":{"siteId":%q,"path":"/"},"direction":"both","ignore":["*.tmp"],"deletePolicy":"trash","conflict":"ask","intervalSec":0,"enabled":true}`, f.site)
	f.call("POST", "/sync/rules", input, 201, &rule)
	runs := "/sync/rules/" + rule.ID + "/runs"
	job := f.run(runs, `{"dryRun":true}`)
	var preview struct{ Items []jobs.Result }
	f.call("GET", "/jobs/"+job.ID+"/results", "", 200, &preview)
	if len(preview.Items) != 2 {
		t.Fatalf("missing preview: %v", preview.Items)
	}
	if _, err := os.Stat(filepath.Join(f.remote, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote remote")
	}
	f.run(runs, `{"dryRun":false}`)
	mustRead(t, f.remote, "a.txt", "first")
	mustRead(t, f.local, "b.txt", "second")
	if _, err := os.Stat(filepath.Join(f.remote, "skip.tmp")); !os.IsNotExist(err) {
		t.Fatal("ignore failed")
	}
	f.restart()
	mustWrite(t, f.local, "a.txt", "local revision")
	mustWrite(t, f.remote, "a.txt", "remote revision")
	f.run(runs, `{"dryRun":false}`)
	var conflicts struct{ Items []syncer.Conflict }
	f.call("GET", "/sync/conflicts?ruleId="+rule.ID, "", 200, &conflicts)
	if len(conflicts.Items) != 1 {
		t.Fatalf("expected one conflict, got %v", conflicts)
	}
	c := conflicts.Items[0]
	endpoint := "/sync/conflicts/" + c.ID + "/resolve"
	f.call("POST", endpoint, `{"choice":"local","rev":"old"}`, 412, nil)
	f.run(endpoint, fmt.Sprintf(`{"choice":"keepBoth","rev":%q}`, c.Rev))
	mustRead(t, f.local, "a.txt", "remote revision")
	copies, _ := filepath.Glob(filepath.Join(f.local, "*.conflict-*"))
	if len(copies) != 1 {
		t.Fatal("lost conflict copy")
	}
	mustRead(t, f.local, filepath.Base(copies[0]), "local revision")
	mustRead(t, f.remote, filepath.Base(copies[0]), "local revision")
	if err := os.Remove(filepath.Join(f.remote, "b.txt")); err != nil {
		t.Fatal(err)
	}
	f.run(runs, `{"dryRun":false}`)
	trash, _ := filepath.Glob(filepath.Join(f.local, ".drive-trash", "*", "b.txt"))
	if len(trash) != 1 {
		t.Fatal("missing recoverable copy")
	}
	mustRead(t, filepath.Dir(trash[0]), "b.txt", "second")
	f.call("GET", "/sync/conflicts", "", 200, &conflicts)
	if len(conflicts.Items) != 0 {
		t.Fatal("conflict remained")
	}
}
func TestScheduledUpload(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	mustWrite(t, f.local, "scheduled.txt", "on timer")
	input := fmt.Sprintf(`{"name":"timer","local":{"rootId":"r","relative":"."},"remote":{"siteId":%q,"path":"/"},"direction":"upload","ignore":[],"deletePolicy":"never","conflict":"ask","intervalSec":1,"enabled":true}`, f.site)
	f.call("POST", "/sync/rules", input, 201, nil)
	for i := 0; i < 80; i++ {
		if data, err := os.ReadFile(filepath.Join(f.remote, "scheduled.txt")); err == nil && string(data) == "on timer" {
			return
		}
		time.Sleep(75 * time.Millisecond)
	}
	t.Fatal("enabled rule never ran")
}
func TestTwoDeviceReplication(t *testing.T) {
	cloud := t.TempDir()
	if err := os.Mkdir(filepath.Join(cloud, "meta"), 0700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, cloud, "book.txt", "favorite")
	a, b := fixtureAt(t, cloud), fixtureAt(t, cloud)
	config := func(f *fixture, id string) string {
		input := fmt.Sprintf(`{"enabled":true,"deviceId":%q,"root":{"siteId":%q,"path":"/meta"},"scopes":["preferences","favorites","progress","tags"]}`, id, f.site)
		f.call("PUT", "/sync/metadata", input, 200, nil)
		var list struct{ Items []store.File }
		f.call("GET", "/files?siteId="+f.site+"&path=/", "", 200, &list)
		for _, item := range list.Items {
			if item.Name == "book.txt" {
				return item.ID
			}
		}
		t.Fatal("no book")
		return ""
	}
	fileA := config(a, "alpha")
	fileB := config(b, "beta")
	var prefs store.Settings
	a.call("GET", "/settings", "", 200, &prefs)
	change := req(a.app.Info, "PATCH", "/settings", `{"parallel":11,"defaultSiteId":"local-only"}`)
	change.Header.Set("If-Match", strconv.Quote(prefs.Rev))
	check(t, change, 200)
	a.call("PUT", "/favorites/"+fileA, "", 200, nil)
	for path, body := range map[string]string{"progress": `{"positionMs":4200,"completed":false}`, "tags": `{"values":["example"]}`} {
		update := req(a.app.Info, "PUT", "/media/"+fileA+"/"+path, body)
		update.Header.Set("If-None-Match", "*")
		check(t, update, 200)
	}
	replicate := func(f *fixture) { f.run("/sync/metadata/runs", "") }
	replicate(a)
	replicate(b)
	replicate(b)
	b.call("GET", "/settings", "", 200, &prefs)
	if prefs.Parallel != 11 || prefs.DefaultSiteID != nil || prefs.Rev != "2" {
		t.Fatalf("duplicate or leaked preferences: %+v", prefs)
	}
	var peers []store.Peer
	b.call("GET", "/sync/peers", "", 200, &peers)
	if len(peers) != 1 || peers[0].Through != "4" {
		t.Fatalf("bad peer cursor: %+v", peers)
	}
	var progress struct {
		Position int `json:"positionMs"`
	}
	var detail struct {
		Tags struct{ Values []string }
	}
	b.call("GET", "/media/"+fileB+"/progress", "", 200, &progress)
	b.call("GET", "/media/"+fileB, "", 200, &detail)
	if progress.Position != 4200 || len(detail.Tags.Values) != 1 || detail.Tags.Values[0] != "example" {
		t.Fatal("metadata not visible", progress, detail)
	}
	var item store.File
	b.call("GET", "/files/"+fileB, "", 200, &item)
	if !item.Favorite {
		t.Fatal("favorite not replicated")
	}
	b.call("DELETE", "/favorites/"+fileB, "", 200, nil)
	replicate(b)
	replicate(a)
	a.call("GET", "/files/"+fileA, "", 200, &item)
	if item.Favorite {
		t.Fatal("tombstone not applied")
	}
	objects, err := os.ReadDir(filepath.Join(cloud, "meta"))
	if err != nil || len(objects) != 5 {
		t.Fatal("echo or missing delta", err, len(objects))
	}
}
