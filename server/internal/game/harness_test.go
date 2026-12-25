package game_test

// Test harness for spec 0005 sections C-F: a registry on a fake clock.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vschetko/ship-it/server/internal/clock"
	"github.com/vschetko/ship-it/server/internal/game"
	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/protocol"
	"github.com/vschetko/ship-it/server/internal/sim"
)

var epoch = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

// quiet is how long a harness waits for a message the game has already been given time to
// send, before moving the fake clock on.
const quiet = 40 * time.Millisecond

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type env struct {
	t    *testing.T
	clk  *clock.Fake
	reg  *game.Registry
	logs *syncBuffer
}

// testLevel has one commit, at tick 0, on Lint then Prod, one game minute each, over a
// 10-minute run (ticks 0 to 100). flaky is Lint's flake rate, bug the chance of a logic
// bug (no block catches it), both in thousandths.
func testLevel(name string, flaky, bug int) level.File {
	zero := map[sim.BugType]int{}
	for _, b := range sim.BugTypes() {
		zero[b] = 0
	}
	return level.File{Seed: 7, Level: sim.Level{
		Name: name, Brief: "b", RunMinutes: 10, Runners: 2,
		Available: []sim.BlockKind{sim.Lint, sim.Prod}, Required: []sim.BlockKind{sim.Prod},
		Blocks: map[sim.BlockKind]sim.BlockSpec{
			sim.Lint: {Minutes: 1, Runners: 1, Flaky: flaky},
			sim.Prod: {Minutes: 1, Runners: 1},
		},
		CommitIntervalMin: 100, CommitIntervalMax: 100,
		BugMix:              map[sim.BugType]int{sim.Logic: bug},
		FlakyTimeoutMinutes: 5, IncidentDelayMinutes: zero, BugPenalty: zero,
		DeployPoints: 10, StarThresholds: [3]int{10, 20, 30},
	}}
}

var lintProd = sim.Pipeline{
	Blocks: []sim.BlockKind{sim.Lint, sim.Prod},
	Edges:  []sim.Edge{{From: sim.Start, To: "lint"}, {From: "lint", To: "prod"}},
}

func sampleLevels(t *testing.T) []level.File {
	t.Helper()
	files, err := level.LoadDir(filepath.Join("..", "..", "..", "levels", "samples"))
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	return files
}

func newEnv(t *testing.T, cfg game.Config) *env {
	t.Helper()
	e := &env{t: t, clk: clock.NewFake(epoch), logs: &syncBuffer{}}
	if cfg.Levels == nil {
		cfg.Levels = []level.File{testLevel("clean", 0, 0), testLevel("flaky", 1000, 0), testLevel("buggy", 0, 1000)}
	}
	cfg.Clock = e.clk
	cfg.Logger = slog.New(slog.NewJSONHandler(e.logs, nil))
	ctx, cancel := context.WithCancel(context.Background())
	e.reg = game.NewRegistry(ctx, cfg)
	t.Cleanup(func() {
		cancel()
		wctx, wcancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer wcancel()
		if err := e.reg.Wait(wctx); err != nil {
			t.Errorf("game goroutines still running after their context ended: %v", err)
		}
	})
	return e
}

// advance moves the fake clock, failing the test rather than hanging if a delivery is never
// received.
func (e *env) advance(d time.Duration) {
	e.t.Helper()
	done := make(chan struct{})
	go func() { e.clk.Advance(d); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		e.t.Fatalf("Advance(%v) blocked: a ticker or timer is active but nobody receives from it", d)
	}
}

func (e *env) eventually(what string, ok func() bool) {
	e.t.Helper()
	deadline := time.After(2 * time.Second)
	for !ok() {
		select {
		case <-deadline:
			e.t.Fatalf("never happened: %s", what)
		case <-time.After(time.Millisecond):
		}
	}
}

func (e *env) start(session, levelID string) game.RunInfo {
	e.t.Helper()
	info, err := e.reg.Start(session, "192.0.2.1", levelID, lintProd)
	if err != nil {
		e.t.Fatalf("Start(%s): %v", levelID, err)
	}
	e.eventually("the run's timer or ticker exists", func() bool { return e.clk.Waiters() >= 1 })
	return info
}

