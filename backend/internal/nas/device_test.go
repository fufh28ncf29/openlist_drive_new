package nas

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestRouteIdentity(t *testing.T) {
	var offline, match atomic.Bool
	up := func(primary bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !primary && r.Header.Get("Authorization") != "" {
				t.Error("secret sent during probe")
			}
			if primary && offline.Load() {
				w.WriteHeader(502)
				return
			}
			id := "home"
			if !primary && !match.Load() {
				id = "other"
			}
			fmt.Fprintf(w, `{"Self":{"ID":%q}}`, id)
		}))
	}
	one, two := up(true), up(false)
	defer one.Close()
	defer two.Close()
	s := Service{"net", "tailscale", []Endpoint{{"backup", "lan", two.URL, 9}, {"primary", "lan", one.URL, 1}}}
	var m Manager
	ctx := context.Background()
	if r := m.Probe(ctx, s); !r.Online || *r.Endpoint != "primary" {
		t.Fatal(r)
	}
	offline.Store(true)
	if r := m.Probe(ctx, s); r.Online || r.Retry == nil {
		t.Fatal("identity mismatch", r)
	}
	match.Store(true)
	if r := m.Probe(ctx, s); !r.Online || *r.Endpoint != "backup" {
		t.Fatal(r)
	}
}
func TestInvalidEndpoints(t *testing.T) {
	for _, url := range []string{"http://example.org", "https://x:y@example.org", "https://example.org?token=1", "https://example.org/../api", "file:///tmp"} {
		v := Input{Name: "test", Services: []Service{{"s", "openlist", []Endpoint{{"e", "wan", url, 1}}}}, Mappings: []Mapping{}}
		if v.Valid(nil, "") {
			t.Error("accepted invalid URL")
		}
	}
}
