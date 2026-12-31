//go:build (!windows || !amd64) && !openlist_embedded

package runtime_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloudFilesUnavailable(t *testing.T) {
	f := fixtureAt(t, t.TempDir())
	f.call("GET", "/cloud-files?siteId="+f.site, "", 422, nil)
	f.call("POST", "/cloud-files", `{"fileId":"id","rev":"1","action":"register","confirm":true}`, 422, nil)
	if _, err := os.Stat(filepath.Join(f.home, "CloudFiles")); !os.IsNotExist(err) {
		t.Fatal("unsupported platform created a root")
	}
}
