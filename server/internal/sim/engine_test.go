package sim_test

// Spec 0003 items 5-10, 28-29: the engine API.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/sim"
)

func TestEngineVersionStartsAtOne(t *testing.T) { // item 10
	if sim.EngineVersion != 1 {
		t.Errorf("sim.EngineVersion = %d, want 1", sim.EngineVersion)
	}
}

func TestNewAcceptsRunnablePipelines(t *testing.T) { // items 5, 6
	diamond := graph([]sim.BlockKind{lint, unit, integ, build, prod},
		ed(startNode, lint), ed(lint, unit), ed(lint, integ), ed(unit, build), ed(integ, build), ed(build, prod))
	for name, p := range map[string]sim.Pipeline{
		"linear":  chain(lint, unit, build, prod),
		"prod":    chain(prod),
		"diamond": diamond,
	} {
		if _, err := sim.New(tinyLevel(), p, 1); err != nil {
			t.Errorf("New(%s) refused a runnable pipeline: %v", name, err)
		}
	}
}

func TestNewDoesNotEnforceGameRules(t *testing.T) { // item 6: Build before deploy etc. is the validator's
	lvl := tinyLevel()
	lvl.Required = []sim.BlockKind{sim.Build, sim.Prod}
	if _, err := sim.New(lvl, chain(prod), 1); err != nil {
		t.Errorf("New refused a pipeline without a required block, which is the validator's job: %v", err)
	}
	if _, err := sim.New(lvl, chain(canary, prod), 1); err != nil {
		t.Errorf("New refused a Canary placement, which is the validator's job: %v", err)
	}
}

func TestNewRefusesPipelinesTheEngineCannotRun(t *testing.T) { // item 6
	noSecurity := tinyLevel()
	noSecurity.Available = []sim.BlockKind{lint, unit, integ, build, canary, prod}
	delete(noSecurity.Blocks, secur)

	bigJob := tinyLevel()
	setBlock(&bigJob, integ, func(b *sim.BlockSpec) { b.Runners = 3 }) // pool is 2

	cases := []struct {
		name  string
		level sim.Level
		pipe  sim.Pipeline
		cause string // lower-case text the error must name
	}{
		{"cycle", tinyLevel(), graph([]sim.BlockKind{lint, unit, prod},
			ed(startNode, lint), ed(lint, unit), ed(unit, lint), ed(unit, prod)), "cycle"},
		{"no start", tinyLevel(), graph([]sim.BlockKind{lint, prod}, ed(lint, prod)), "start"},
		{"no prod", tinyLevel(), graph([]sim.BlockKind{lint}, ed(startNode, lint)), "prod"},
		{"prod twice", tinyLevel(), graph([]sim.BlockKind{lint, prod, prod},
			ed(startNode, lint), ed(lint, prod)), "prod"},
		{"unknown block kind", tinyLevel(), graph([]sim.BlockKind{"teleport", prod},
			ed(startNode, "teleport"), ed("teleport", prod)), "teleport"},
		{"block the level does not make available", noSecurity, chain(secur, prod), "security"},
		{"same block kind twice", tinyLevel(), graph([]sim.BlockKind{lint, lint, prod},
			ed(startNode, lint), ed(lint, prod)), "lint"},
		{"block not on a path from start", tinyLevel(), graph([]sim.BlockKind{lint, unit, prod},
			ed(startNode, lint), ed(lint, prod)), "unit"},
		{"block that cannot reach prod", tinyLevel(), graph([]sim.BlockKind{lint, unit, prod},
			ed(startNode, lint), ed(lint, prod), ed(startNode, unit)), "unit"},
		{"block needing more runners than the pool", bigJob, chain(integ, prod), "integration"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, err := sim.New(c.level, c.pipe, 1)
			if err == nil {
				t.Fatalf("New accepted the pipeline (game %v), want an error naming %q", g != nil, c.cause)
			}
			if !strings.Contains(strings.ToLower(err.Error()), c.cause) {
				t.Errorf("error %q does not name the cause %q", err, c.cause)
			}
		})
	}
}

func TestAdvanceReturnsErrorAndChangesNothing(t *testing.T) { // item 7
	lvl := tinyLevel()
	p := chain(lint, prod)

	// Reference: Advance(50), then Advance(100), no errors in between.
	ref, err := sim.New(lvl, p, 7)
	if err != nil {
		t.Fatal(err)
	}
	e1, err := ref.Advance(50, nil)
	if err != nil {
		t.Fatal(err)
	}
	e2, err := ref.Advance(100, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := append(e1, e2...)

	bad := []struct {
		name string
		to   sim.Tick
		cmds []sim.Command
	}{
		{"to before the current tick", 40, nil},
		{"command at the current tick", 60, []sim.Command{sim.Rollback(50)}},
		{"command before the current tick", 60, []sim.Command{sim.Rollback(45)}},
		{"command after to", 60, []sim.Command{sim.Rollback(70)}},
		{"a good command next to a bad one", 60, []sim.Command{sim.Rollback(55), sim.Rollback(61)}},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			g, err := sim.New(lvl, p, 7)
			if err != nil {
				t.Fatal(err)
			}
			got, err := g.Advance(50, nil)
			if err != nil {
				t.Fatal(err)
			}
			if g.Now() != 50 {
				t.Fatalf("Now() = %d after Advance(50), want 50", g.Now())
			}
			evs, err := g.Advance(c.to, c.cmds)
			if err == nil {
				t.Fatalf("Advance(%d, %v) succeeded, want an error", c.to, c.cmds)
			}
			if len(evs) != 0 {
				t.Errorf("failed Advance returned %d events, want none", len(evs))
			}
			if g.Now() != 50 {
				t.Errorf("failed Advance moved Now() to %d, want 50 (changes nothing)", g.Now())
			}
			rest, err := g.Advance(100, nil)
			if err != nil {
				t.Fatalf("Advance(100) after the failed call: %v", err)
			}
			got = append(got, rest...)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want)
			if string(a) != string(b) {
				t.Errorf("events after a failed Advance differ from the run without it")
			}
		})
	}
}

