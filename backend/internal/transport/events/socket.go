package events

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/websocket"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type hello struct {
	Type     string  `json:"type"`
	Instance string  `json:"instanceId"`
	Ticket   string  `json:"ticket"`
	After    *string `json:"after"`
}

func closeWith(c *websocket.Conn, code int) {
	_ = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(time.Second))
}

func send(c *websocket.Conn, v any) error {
	_ = c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return c.WriteJSON(v)
}

func reset(c *websocket.Conn, reason, head string) {
	_ = send(c, map[string]string{"type": "reset", "reason": reason, "head": head})
	closeWith(c, 4410)
}

// Upgrade is called only after the HTTP layer verifies Host and Origin.
func (b *Bus) Upgrade(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		http.Error(w, "closed", 503)
		return
	}
	b.wg.Add(1)
	b.mu.Unlock()
	defer b.wg.Done()
	up := websocket.Upgrader{HandshakeTimeout: 3 * time.Second, CheckOrigin: func(*http.Request) bool { return true }}
	c, err := up.Upgrade(w, r, w.Header().Clone())
	if err != nil {
		return
	}
	defer c.Close()
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-b.done:
			c.Close()
		case <-finished:
		}
	}()
	c.SetReadLimit(4096)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	kind, raw, err := c.ReadMessage()
	if err != nil {
		closeWith(c, 4401)
		return
	}
	var h hello
	if kind != websocket.TextMessage || wire.Object(raw, &h) != nil || h.Type != "hello" || h.Instance == "" {
		closeWith(c, 4400)
		return
	}
	if !b.consume(h.Ticket, r.Header.Get("Origin")) {
		closeWith(c, 4401)
		return
	}
	var after *uint64
	if h.After != nil {
		n, err := strconv.ParseUint(*h.After, 10, 64)
		if err != nil {
			closeWith(c, 4400)
			return
		}
		after = &n
	}
	s, replay, head, reason := b.subscribe(h.Instance, after)
	if reason != "" {
		reset(c, reason, head)
		return
	}
	defer func() { b.mu.Lock(); delete(b.subs, s); b.mu.Unlock() }()
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	c.SetPongHandler(func(string) error { return c.SetReadDeadline(time.Now().Add(30 * time.Second)) })
	disconnected := make(chan struct{})
	go func() {
		defer close(disconnected)
		if _, _, err := c.ReadMessage(); err == nil {
			closeWith(c, 4400)
		}
	}()
	if send(c, map[string]string{"type": "ready", "instanceId": b.instance, "head": head}) != nil {
		return
	}
	for _, e := range replay {
		if send(c, e) != nil {
			return
		}
	}
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-disconnected:
			return
		case <-b.done:
			return
		case <-s.overflow:
			reset(c, "overflow", b.Head())
			return
		case e := <-s.live:
			if send(c, e) != nil {
				return
			}
		case <-ping.C:
			if c.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)) != nil {
				return
			}
		}
	}
}