func (e *env) attach(session, id string, after uint64) *game.Conn {
	e.t.Helper()
	c, err := e.reg.Attach(session, id, after)
	if err != nil {
		e.t.Fatalf("Attach(after=%d): %v", after, err)
	}
	return c
}

// message is a decoded envelope with a payload of either kind.
type message struct {
	Type    string `json:"type"`
	Seq     uint64 `json:"seq"`
	Tick    int64  `json:"tick"`
	Payload struct {
		RunID          string            `json:"runId"`
		Level          string            `json:"level"`
		Pipeline       protocol.Pipeline `json:"pipeline"`
		EndTick        int64             `json:"endTick"`
		TicksPerMinute int64             `json:"ticksPerMinute"`
		Instance       string            `json:"instance"`
		Events         []protocol.Event  `json:"events"`
		Score          *int              `json:"score"`
	} `json:"payload"`
	raw []byte
}

func decode(t *testing.T, raw []byte) message {
	t.Helper()
	m := message{raw: raw}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("message %s: %v", raw, err)
	}
	return m
}

// next returns the next message, moving the clock one tick at a time until there is one.
// ok is false once the connection's messages are closed.
func (e *env) next(c *game.Conn) (message, bool) {
	e.t.Helper()
	select {
	case raw, ok := <-c.Messages():
		if !ok {
			return message{}, false
		}
		return decode(e.t, raw), true
	default:
	}
	for range 100 {
		e.advance(game.TickInterval)
		select {
		case raw, ok := <-c.Messages():
			if !ok {
				return message{}, false
			}
			return decode(e.t, raw), true
		case <-time.After(quiet):
		}
	}
	e.t.Fatal("no message after 100 ticks")
	return message{}, false
}

func (e *env) read(c *game.Conn, n int) []message {
	e.t.Helper()
	var out []message
	for len(out) < n {
		m, ok := e.next(c)
		if !ok {
			e.t.Fatalf("connection ended after %d of %d messages (reason %v)", len(out), n, c.Reason())
		}
		out = append(out, m)
	}
	return out
}

// drain reads what arrives without moving the clock.
func (e *env) drain(c *game.Conn) []message {
	e.t.Helper()
	var out []message
	for {
		select {
		case raw, ok := <-c.Messages():
			if !ok {
				return out
			}
			out = append(out, decode(e.t, raw))
		case <-time.After(quiet):
			return out
		}
	}
}

// until reads until a tick message holds an event of the kind, and returns that message.
func (e *env) until(c *game.Conn, kind string) message {
	e.t.Helper()
	for {
		m, ok := e.next(c)
		if !ok {
			e.t.Fatalf("connection ended before a %s event", kind)
		}
		if _, ok := find(m, kind); ok {
			return m
		}
	}
}

func find(m message, kind string) (protocol.Event, bool) {
	for _, ev := range m.Payload.Events {
		if ev.Kind == kind {
			return ev, true
		}
	}
	return protocol.Event{}, false
}

// toEnd reads every remaining message of the connection.
func (e *env) toEnd(c *game.Conn) []message {
	e.t.Helper()
	var out []message
	for range 2000 {
		m, ok := e.next(c)
		if !ok {
			return out
		}
		out = append(out, m)
	}
	e.t.Fatal("the run never ended")
	return nil
}

func (e *env) done(c *game.Conn) game.CloseReason {
	e.t.Helper()
	select {
	case <-c.Done():
		return c.Reason()
	case <-time.After(2 * time.Second):
		e.t.Fatal("connection not done")
		return 0
	}
}

func (e *env) logLen(id string) int {
	e.t.Helper()
	r, ok := e.reg.Record(id)
	if !ok {
		e.t.Fatalf("no record of run %s", id)
	}
	return len(r.Messages)
}

// gone waits until the run can't be attached to any more.
func (e *env) gone(session, id string) {
	e.t.Helper()
	e.eventually("the run is gone (ErrGone)", func() bool {
		_, err := e.reg.Attach(session, id, 0)
		if err == nil {
			e.t.Fatal("attached to a run that should be gone")
		}
		return errors.Is(err, game.ErrGone)
	})
}

func contiguous(t *testing.T, msgs []message, from uint64) {
	t.Helper()
	for i, m := range msgs {
		if m.Seq != from+uint64(i) {
			t.Fatalf("message %d has seq %d, want %d", i, m.Seq, from+uint64(i))
		}
	}
}
