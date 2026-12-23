package sim_test

// Shared helpers for the sim tests (spec 0003). The API they use is the one fixed in the
// slice's contract: sim.New, Advance, Result, the Event and Result types.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// Short names for block kinds, so tables of expected values stay readable.
const (
	lint   = sim.Lint
	unit   = sim.Unit
	integ  = sim.Integration
	build  = sim.Build
	secur  = sim.Security
	canary = sim.Canary
	prod   = sim.Prod
)

var startNode = sim.BlockKind(sim.Start)

// ed makes an edge between two nodes; use startNode for the commit.
func ed(from, to sim.BlockKind) sim.Edge { return sim.Edge{From: string(from), To: string(to)} }

// chain is start -> k1 -> k2 -> ... in the order given.
func chain(kinds ...sim.BlockKind) sim.Pipeline {
	p := sim.Pipeline{Blocks: slices.Clone(kinds)}
	prev := startNode
	for _, k := range kinds {
		p.Edges = append(p.Edges, ed(prev, k))
		prev = k
	}
	return p
}

// graph is a pipeline from an explicit block list and edge list.
func graph(blocks []sim.BlockKind, edges ...sim.Edge) sim.Pipeline {
	return sim.Pipeline{Blocks: slices.Clone(blocks), Edges: edges}
}

// tinyLevel is a level for rule tests: every block is 1 game minute and 1 runner, no block
// catches or flakes, no bugs, a pool of 2 runners, a commit every game minute, a 10-minute
// run, no incident delay, no penalties. Tests change only what they are about.
func tinyLevel() sim.Level {
	blocks := map[sim.BlockKind]sim.BlockSpec{}
	for _, k := range sim.BlockOrder {
		blocks[k] = sim.BlockSpec{Minutes: 1, Runners: 1}
	}
	delays := map[sim.BugType]int{}
	penalty := map[sim.BugType]int{}
	for _, b := range sim.BugTypes {
		delays[b] = 0
		penalty[b] = 0
	}
	return sim.Level{
		Name:                     "tiny",
		Brief:                    "A tiny level for rule tests.",
		RunMinutes:               10,
		Runners:                  2,
		Available:                slices.Clone(sim.BlockOrder),
		Required:                 []sim.BlockKind{sim.Prod},
		Blocks:                   blocks,
		CommitIntervalMin:        1,
		CommitIntervalMax:        1,
		BugMix:                   map[sim.BugType]int{},
		FlakyTimeoutMinutes:      3,
		IncidentDelayMinutes:     delays,
		DeployPoints:             10,
		BugPenalty:               penalty,
		DowntimePenaltyPerMinute: 0,
		StarThresholds:           [3]int{10, 20, 30},
	}
}

// setBlock changes one block of a level.
func setBlock(l *sim.Level, k sim.BlockKind, f func(*sim.BlockSpec)) {
	b := l.Blocks[k]
	f(&b)
	l.Blocks[k] = b
}

// oneCommit makes the level produce a single commit: the first at tick 0, the second far
// after the end of the run (item 16).
func oneCommit(l *sim.Level) {
	l.CommitIntervalMin = 1000
	l.CommitIntervalMax = 1000
}

// play runs a whole game in one Advance call, with the given command log.
func play(t *testing.T, lvl sim.Level, p sim.Pipeline, seed uint64, cmds ...sim.Command) ([]sim.Event, sim.Result) {
	t.Helper()
	g, err := sim.New(lvl, p, seed)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}
	evs, err := g.Advance(g.End(), cmds)
	if err != nil {
		t.Fatalf("Advance(End): %v", err)
	}
	res, ok := g.Result()
	if !ok {
		t.Fatalf("Result() reported the run as not ended after Advance(End)")
	}
	return evs, res
}

// fmtEv renders an event as one string with only the fields the spec settles: the tick and
// kind; the commit; for job events the block and attempt; for commit_rejected the block;
// for incident events the incident id.
func fmtEv(e sim.Event) string {
	s := fmt.Sprintf("%d %s", e.Tick, e.Kind)
	switch e.Kind {
	case sim.EvJobQueued, sim.EvJobStarted, sim.EvJobCompleted, sim.EvJobFailed, sim.EvJobCancelled:
		s += fmt.Sprintf(" c%d %s #%d", e.Commit, e.Block, e.Attempt)
	case sim.EvCommitArrived, sim.EvCommitDeployed, sim.EvCommitDropped:
		s += fmt.Sprintf(" c%d", e.Commit)
	case sim.EvCommitRejected:
		s += fmt.Sprintf(" c%d %s", e.Commit, e.Block)
	case sim.EvIncidentStarted, sim.EvIncidentResolved:
		s += fmt.Sprintf(" i%d", e.Incident)
	}
	return s
}

// trace lists the events of the given kinds (all kinds when none are given), in order.
func trace(evs []sim.Event, kinds ...sim.EventKind) []string {
	out := []string{}
	for _, e := range evs {
		if len(kinds) == 0 || slices.Contains(kinds, e.Kind) {
			out = append(out, fmtEv(e))
		}
	}
	return out
}

