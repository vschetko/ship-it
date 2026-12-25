package game

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/vschetko/ship-it/server/internal/clock"
	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/protocol"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// run is one game. Its goroutine (loop) owns every field below the line; other goroutines
// reach them only through reqs, which loop executes one at a time.
type run struct {
	reg                 *Registry
	id, session, ip     string
	level               string
	state               state // guarded by reg.mu
	reqs                chan func(*run)
	abandon             chan struct{} // closed by the registry: a newer run replaced this one
	exited              chan struct{} // closed when loop returns
	file                level.File
	pipeline            sim.Pipeline
	// ---- owned by loop ----
	g        *sim.Game
	st       state // loop's copy of state
	log      [][]byte
	commands []sim.Command // applied commands, with their ticks
	pending  []sim.Command // stamped for the next tick
	conn     *Conn
	ticker   clock.Ticker
	timer    clock.Timer
	quit     bool
}

func newRun(reg *Registry, id, session, ip string, file level.File, p sim.Pipeline, g *sim.Game) *run {
	return &run{
		reg: reg, id: id, session: session, ip: ip, level: file.Level.Name, file: file, pipeline: p, g: g,
		reqs: make(chan func(*run)), abandon: make(chan struct{}), exited: make(chan struct{}),
	}
}

// request runs f on the game goroutine. It reports false, without running f, if the game
// has exited or (c not nil) the connection has ended.
func (r *run) request(c *Conn, f func(*run)) bool {
	var done <-chan struct{}
	if c != nil {
		done = c.done
	}
	select {
	case r.reqs <- f:
		return true
	case <-done:
		return false
	case <-r.exited:
		return false
	}
}

func (r *run) loop(ctx context.Context) {
	defer close(r.exited)
	defer r.reg.remove(r)
	defer func() { r.stopTicker(); r.stopTimer() }()

	r.timer = r.reg.clock.NewTimer(r.reg.cfg.AttachTimeout)
	r.append(protocol.Envelope[protocol.RunStartedPayload]{
		Type: protocol.TypeRunStarted, Seq: 1, Tick: 0,
		Payload: protocol.RunStartedPayload{
			RunID: r.id, Level: r.level, Pipeline: wirePipeline(r.pipeline),
			EndTick: int64(r.g.End()), TicksPerMinute: sim.TicksPerMinute,
		},
	})
	r.logEvent("created")

	for !r.quit {
		select {
		case <-ctx.Done():
			r.logEvent("shutdown")
			r.endConn(r.conn, ReasonShutdown)
			return
		case <-r.abandon:
			r.logEvent("abandoned", slog.String("why", "the session started another run"))
			r.endConn(r.conn, ReasonGone)
			return
		case f := <-r.reqs:
			f(r)
		case <-tickerC(r.ticker):
			r.tick()
		case <-timerC(r.timer):
			r.timer = nil
			r.timeout()
		}
	}
}

func tickerC(t clock.Ticker) <-chan time.Time {
	if t == nil {
		return nil
	}
	return t.C()
}

func timerC(t clock.Timer) <-chan time.Time {
	if t == nil {
		return nil
	}
	return t.C()
}

func (r *run) stopTicker() {
	if r.ticker != nil {
		r.ticker.Stop()
		r.ticker = nil
	}
}

