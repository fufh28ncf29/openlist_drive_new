package events

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"
)

const (
	retention = 10 * time.Minute
	capacity  = 4096
)

func ID() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

type Ticket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type grant struct {
	origin   string
	deadline time.Time
}

type event struct {
	Type     string          `json:"type"`
	Instance string          `json:"instanceId"`
	Seq      string          `json:"seq"`
	At       time.Time       `json:"at"`
	Request  string          `json:"requestId,omitempty"`
	Data     json.RawMessage `json:"data"`
}

type subscriber struct {
	live     chan event
	overflow chan struct{}
}

type Bus struct {
	instance string
	mu       sync.Mutex
	tickets  map[string]grant
	seq      uint64
	history  []event
	subs     map[*subscriber]bool
	done     chan struct{}
	wg       sync.WaitGroup
	closed   bool
}

func New(instance string) *Bus {
	return &Bus{instance: instance, tickets: make(map[string]grant), subs: make(map[*subscriber]bool), done: make(chan struct{})}
}

func (b *Bus) Issue(origin string) (Ticket, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now().UTC()
	for id, g := range b.tickets {
		if !now.Before(g.deadline) {
			delete(b.tickets, id)
		}
	}
	if b.closed || len(b.tickets) >= 2048 {
		return Ticket{}, errors.New("unavailable")
	}
	t := Ticket{ID(), now.Add(30 * time.Second)}
	b.tickets[t.Ticket] = grant{origin, t.ExpiresAt}
	return t, nil
}

func (b *Bus) consume(token, origin string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	g, ok := b.tickets[token]
	if !ok || origin != g.origin || !time.Now().Before(g.deadline) {
		return false
	}
	delete(b.tickets, token)
	return true
}

func (b *Bus) Head() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strconv.FormatUint(b.seq, 10)
}

func (b *Bus) prune(now time.Time) {
	for len(b.history) > 0 && (len(b.history) > capacity || now.Sub(b.history[0].At) >= retention) {
		b.history[0] = event{}
		b.history = b.history[1:]
	}
}

func (b *Bus) Publish(kind, requestID string, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errors.New("bus stopped")
	}
	b.seq++
	e := event{kind, b.instance, strconv.FormatUint(b.seq, 10), time.Now().UTC(), requestID, payload}
	b.history = append(b.history, e)
	b.prune(e.At)
	for s := range b.subs {
		select {
		case s.live <- e:
		default:
			delete(b.subs, s)
			close(s.overflow)
		}
	}
	return nil
}

// Capture the replay and subscribe to live events under one lock.
func (b *Bus) subscribe(instance string, after *uint64) (*subscriber, []event, string, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune(time.Now())
	head := strconv.FormatUint(b.seq, 10)
	if instance != b.instance {
		return nil, nil, head, "restart"
	}
	var replay []event
	if after != nil {
		if *after > b.seq {
			return nil, nil, head, "gap"
		}
		n := b.seq - *after
		if n > uint64(len(b.history)) {
			return nil, nil, head, "expired"
		}
		replay = append(replay, b.history[len(b.history)-int(n):]...)
	}
	s := &subscriber{make(chan event, 256), make(chan struct{})}
	b.subs[s] = true
	return s, replay, head, ""
}

func (b *Bus) Close() {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		close(b.done)
		clear(b.tickets)
	}
	b.mu.Unlock()
	b.wg.Wait()
}