// eq fails when two string lists differ.
func eq(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %s\n want %s", what, strings.Join(got, " | "), strings.Join(want, " | "))
	}
}

// eqSet is eq ignoring order (for events that share a tick and a phase).
func eqSet(t *testing.T, what string, got, want []string) {
	t.Helper()
	g, w := slices.Clone(got), slices.Clone(want)
	slices.Sort(g)
	slices.Sort(w)
	eq(t, what, g, w)
}

// at returns the events stamped with tick.
func at(evs []sim.Event, tick sim.Tick) []sim.Event {
	out := []sim.Event{}
	for _, e := range evs {
		if e.Tick == tick {
			out = append(out, e)
		}
	}
	return out
}

// firstIndex is the index of the first event of the kind, or -1.
func firstIndex(evs []sim.Event, kind sim.EventKind) int {
	return slices.IndexFunc(evs, func(e sim.Event) bool { return e.Kind == kind })
}

// wantInt checks an integer DORA metric that must be present.
func wantInt(t *testing.T, what string, got *int, want int) {
	t.Helper()
	if got == nil {
		t.Errorf("%s = none, want %d", what, want)
		return
	}
	if *got != want {
		t.Errorf("%s = %d, want %d", what, *got, want)
	}
}

// wantNone checks a DORA metric that must be "none".
func wantNone(t *testing.T, what string, got *int) {
	t.Helper()
	if got != nil {
		t.Errorf("%s = %d, want none", what, *got)
	}
}

// ---- command policies, driven tick by tick ----

// A policy reacts to the events of one tick with commands stamped for the next tick.
type policy struct {
	name  string
	react func(tick sim.Tick, evs []sim.Event) []sim.Command
}

var (
	policyNone = policy{"none", func(sim.Tick, []sim.Event) []sim.Command { return nil }}

	// policyRetry retries every job_failed at the next tick.
	policyRetry = policy{"retry", func(tick sim.Tick, evs []sim.Event) []sim.Command {
		var cmds []sim.Command
		for _, e := range evs {
			if e.Kind == sim.EvJobFailed {
				cmds = append(cmds, sim.Retry(tick+1, sim.JobID{Commit: e.Commit, Block: e.Block}))
			}
		}
		return cmds
	}}

	// policyRollback rolls back on every incident_started at the next tick.
	policyRollback = policy{"rollback", func(tick sim.Tick, evs []sim.Event) []sim.Command {
		var cmds []sim.Command
		for _, e := range evs {
			if e.Kind == sim.EvIncidentStarted {
				cmds = append(cmds, sim.Rollback(tick+1))
			}
		}
		return cmds
	}}

	// policyRecover does both: it is the golden-file policy (spec item 33).
	policyRecover = policy{"recover", func(tick sim.Tick, evs []sim.Event) []sim.Command {
		return append(policyRetry.react(tick, evs), policyRollback.react(tick, evs)...)
	}}
)

// drive plays a game one tick at a time with Advance(t, cmds), asking the policy for the
// commands of the next tick. It returns the events, the result and the command log.
func drive(t *testing.T, lvl sim.Level, p sim.Pipeline, seed uint64, pol policy) ([]sim.Event, sim.Result, []sim.Command) {
	t.Helper()
	g, err := sim.New(lvl, p, seed)
	if err != nil {
		t.Fatalf("sim.New(seed %d): %v", seed, err)
	}
	var (
		all     []sim.Event
		log     []sim.Command
		pending []sim.Command
	)
	for tick := sim.Tick(0); tick <= g.End(); tick++ {
		evs, err := g.Advance(tick, pending)
		if err != nil {
			t.Fatalf("Advance(%d) with %d commands, seed %d: %v", tick, len(pending), seed, err)
		}
		all = append(all, evs...)
		pending = nil
		if tick+1 < g.End() {
			pending = pol.react(tick, evs)
			log = append(log, pending...)
		}
	}
	res, ok := g.Result()
	if !ok {
		t.Fatalf("Result() = not ended after Advance(End), seed %d", seed)
	}
	return all, res, log
}

// ---- sample levels ----

var sampleNames = []string{"sample-linear", "sample-parallel"}

func loadSample(t *testing.T, name string) sim.Level {
	t.Helper()
	lvl, err := level.Load(filepath.Join("..", "..", "..", "levels", "samples", name+".yaml"))
	if err != nil {
		t.Fatalf("level.Load(%s): %v", name, err)
	}
	return lvl
}

// samplePipeline is the pipeline each sample's brief describes (contract).
func samplePipeline(name string) sim.Pipeline {
	switch name {
	case "sample-linear":
		return chain(lint, unit, build, prod)
	case "sample-parallel":
		return graph([]sim.BlockKind{lint, unit, integ, secur, build, canary, prod},
			ed(startNode, lint),
			ed(lint, unit), ed(lint, integ), ed(lint, secur),
			ed(unit, build), ed(integ, build), ed(secur, build),
			ed(build, canary), ed(canary, prod),
		)
	}
	panic("unknown sample " + name)
}
