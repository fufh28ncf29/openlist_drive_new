//go:build openlist_real && openlist_embedded

package runtime_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	// Exercise both APIs through the actual Local driver, including a seek.
	const folder = "/本机文件"
	if err := os.WriteFile(filepath.Join(dir, "OpenList", "Files", "sample.mp4"), []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	read := func(path, span string, status int) []byte {
		t.Helper()
		rq, _ := http.NewRequest("GET", r.Info.BaseURL+path, nil)
		rq.Header.Set("Authorization", "Bearer "+r.Info.Token)
		if span != "" {
			rq.Header.Set("Range", span)
		}
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("%s returned %d: %v", path, res.StatusCode, err)
		}
		return data
	}
	if !strings.Contains(string(read("/files?siteId=local&path=/", "", 200)), folder) {
		t.Fatal("missing managed storage")
	}
	var page struct {
		Data struct{ Items []struct{ ID, Name string } }
	}
	if err := json.Unmarshal(read("/files?siteId=local&path="+folder, "", 200), &page); err != nil || len(page.Data.Items) != 1 || page.Data.Items[0].Name != "sample.mp4" {
		t.Fatal("private file missing", err)
	}
	if string(read("/files/"+page.Data.Items[0].ID+"/content", "bytes=3-6", 206)) != "3456" {
		t.Fatal("invalid range data")
	}
	if _, err := os.Stat(filepath.Join(dir, "OpenList", "data.db")); err != nil {
		t.Fatal(err)
	}
}
