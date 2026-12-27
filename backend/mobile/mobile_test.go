//go:build !openlist_embedded

package mobile_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"testing"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
	"github.com/fufh28ncf29/openlist_drive_new/backend/mobile"
)

var (
	_ func(string) (string, error) = mobile.Start
	_ func()                       = mobile.Suspend
	_ func()                       = mobile.Resume
	_ func() error                 = mobile.Stop
)

func TestExportsAndLifecycle(t *testing.T) {
	src, err := parser.ParseFile(token.NewFileSet(), "mobile.go", nil, parser.AllErrors)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{"Start": true, "Suspend": true, "Resume": true, "Stop": true}
	for _, d := range src.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.IsExported() {
			if !names[f.Name.Name] {
				t.Fatalf("unexpected export %s", f.Name.Name)
			}
			delete(names, f.Name.Name)
		}
	}
	if len(names) > 0 {
		t.Fatal(names)
	}
	dir := t.TempDir()
	raw, err := mobile.Start(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer mobile.Stop()
	var b runtime.Bootstrap
	if json.Unmarshal([]byte(raw), &b) != nil {
		t.Fatal("bad bootstrap")
	}
	if _, err := mobile.Start(dir); err == nil {
		t.Fatal("second start")
	}
	get := func(want int) {
		q, _ := http.NewRequest("GET", b.BaseURL+"/settings", nil)
		q.Header.Set("Authorization", "Bearer "+b.Token)
		res, err := (&http.Client{Timeout: 3 * time.Second}).Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatal(res.StatusCode)
		}
	}
	get(200)
	mobile.Suspend()
	get(503)
	mobile.Resume()
	get(200)
	if err := mobile.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := mobile.Start(dir); err != nil {
		t.Fatal(err)
	}
}
