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

func TestRangeResponse(t *testing.T) {
	for _, span := range []string{"bytes=2-4", "bytes=2-", "bytes=-3", "bytes=2-10"} {
		if !matchesRange(span, "bytes 2-4/5", 3) {
			t.Fatal(span)
		}
	}
	if matchesRange("bytes=2-4", "bytes 0-2/5", 3) || matchesRange("bytes=2-4", "bytes 2-4/5", 5) {
		t.Fatal("accepted wrong offset or length")
	}
}
