package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateWorkspace(t *testing.T) {
	dir := t.TempDir()
	c, err := load(dir)
	if err != nil || len(c.Roots) != 0 {
		t.Fatal("workspace must be opt-in")
	}
	if err = os.WriteFile(filepath.Join(dir, "runtime.json"), []byte(`{"privateWorkspace":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err = load(dir)
	ws := filepath.Join(dir, "workspace")
	if err != nil || len(c.Roots) != 1 || c.RootPaths[c.Roots[0].ID] != ws {
		t.Fatal(err, c)
	}
	if err = os.Remove(ws); err != nil {
		t.Fatal(err)
	}
	if os.Symlink(t.TempDir(), ws) == nil {
		if _, err = load(dir); err == nil {
			t.Fatal("accepted symlink root")
		}
	}
}
