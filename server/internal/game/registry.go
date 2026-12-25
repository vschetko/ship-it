// Package game runs live games (spec 0005 sections C-F): a registry of runs, one goroutine
// per game that owns its sim.Game and message log, and the connections attached to them.
//
// The engine stays pure and single-threaded; this package is where concurrency lives. Each
// game goroutine is the only code that touches its game: everything else reaches it through
// its request channel. The registry's mutex guards only the registry's own map and each
// run's lifecycle state.
package game

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/vschetko/ship-it/server/internal/clock"
	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// Limits and times (spec 0005 items 14, 18, 20, 22, 24-26).
const (
	DefaultMaxRuns              = 200
	DefaultMaxRunsPerIP         = 3
	DefaultSendBuffer           = 64
	DefaultMaxCommandsPerSecond = 20
	DefaultAttachTimeout        = 30 * time.Second
	DefaultResumeTimeout        = 30 * time.Second
	DefaultFinishedTTL          = 5 * time.Minute
	// TickInterval is one tick of real time: 1 s is one game minute (sim.TicksPerMinute 10).
	TickInterval = time.Second / sim.TicksPerMinute
)

// Errors.
var (
	ErrUnknownLevel    = errors.New("game: unknown level")
	ErrBusy            = errors.New("game: the server is running as many games as it can")
	ErrTooManyForIP    = errors.New("game: too many games from this address")
	ErrClosing         = errors.New("game: the server is shutting down")
	ErrGone            = errors.New("game: run gone") // unknown, abandoned, freed or not yours
	ErrBadAfter        = errors.New("game: after is beyond the run's last message")
	ErrConnClosed      = errors.New("game: connection closed")
	ErrTooManyCommands = errors.New("game: too many commands")
)

// PipelineError is a pipeline the engine refuses; Err is the engine's reason.
type PipelineError struct{ Err error }

func (e PipelineError) Error() string { return "game: pipeline refused: " + e.Err.Error() }

// Unwrap returns the engine's reason.
func (e PipelineError) Unwrap() error { return e.Err }

// Config configures a Registry. A zero number or duration means its default.
type Config struct {
	Levels               []level.File
	Clock                clock.Clock // nil means the real clock
	Logger               *slog.Logger
	MaxRuns              int
	MaxRunsPerIP         int
	SendBuffer           int
	MaxCommandsPerSecond int
	AttachTimeout        time.Duration
	ResumeTimeout        time.Duration
	FinishedTTL          time.Duration
	// Instance names this server process in run_started and 4410 closes (D53). Empty means
	// 64 random bits, made by NewRegistry.
	Instance string
}

