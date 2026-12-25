package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/vschetko/ship-it/server/internal/game"
	"github.com/vschetko/ship-it/server/internal/protocol"
	"github.com/vschetko/ship-it/server/internal/sim"
)

const (
	// maxMessageBytes bounds what a client may send; commands are tiny (spec 0005 item 20).
	maxMessageBytes = 4 << 10
	// writeTimeout bounds one message write; a client that stops reading is cut off.
	writeTimeout = 10 * time.Second
)

var runIDRule = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// closeText is the close reason the client sees for each way a game ends a connection.
var closeText = map[game.CloseReason]string{
	game.ReasonEnded:    "run over",
	game.ReasonTooSlow:  "too slow, resume",
	game.ReasonReplaced: "replaced by a newer connection",
	game.ReasonShutdown: protocol.CloseReasonServerUpdated,
	game.ReasonPolicy:   "too many commands",
	// ReasonGone's reason is goneReason: it names the server instance (D53).
}

// goneReason is the reason of every 4410 close: the same for any run id, naming this server
// process so a client whose run started on another one knows a deploy ended it (D30, D53).
func (s *Server) goneReason() string {
	if s.reg == nil {
		return protocol.CloseReasonGonePrefix
	}
	return protocol.CloseReasonGonePrefix + s.reg.Instance()
}

// pinger is the part of *websocket.Conn that keepAlive needs.
type pinger interface {
	Ping(ctx context.Context) error
}

// keepAlive pings every interval until ctx ends or a ping fails: no pong within timeout
// means the link is gone. Cloudflare closes WebSockets that are idle for about 100 s
// (ADR 0002).
func keepAlive(ctx context.Context, p pinger, interval, timeout time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			// Never less than a second: a busy machine must not drop a healthy client (D42).
			pingCtx, cancel := context.WithTimeout(ctx, max(timeout, time.Second))
			err := p.Ping(pingCtx)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

// handleWS is the run socket: GET /ws?run=<id>&after=<seq> (spec 0005 section D).
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	// Counted from before the upgrade, so shutdown waits for every handshake in flight.
	if !s.hub.begin() {
		http.Error(w, "server updating, reconnect shortly", http.StatusServiceUnavailable)
		return
	}
	defer s.hub.end()

	// A request that is malformed in itself is a client bug: refused before the upgrade.
	q := r.URL.Query()
	runID := q.Get("run")
	if !runIDRule.MatchString(runID) {
		http.Error(w, "run must be a run id", http.StatusBadRequest)
		return
	}
	var after uint64
	if v := q.Get("after"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			http.Error(w, "after must be a sequence number", http.StatusBadRequest)
			return
		}
		after = n
	}

	// Accept's default options reject an Origin that doesn't match the Host (403).
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.log.Info("websocket handshake rejected", slog.String("err", err.Error()))
		return
	}
	if !s.hub.track(c) {
		// Shutdown began during the handshake: tell the client, like every other connection.
		_ = c.Close(websocket.StatusGoingAway, protocol.CloseReasonServerUpdated)
		return
	}
	defer s.hub.untrack(c)
	defer func() { _ = c.CloseNow() }()
	// A backstop: run reads at most maxMessageBytes+1 itself and closes with 1008 above it.
	c.SetReadLimit(64 << 10)

	// One answer for every run this client can't reach, after the upgrade, so a browser
	// can read it (D30): unknown, freed, another session's, a bad cookie, after too far.
	var gc *game.Conn
	if session, ok := s.sessions.fromRequest(r); ok && s.reg != nil {
		gc, err = s.reg.Attach(session, runID, after)
	}
	if gc == nil {
		if err != nil && !errors.Is(err, game.ErrGone) && !errors.Is(err, game.ErrBadAfter) {
			s.log.Info("attach failed", slog.String("err", err.Error()))
		}
		_ = c.Close(protocol.CloseGone, s.goneReason())
		return
	}
	s.play(r.Context(), c, gc)
}

// play pumps the game's messages to the client and the client's commands to the game,
// until either side ends the connection.
func (s *Server) play(parent context.Context, c *websocket.Conn, gc *game.Conn) {
	ctx, cancel := context.WithCancel(parent)
	var pumps sync.WaitGroup
	defer func() {
		cancel()
		gc.Close() // the client left (a no-op if the game ended the connection first)
		pumps.Wait()
	}()
	pumps.Go(func() {
		if err := keepAlive(ctx, c, s.pingInterval, s.pongTimeout); err != nil && ctx.Err() == nil {
			s.log.Info("websocket ping failed", slog.String("err", err.Error()))
			cancel()
		}
	})
	writerDone := make(chan struct{})
	pumps.Go(func() {
		defer close(writerDone)
		defer cancel()
		for msg := range gc.Messages() {
			wctx, wcancel := context.WithTimeout(ctx, writeTimeout)
			err := c.Write(wctx, websocket.MessageText, msg)
			wcancel()
			if err != nil {
				return
			}
		}
		// The game ended the connection: say why.
		if reason := gc.Reason(); reason != game.ReasonNone {
			text := closeText[reason]
			if reason == game.ReasonGone {
				text = s.goneReason()
			}
			_ = c.Close(websocket.StatusCode(reason.Code()), text)
		}
	})

	for {
		code, why := s.readCommand(ctx, c, gc)
		switch {
		case code == 0:
			continue
		case code == gameEnded:
			// The game ended the connection while a command was on its way: let the writer
			// send what is left and the close code before anything is cancelled.
			<-writerDone
		case code > 0:
			_ = c.Close(code, why)
		}
		return
	}
}

// gameEnded is readCommand's answer when the game had already ended the connection.
const gameEnded websocket.StatusCode = -2

// readCommand reads one client message and passes it to the game. It returns 0 to go on,
// -1 when the connection is over, or the close code for a policy violation (spec 0005
// item 20).
func (s *Server) readCommand(ctx context.Context, c *websocket.Conn, gc *game.Conn) (websocket.StatusCode, string) {
	typ, rd, err := c.Reader(ctx)
	if err != nil {
		return -1, ""
	}
	data, err := io.ReadAll(io.LimitReader(rd, maxMessageBytes+1))
	switch {
	case err != nil:
		return -1, ""
	case typ != websocket.MessageText:
		return websocket.StatusPolicyViolation, "text messages only"
	case len(data) > maxMessageBytes:
		return websocket.StatusPolicyViolation, "message too big"
	}
	var msg protocol.ClientMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&msg); err != nil {
		return websocket.StatusPolicyViolation, "not a command"
	}
	if msg.Type != protocol.TypeCommand || (msg.Payload.Kind != "retry" && msg.Payload.Kind != "rollback") {
		return websocket.StatusPolicyViolation, "not a command"
	}
	// A block that isn't a block kind is junk: the engine would echo it in command_rejected,
	// and the run's log would keep it (six times larger once JSON-escaped) for 5 minutes
	// after the end. A known kind outside the pipeline, or a retry without a job, still goes
	// to the engine, which rejects it (D34, D44).
	if j := msg.Payload.Job; j != nil && !slices.Contains(sim.BlockOrder(), sim.BlockKind(j.Block)) {
		return websocket.StatusPolicyViolation, "unknown block"
	}
	switch err := gc.Send(msg.Payload); {
	case errors.Is(err, game.ErrTooManyCommands):
		return websocket.StatusPolicyViolation, closeText[game.ReasonPolicy]
	case err != nil:
		return gameEnded, "" // the writer sends the rest and says why
	}
	return 0, ""
}
