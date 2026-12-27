//go:build openlist_real && openlist_embedded

package runtime_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	rt "github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
)

func TestLinkedCore(t *testing.T) {
	dir := t.TempDir()
	r, err := rt.Start(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	for until := time.Now().Add(60 * time.Second); time.Now().Before(until) && r.Health().State == "starting"; {
		time.Sleep(100 * time.Millisecond)
	}
	if r.Health().State != "ready" {
		t.Fatal(r.Health())
	}
	q, _ := http.NewRequest("GET", r.Info.BaseURL+"/sites/local/me", nil)
	q.Header.Set("Authorization", "Bearer "+r.Info.Token)
	resp, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result struct{ Data struct{ Username string } }
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&result) != nil || result.Data.Username == "" {
		t.Fatalf("account check failed: %d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dir, "OpenList", "data.db")); err != nil {
		t.Fatal(err)
	}
}