func (c *Config) defaults() {
	if c.Clock == nil {
		c.Clock = clock.Real()
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	setDefault(&c.MaxRuns, DefaultMaxRuns)
	setDefault(&c.MaxRunsPerIP, DefaultMaxRunsPerIP)
	setDefault(&c.SendBuffer, DefaultSendBuffer)
	setDefault(&c.MaxCommandsPerSecond, DefaultMaxCommandsPerSecond)
	setDefault(&c.AttachTimeout, DefaultAttachTimeout)
	setDefault(&c.ResumeTimeout, DefaultResumeTimeout)
	setDefault(&c.FinishedTTL, DefaultFinishedTTL)
}

func setDefault[T int | time.Duration](v *T, def T) {
	if *v <= 0 {
		*v = def
	}
}

// state is a run's lifecycle state, guarded by Registry.mu.
type state int

const (
	waiting  state = iota // created, never attached
	live                  // attached, the clock runs
	paused                // was attached, the connection dropped
	finished              // run_ended sent; kept FinishedTTL for reattaches
)

// counts reports whether the state counts towards the limits (live or waiting).
func (s state) counts() bool { return s != finished }

// Registry holds every run in memory and owns the game goroutines.
type Registry struct {
	cfg    Config
	clock  clock.Clock
	log    *slog.Logger
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	closing bool
	runs    map[string]*run
}

// NewRegistry returns a registry whose game goroutines live until ctx ends or Close.
func NewRegistry(ctx context.Context, cfg Config) *Registry {
	cfg.defaults()
	if cfg.Instance == "" {
		cfg.Instance = newInstance()
	}
	ctx, cancel := context.WithCancel(ctx)
	return &Registry{cfg: cfg, clock: cfg.Clock, log: cfg.Logger, ctx: ctx, cancel: cancel, runs: map[string]*run{}}
}

// RunInfo describes a new run.
type RunInfo struct {
	ID       string
	Level    string
	AttachBy time.Time // the run is abandoned if nobody attaches by then
}

// Start creates a waiting run of the level for the session and abandons the session's
// previous live or waiting run. A failed Start changes nothing.
func (g *Registry) Start(session, ip, levelID string, p sim.Pipeline) (RunInfo, error) {
	var file *level.File
	for i := range g.cfg.Levels {
		if g.cfg.Levels[i].Level.Name == levelID {
			file = &g.cfg.Levels[i]
		}
	}
	if file == nil {
		return RunInfo{}, ErrUnknownLevel
	}
	engine, err := sim.New(file.Level, p, file.Seed)
	if err != nil {
		return RunInfo{}, PipelineError{Err: err}
	}
	id, err := newID()
	if err != nil {
		return RunInfo{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closing || g.ctx.Err() != nil {
		return RunInfo{}, ErrClosing
	}
	var previous *run
	total, fromIP := 0, 0
	for _, r := range g.runs {
		if !r.state.counts() {
			continue
		}
		if r.session == session {
			previous = r // the session's run, about to be abandoned: it doesn't count
			continue
		}
		total++
		if r.ip == ip {
			fromIP++
		}
	}
	if fromIP >= g.cfg.MaxRunsPerIP {
		return RunInfo{}, ErrTooManyForIP
	}
	if total >= g.cfg.MaxRuns {
		return RunInfo{}, ErrBusy
	}
	if previous != nil {
		g.abandonLocked(previous)
	}
	now := g.clock.Now()
	r := newRun(g, id, session, ip, *file, p, engine)
	g.runs[id] = r
	g.wg.Go(func() { r.loop(g.ctx) })
	return RunInfo{ID: id, Level: levelID, AttachBy: now.Add(g.cfg.AttachTimeout)}, nil
}

// abandonLocked frees r at once; its goroutine ends its connection and exits. g.mu is held.
func (g *Registry) abandonLocked(r *run) {
	if g.runs[r.id] != r {
		return
	}
	delete(g.runs, r.id)
	close(r.abandon)
}

// remove drops r from the registry, if it is still there.
func (g *Registry) remove(r *run) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.runs[r.id] == r {
		delete(g.runs, r.id)
	}
}

func (g *Registry) setState(r *run, s state) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r.state = s
}

// lookup returns the session's run with that id, or ErrGone: unknown, freed and other
// sessions' runs get the same answer.
func (g *Registry) lookup(session, id string) (*run, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.runs[id]
	if !ok || r.session != session {
		return nil, ErrGone
	}
	return r, nil
}

// Attach connects the session to its run, re-sending every message after seq after. A
// connection already on the run is replaced.
func (g *Registry) Attach(session, runID string, after uint64) (*Conn, error) {
	r, err := g.lookup(session, runID)
	if err != nil {
		return nil, err
	}
	type reply struct {
		c   *Conn
		err error
	}
	out := make(chan reply, 1)
	if !r.request(nil, func(r *run) {
		c, err := r.attach(after)
		out <- reply{c, err}
	}) {
		return nil, ErrGone
	}
	res := <-out
	return res.c, res.err
}

// Active returns the number of live runs: attached or paused, not waiting or finished.
func (g *Registry) Active() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, r := range g.runs {
		if r.state == live || r.state == paused {
			n++
		}
	}
	return n
}

// Record is a run's replay material: what the engine needs to re-run it, and every message
// sent. It exists while the run is in memory.
type Record struct {
	Level    string
	Pipeline sim.Pipeline
	Seed     uint64
	Commands []sim.Command // with the ticks the game stamped
	Messages [][]byte
}

// Record returns a copy of the run's record.
func (g *Registry) Record(runID string) (Record, bool) {
	g.mu.Lock()
	r, ok := g.runs[runID]
	g.mu.Unlock()
	if !ok {
		return Record{}, false
	}
	out := make(chan Record, 1)
	if !r.request(nil, func(r *run) { out <- r.record() }) {
		return Record{}, false
	}
	return <-out, true
}

// Close refuses new runs and ends every game; their connections end with ReasonShutdown.
// Wait for the goroutines with Wait.
func (g *Registry) Close() {
	g.mu.Lock()
	g.closing = true
	g.mu.Unlock()
	g.cancel()
}

// Wait blocks until every game goroutine has returned or ctx ends.
func (g *Registry) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		g.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Instance names this server process: a run doesn't outlive it (D53).
func (g *Registry) Instance() string { return g.cfg.Instance }

// newInstance returns 64 random bits, base64url without padding: 11 characters. It names a
// process, not a secret, so a failed read can't happen in practice: crypto/rand doesn't
// fail on supported platforms (Go 1.24+), and it would crash the program rather than return.
func newInstance() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// newID returns 128 random bits, base64url without padding: 22 characters.
func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