func TestNowAndEnd(t *testing.T) { // contract: Now is -1 before the first Advance
	lvl := tinyLevel()
	lvl.RunMinutes = 7
	g, err := sim.New(lvl, chain(prod), 1)
	if err != nil {
		t.Fatal(err)
	}
	if g.Now() != -1 {
		t.Errorf("Now() before the first Advance = %d, want -1", g.Now())
	}
	if g.End() != 70 {
		t.Errorf("End() = %d, want RunMinutes x 10 = 70", g.End())
	}
	if _, err := g.Advance(0, nil); err != nil {
		t.Fatal(err)
	}
	if g.Now() != 0 {
		t.Errorf("Now() after Advance(0) = %d, want 0", g.Now())
	}
}

func TestResultIsAvailableOnlyOnceTheRunHasEnded(t *testing.T) { // item 8
	g, err := sim.New(tinyLevel(), chain(prod), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Result(); ok {
		t.Error("Result() ok before any Advance")
	}
	if _, err := g.Advance(g.End()-1, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Result(); ok {
		t.Error("Result() ok at the last tick before the end, want false until run_ended")
	}
	evs, err := g.Advance(g.End(), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, ok := g.Result()
	if !ok {
		t.Fatal("Result() not ok after the run ended")
	}
	if len(evs) == 0 {
		t.Fatal("Advance(End) returned no events")
	}
	last := evs[len(evs)-1]
	if last.Kind != sim.EvRunEnded || last.Tick != g.End() || last.Result == nil {
		t.Fatalf("last event = %s with result %v, want run_ended at tick %d carrying the result", fmtEv(last), last.Result, g.End())
	}
	a, _ := json.Marshal(*last.Result)
	b, _ := json.Marshal(res)
	if string(a) != string(b) {
		t.Errorf("run_ended result %s differs from Result() %s", a, b)
	}
}

func TestAdvancePastTheEndStopsAtTheEnd(t *testing.T) { // contract: to > End processes up to End
	g, err := sim.New(tinyLevel(), chain(prod), 1)
	if err != nil {
		t.Fatal(err)
	}
	evs, err := g.Advance(g.End()+500, nil)
	if err != nil {
		t.Fatalf("Advance(End+500): %v", err)
	}
	if len(evs) == 0 {
		t.Fatal("Advance(End+500) returned no events")
	}
	last := evs[len(evs)-1]
	if last.Kind != sim.EvRunEnded || last.Tick != g.End() {
		t.Errorf("last event = %s, want run_ended at the End tick %d", fmtEv(last), g.End())
	}
	if _, err := g.Advance(g.End()+600, nil); err == nil {
		t.Error("Advance after the run ended succeeded, want an error")
	}
}

func TestEventsHaveSequenceNumbersFromOneAndNondecreasingTicks(t *testing.T) { // item 29
	lvl := tinyLevel()
	g, err := sim.New(lvl, chain(lint, unit, prod), 3)
	if err != nil {
		t.Fatal(err)
	}
	var all []sim.Event
	for _, to := range []sim.Tick{25, 60, g.End()} { // several Advance calls: one sequence per game
		evs, err := g.Advance(to, nil)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, evs...)
	}
	if len(all) == 0 {
		t.Fatal("no events")
	}
	for i, e := range all {
		if e.Seq != uint64(i+1) {
			t.Fatalf("event %d (%s) has Seq %d, want %d: sequence numbers count from 1 per game without gaps", i, fmtEv(e), e.Seq, i+1)
		}
		if i > 0 && e.Tick < all[i-1].Tick {
			t.Fatalf("event %d (%s) is before the previous event (tick %d)", i, fmtEv(e), all[i-1].Tick)
		}
	}
	for _, e := range all {
		if e.Kind == sim.EvRunEnded && e.Seq != all[len(all)-1].Seq {
			t.Errorf("run_ended is not the last event")
		}
	}
}

func TestEventJSONHasAFixedFieldOrder(t *testing.T) { // item 29, field order from the contract's struct tags
	cases := []struct {
		ev   sim.Event
		want string
	}{
		{sim.Event{Seq: 1, Tick: 0, Kind: sim.EvCommitArrived, Commit: 1, Bug: sim.Logic},
			`{"seq":1,"tick":0,"kind":"commit_arrived","commit":1,"bug":"logic"}`},
		{sim.Event{Seq: 7, Tick: 30, Kind: sim.EvJobStarted, Commit: 2, Block: lint, Attempt: 1},
			`{"seq":7,"tick":30,"kind":"job_started","commit":2,"block":"lint","attempt":1}`},
		{sim.Event{Seq: 9, Tick: 41, Kind: sim.EvCommandRejected, Reason: "nothing to roll back"},
			`{"seq":9,"tick":41,"kind":"command_rejected","reason":"nothing to roll back"}`},
	}
	for _, c := range cases {
		got, err := json.Marshal(c.ev)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != c.want {
			t.Errorf("JSON of %s:\n got  %s\n want %s", c.ev.Kind, got, c.want)
		}
	}
}
