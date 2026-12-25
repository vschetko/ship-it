package game

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/vschetko/ship-it/server/internal/protocol"
)

// CloseReason says why the server ended a connection; Code is its WebSocket close code.
type CloseReason int

// Close reasons.
const (
	ReasonNone     CloseReason = iota // the client went away
	ReasonEnded                       // the run is over
	ReasonTooSlow                     // the send buffer overflowed
	ReasonReplaced                    // another connection attached to the run
	ReasonShutdown                    // the server is stopping
	ReasonPolicy                      // the client broke the rules (too many commands)
	ReasonGone                        // the run was abandoned while this connection was on it
)

// Code returns the WebSocket close code for the reason; 0 for ReasonNone.
func (r CloseReason) Code() int {
	switch r {
	case ReasonEnded:
		return 1000
	case ReasonTooSlow:
		return protocol.CloseTooSlow
	case ReasonReplaced:
		return protocol.CloseReplaced
	case ReasonShutdown:
		return 1001
	case ReasonPolicy:
		return 1008
	case ReasonGone:
		return protocol.CloseGone
	}
	return 0
}

func (r CloseReason) String() string {
	return [...]string{"none", "ended", "too slow", "replaced", "shutdown", "policy", "gone"}[r]
}

// Conn is one attached connection to a run. Its messages are encoded envelopes, in seq
// order; the channel closes when the connection ends, after the last message for it.
type Conn struct {
	r      *run
	msgs   chan []byte // written and closed only by the game goroutine
	done   chan struct{}
	reason atomic.Int32

	mu     sync.Mutex
	closed bool        // set by Close and by a rate-limit violation
	sends  []time.Time // the last MaxCommandsPerSecond command times, oldest first
}

// Messages returns the connection's messages.
func (c *Conn) Messages() <-chan []byte { return c.msgs }

// Done is closed when the connection has ended.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Reason says why the connection ended; valid once Done is closed.
func (c *Conn) Reason() CloseReason { return CloseReason(c.reason.Load()) }

// Send passes a command to the game, which stamps it with the next tick. The engine judges
// it: an invalid command comes back as a command_rejected event. More than
// MaxCommandsPerSecond commands within one second end the connection (ReasonPolicy).
func (c *Conn) Send(cmd protocol.CommandPayload) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrConnClosed
	}
	now := c.r.reg.clock.Now()
	limit := c.r.reg.cfg.MaxCommandsPerSecond
	if len(c.sends) == limit && now.Sub(c.sends[0]) < time.Second {
		c.closed = true
		c.mu.Unlock()
		c.r.request(c, func(r *run) { r.endConn(c, ReasonPolicy) })
		return ErrTooManyCommands
	}
	if len(c.sends) == limit {
		c.sends = c.sends[1:]
	}
	c.sends = append(c.sends, now)
	c.mu.Unlock()
	if !c.r.request(c, func(r *run) { r.command(c, cmd) }) {
		return ErrConnClosed
	}
	return nil
}

// Close ends the connection from the client's side: the game pauses.
func (c *Conn) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.r.request(c, func(r *run) { r.endConn(c, ReasonNone) })
}