func (r *run) stopTimer() {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func (r *run) setState(s state) {
	r.st = s
	r.reg.setState(r, s)
}

// timeout ends a run nobody attached to, one nobody resumed, or a finished one kept long
// enough.
func (r *run) timeout() {
	switch r.st {
	case waiting:
		r.logEvent("abandoned", slog.String("why", "never attached"))
	case paused:
		r.logEvent("abandoned", slog.String("why", "not resumed"))
	case finished:
		r.logEvent("freed")
	case live:
		return // the timer was stopped as the run went live; nothing to do
	}
	r.quit = true
}

func (r *run) attach(after uint64) (*Conn, error) {
	if after > uint64(len(r.log)) {
		return nil, ErrBadAfter
	}
	if r.conn != nil {
		r.logEvent("replaced")
		r.endConn(r.conn, ReasonReplaced)
	}
	// The backlog always fits: the buffer bound applies to live messages beyond it.
	backlog := r.log[after:]
	c := &Conn{r: r, msgs: make(chan []byte, len(backlog)+r.reg.cfg.SendBuffer), done: make(chan struct{})}
	for _, m := range backlog {
		c.msgs <- m
	}
	r.conn = c
	switch r.st {
	case waiting:
		r.stopTimer()
		r.setState(live)
		r.logEvent("attached")
		r.tick() // tick 0 at once: the clock starts at the first attach
		r.ticker = r.reg.clock.NewTicker(TickInterval)
	case paused:
		r.stopTimer()
		r.setState(live)
		r.logEvent("resumed", slog.Uint64("after", after))
		r.ticker = r.reg.clock.NewTicker(TickInterval) // no countdown
	case finished:
		r.endConn(c, ReasonEnded)
	case live:
	}
	return c, nil
}

// endConn ends c, if it is the current connection. A client that left, was too slow or
// broke the rules pauses a live run.
func (r *run) endConn(c *Conn, reason CloseReason) {
	if c == nil || c != r.conn {
		return
	}
	r.conn = nil
	c.reason.Store(int32(reason))
	close(c.msgs)
	close(c.done)
	if r.st != live {
		return
	}
	switch reason {
	case ReasonNone, ReasonTooSlow, ReasonPolicy:
		r.stopTicker()
		r.setState(paused)
		r.timer = r.reg.clock.NewTimer(r.reg.cfg.ResumeTimeout)
		why := map[CloseReason]string{ReasonNone: "client left", ReasonTooSlow: "too slow", ReasonPolicy: "policy"}[reason]
		r.logEvent("paused", slog.String("why", why))
	default:
	}
}

// command stamps a client's command with the next tick.
func (r *run) command(c *Conn, cmd protocol.CommandPayload) {
	if c != r.conn || r.st != live {
		return
	}
	sc := sim.Command{Tick: r.g.Now() + 1, Kind: sim.CommandKind(cmd.Kind)}
	if cmd.Job != nil {
		sc.Job = sim.JobID{Commit: sim.CommitID(cmd.Job.Commit), Block: sim.BlockKind(cmd.Job.Block)}
	}
	r.pending = append(r.pending, sc)
}

// tick advances the engine one tick, with the commands stamped for it, and sends the result.
func (r *run) tick() {
	next := r.g.Now() + 1
	cmds := r.pending
	r.pending = nil
	events, err := r.g.Advance(next, cmds)
	if err != nil {
		r.fail("advance", err)
		return
	}
	r.commands = append(r.commands, cmds...)
	wire := make([]protocol.Event, 0, len(events))
	for _, e := range events {
		w, err := WireEvent(e)
		if err != nil {
			r.fail("wire", err)
			return
		}
		wire = append(wire, w)
	}
	r.append(protocol.Envelope[protocol.TickPayload]{
		Type: protocol.TypeTick, Seq: uint64(len(r.log)) + 1, Tick: int64(next),
		Payload: protocol.TickPayload{Events: wire, Score: r.g.Score()},
	})
	if res, ended := r.g.Result(); ended {
		r.stopTicker()
		r.setState(finished)
		r.timer = r.reg.clock.NewTimer(r.reg.cfg.FinishedTTL)
		r.logEvent("ended", slog.Int("score", res.Score), slog.Int("stars", res.Stars))
		r.endConn(r.conn, ReasonEnded)
	}
}

// fail ends a game the server can't continue: a bug, never a player's doing.
func (r *run) fail(what string, err error) {
	r.reg.log.Error("run failed", slog.String("run", r.id), slog.String("level", r.level),
		slog.String("step", what), slog.String("err", err.Error()))
	r.endConn(r.conn, ReasonGone)
	r.quit = true
}

// append encodes a message, adds it to the log and sends it to the connection. A full send
// buffer ends the connection as too slow; the client resumes from its last seq.
func (r *run) append(msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		r.fail("encode", err)
		return
	}
	r.log = append(r.log, b)
	if c := r.conn; c != nil {
		select {
		case c.msgs <- b:
		default:
			r.endConn(c, ReasonTooSlow)
		}
	}
}

func (r *run) record() Record {
	return Record{
		Level: r.level, Pipeline: r.pipeline, Seed: r.file.Seed,
		Commands: append([]sim.Command(nil), r.commands...),
		Messages: append([][]byte(nil), r.log...),
	}
}

// logEvent writes one line per run event (spec 0005 item 32): the run id and level, never
// the session or the address.
func (r *run) logEvent(event string, attrs ...slog.Attr) {
	args := []any{slog.String("event", event), slog.String("run", r.id), slog.String("level", r.level)}
	for _, a := range attrs {
		args = append(args, a)
	}
	r.reg.log.Info("run", args...)
}
