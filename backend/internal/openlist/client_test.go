package openlist

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBoundary(t *testing.T) {
	for _, s := range []string{"file:///etc", "http://remote.invalid", "https://x:y@example.org", "https://x/?password=abc"} {
		if _, err := Base(s); err == nil {
			t.Fatal("invalid endpoint accepted")
		}
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("followed redirect") }))
	defer redirect.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, redirect.URL, 302) }))
	defer source.Close()
	if _, err := (Client{Base: source.URL, Token: "test"}).Me(context.Background()); !errors.Is(err, ErrUpstream) {
		t.Fatal(err)
	}
}
