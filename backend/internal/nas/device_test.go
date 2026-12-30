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
	s := Service{ID: "net", Kind: "tailscale", Endpoints: []Endpoint{{"backup", "lan", two.URL, 9}, {"primary", "lan", one.URL, 1}}}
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
		v := Input{Name: "test", Services: []Service{{ID: "s", Kind: "openlist", Endpoints: []Endpoint{{"e", "wan", url, 1}}}}, Mappings: []Mapping{}}
		if v.Valid(nil, "") {
			t.Error("accepted invalid URL")
		}
	}
}

func TestInitialMultiEndpointFallbackAndLANInsecureTLS(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(502)
	}))
	defer dead.Close()
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true}`)
	}))
	defer tlsSrv.Close()

	// Without InsecureTLS, self-signed HTTPS fails; with InsecureTLS on LAN/loopback,
	// initial probe falls back from dead endpoint 0 to working endpoint 1.
	svc := Service{
		ID:          "dsm-qc",
		Kind:        "dsm",
		InsecureTLS: true,
		Endpoints: []Endpoint{
			{ID: "lan-dead", Kind: "lan", URL: dead.URL, Priority: 0},
			{ID: "lan-tls", Kind: "lan", URL: tlsSrv.URL, Priority: 1},
		},
	}
	var m Manager
	r := m.Probe(context.Background(), svc)
	if !r.Online || r.Endpoint == nil || *r.Endpoint != "lan-tls" {
		t.Fatalf("expected fallback to lan-tls, got %+v", r)
	}
	// WAN endpoints must NEVER allow insecure TLS.
	if allowInsecureTLS(Endpoint{ID: "w", Kind: "wan", URL: "https://example.com"}, true) {
		t.Fatal("WAN endpoint must never allow insecure TLS")
	}
}
