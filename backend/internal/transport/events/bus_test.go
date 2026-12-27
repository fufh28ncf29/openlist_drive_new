package events

import (
	"testing"
	"time"
)

func TestTicketExpiryAndOrigin(t *testing.T) {
	b := New("one")
	defer b.Close()
	a, _ := b.Issue("app://host")
	if b.consume(a.Ticket, "") || !b.consume(a.Ticket, "app://host") || b.consume(a.Ticket, "app://host") {
		t.Fatal("ticket binding or single use")
	}
	b.tickets["expired"] = grant{"", time.Now().Add(-time.Second)}
	if b.consume("expired", "") {
		t.Fatal("expired ticket accepted")
	}
}

func TestResetAndBackpressure(t *testing.T) {
	b := New("one")
	defer b.Close()
	s, _, _, _ := b.subscribe("one", nil)
	for i := 0; i <= capacity; i++ {
		if err := b.Publish("test", "", i); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-s.overflow:
	default:
		t.Fatal("overflow not signalled")
	}
	for _, tc := range []struct {
		instance string
		after    uint64
		reason   string
	}{
		{"old", 0, "restart"}, {"one", 0, "expired"}, {"one", capacity + 2, "gap"},
	} {
		if _, _, _, reason := b.subscribe(tc.instance, &tc.after); reason != tc.reason {
			t.Fatal(reason)
		}
	}
	n := uint64(capacity)
	_, replay, _, reason := b.subscribe("one", &n)
	if reason != "" || len(replay) != 1 || replay[0].Seq != "4097" {
		t.Fatal("bad replay")
	}
}
