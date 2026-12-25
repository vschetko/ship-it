package httpapi

import (
	"context"
	"sync"

	"github.com/coder/websocket"

	"github.com/vschetko/ship-it/server/internal/protocol"
)

// hub tracks WebSocket handlers so shutdown can close them all and wait for them.
// http.Server.Shutdown doesn't track hijacked connections, so the hub does.
//
// A handler counts from before the upgrade (begin) until it returns (end). Once the hub is
// closing, begin refuses, so the WaitGroup never grows while wait is waiting.
type hub struct {
	mu      sync.Mutex
	conns   map[*websocket.Conn]struct{}
	closing bool
	wg      sync.WaitGroup
}

func newHub() *hub {
	return &hub{conns: make(map[*websocket.Conn]struct{})}
}

// begin counts a new handler. It reports false once the hub is closing; the caller must
// then refuse the request. Every successful begin needs exactly one end.
func (h *hub) begin() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return false
	}
	h.wg.Add(1)
	return true
}

func (h *hub) end() { h.wg.Done() }

// track registers an upgraded connection so closeAll can reach it. It reports false once
// the hub is closing; the caller must then close the connection itself.
func (h *hub) track(c *websocket.Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return false
	}
	h.conns[c] = struct{}{}
	return true
}

func (h *hub) untrack(c *websocket.Conn) {
	h.mu.Lock()
	delete(h.conns, c)
	h.mu.Unlock()
}

// closeAll closes every connection with 1001 "server updated" and refuses new ones.
// It returns when every close handshake has finished, or when ctx ends, whichever is
// first. A handshake still running carries on in the background (coder/websocket's Close
// can take up to 10 s with an unresponsive client, and nothing can interrupt it). The
// process's shutdown budget bounds it: when the process exits, the OS closes the socket.
func (h *hub) closeAll(ctx context.Context) {
	h.mu.Lock()
	h.closing = true
	conns := make([]*websocket.Conn, 0, len(h.conns))
	for c := range h.conns {
		conns = append(conns, c)
	}
	h.mu.Unlock()

	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Go(func() { _ = c.Close(websocket.StatusGoingAway, protocol.CloseReasonServerUpdated) })
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// wait blocks until every handler has returned or ctx ends. It also stops new handlers,
// so it is safe to call without closeAll.
func (h *hub) wait(ctx context.Context) error {
	h.mu.Lock()
	h.closing = true
	h.mu.Unlock()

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
