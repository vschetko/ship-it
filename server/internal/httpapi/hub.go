package httpapi

import (
	"context"
	"sync"

	"github.com/coder/websocket"
)

// hub tracks open WebSocket connections so shutdown can close them all.
// http.Server.Shutdown doesn't track hijacked connections, so the hub does.
type hub struct {
	mu      sync.Mutex
	conns   map[*websocket.Conn]struct{}
	closing bool
	wg      sync.WaitGroup
}

func newHub() *hub {
	return &hub{conns: make(map[*websocket.Conn]struct{})}
}

// add registers a connection. It reports false once the hub is closing; the caller
// must then close the connection itself.
func (h *hub) add(c *websocket.Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return false
	}
	h.conns[c] = struct{}{}
	h.wg.Add(1)
	return true
}

// remove unregisters a connection; call it exactly once per successful add.
func (h *hub) remove(c *websocket.Conn) {
	h.mu.Lock()
	delete(h.conns, c)
	h.mu.Unlock()
	h.wg.Done()
}

// closeAll closes every connection with 1001 "server updated" and refuses new ones.
func (h *hub) closeAll() {
	h.mu.Lock()
	h.closing = true
	conns := make([]*websocket.Conn, 0, len(h.conns))
	for c := range h.conns {
		conns = append(conns, c)
	}
	h.mu.Unlock()

	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Go(func() { _ = c.Close(websocket.StatusGoingAway, closeReasonServerUpdated) })
	}
	wg.Wait()
}

// wait blocks until every connection handler has returned or ctx ends.
func (h *hub) wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
