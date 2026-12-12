package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/vschetko/ship-it/server/internal/protocol"
)

const (
	closeReasonServerUpdated = "server updated"
	// maxMessageBytes bounds what a client may send; commands are tiny.
	maxMessageBytes = 4 << 10
)

// pinger is the part of *websocket.Conn that keepAlive needs.
type pinger interface {
	Ping(ctx context.Context) error
}

// keepAlive pings every interval until ctx ends or a ping fails. Cloudflare closes
// WebSockets that are idle for about 100 s (ADR 0002).
func keepAlive(ctx context.Context, p pinger, interval time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			pingCtx, cancel := context.WithTimeout(ctx, interval)
			err := p.Ping(pingCtx)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	// Counted from before the upgrade, so shutdown waits for every handshake in flight.
	if !s.hub.begin() {
		http.Error(w, "server updating, reconnect shortly", http.StatusServiceUnavailable)
		return
	}
	defer s.hub.end()

	// Accept's default options reject an Origin that doesn't match the Host.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.log.Info("websocket handshake rejected", slog.String("err", err.Error()))
		return
	}
	if !s.hub.track(c) {
		// Shutdown began during the handshake. Cut it at once rather than hold shutdown on a
		// close handshake; the client's reconnect gets 503 until the new server is up.
		_ = c.CloseNow()
		return
	}
	defer s.hub.untrack(c)
	c.SetReadLimit(maxMessageBytes)

	ctx, cancel := context.WithCancel(r.Context())
	pingDone := make(chan struct{})
	defer func() {
		cancel()
		<-pingDone // the pinger has exited before the handler returns
	}()
	go func() {
		defer close(pingDone)
		if err := keepAlive(ctx, c, s.pingInterval); err != nil && ctx.Err() == nil {
			s.log.Info("websocket ping failed", slog.String("err", err.Error()))
			cancel()
		}
	}()

	if err := s.echo(ctx, c); err != nil && !isNormalClose(err) && ctx.Err() == nil {
		s.log.Info("websocket closed", slog.String("err", err.Error()))
	}
	_ = c.CloseNow()
}

// echo answers every text message with an echo envelope until the connection ends.
func (s *Server) echo(ctx context.Context, c *websocket.Conn) error {
	var seq uint64
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return err
		}
		if typ != websocket.MessageText {
			_ = c.Close(websocket.StatusUnsupportedData, "text messages only")
			return nil
		}
		seq++
		out, err := json.Marshal(protocol.Envelope[protocol.EchoPayload]{
			Type:    protocol.TypeEcho,
			Seq:     seq,
			Tick:    0,
			Payload: protocol.EchoPayload{Text: string(data)},
		})
		if err != nil {
			return err
		}
		if err := c.Write(ctx, websocket.MessageText, out); err != nil {
			return err
		}
	}
}

func isNormalClose(err error) bool {
	var ce websocket.CloseError
	if errors.As(err, &ce) {
		return ce.Code == websocket.StatusNormalClosure || ce.Code == websocket.StatusGoingAway
	}
	return false
}
