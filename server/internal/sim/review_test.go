package sim_test

// Tests for the code-review findings on PR #24 (spec 0003 items 7, 15). Written by the main
// session.

import (
	"testing"

	"github.com/vschetko/ship-it/server/internal/sim"
)

func TestACommandAfterTheEndIsAnError(t *testing.T) { // item 7
	g, err := sim.New(loadSample(t, "sample-linear"), samplePipeline("sample-linear"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Advance(g.End()+50, []sim.Command{sim.Rollback(g.End() + 10)}); err == nil {
		t.Fatal("Advance accepted a command stamped after the end")
	}
	if g.Now() != -1 {
		t.Errorf("Now() = %d after a refused Advance, want -1", g.Now())
	}
	evs, err := g.Advance(g.End()+50, nil)
	if err != nil {
		t.Fatal(err)
	}
	if last := evs[len(evs)-1]; last.Kind != sim.EvRunEnded || last.Tick != g.End() {
		t.Errorf("last event %s at %d, want run_ended at %d", last.Kind, last.Tick, g.End())
	}
}

func TestPhaseTwoRunsCompletionsBeforeDrops(t *testing.T) { // item 15: (kind, sequence id)
	// Unit (1 min) and Lint (2 min, flaky) both follow start; the flaky timeout is 0, so Lint's
	// drop check lands at tick 20, the same tick as... Unit's completion at tick 10 is earlier,
	// so build the clash directly: Lint fails at 10 with a 1-minute timeout (drop at 20), and
	// Build (after Unit) completes at 20. Build's completion was scheduled at tick 10 after the
	// drop (Unit completes at 10 after Lint fails, by block order), yet completions come first.
	lvl := sim.Level{
		Name: "clash", RunMinutes: 10, Runners: 3,
		Available: []sim.BlockKind{sim.Lint, sim.Unit, sim.Build, sim.Prod},
		Blocks: map[sim.BlockKind]sim.BlockSpec{
			sim.Lint:  {Minutes: 1, Runners: 1, Flaky: 1000},
			sim.Unit:  {Minutes: 1, Runners: 1},
			sim.Build: {Minutes: 1, Runners: 1},
			sim.Prod:  {Minutes: 1, Runners: 1},
		},
		CommitIntervalMin: 100, CommitIntervalMax: 100,
		FlakyTimeoutMinutes:  1,
		IncidentDelayMinutes: map[sim.BugType]int{}, BugPenalty: map[sim.BugType]int{},
	}
	e := func(a, b string) sim.Edge { return sim.Edge{From: a, To: b} }
	p := sim.Pipeline{Blocks: []sim.BlockKind{sim.Lint, sim.Unit, sim.Build, sim.Prod}, Edges: []sim.Edge{
		e(sim.Start, "lint"), e(sim.Start, "unit"), e("unit", "build"), e("lint", "prod"), e("build", "prod"),
	}}
	g, err := sim.New(lvl, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	evs, err := g.Advance(20, nil)
	if err != nil {
		t.Fatal(err)
	}
	var order []sim.EventKind
	for _, ev := range evs {
		if ev.Tick == 20 && (ev.Kind == sim.EvJobCompleted || ev.Kind == sim.EvCommitDropped) {
			order = append(order, ev.Kind)
		}
	}
	if len(order) != 2 || order[0] != sim.EvJobCompleted || order[1] != sim.EvCommitDropped {
		t.Errorf("tick 20 order = %v, want [job_completed commit_dropped]", order)
	}
}

func TestTheEventLogDoesNotDependOnHowAdvanceIsSplit(t *testing.T) { // sim-auditor F1, ADR 0001
	lvl, pipe := loadSample(t, "sample-linear"), samplePipeline("sample-linear")
	one, _ := sim.New(lvl, pipe, 7)
	two, _ := sim.New(lvl, pipe, 7)
	late := []sim.Command{sim.Rollback(one.End() + 3)}
	if _, err := one.Advance(one.End()+5, late); err == nil {
		t.Fatal("a command after the end was accepted in one call")
	}
	if _, err := two.Advance(two.End(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := two.Advance(two.End()+5, late); err == nil {
		t.Fatal("a command after the end was accepted in a later call")
	}
}

func TestPackageOrdersCannotBeChangedFromOutside(t *testing.T) { // sim-auditor F2
	order := sim.BlockOrder()
	order[0], order[1] = order[1], order[0]
	bugs := sim.BugTypes()
	bugs[0] = "changed"
	if sim.BlockOrder()[0] != sim.Lint || sim.BugTypes()[0] != sim.Style {
		t.Error("editing a returned slice changed the package's order")
	}
}

func TestAGameKeepsItsOwnCopyOfTheLevelAndResult(t *testing.T) { // sim-auditor F3
	lvl, pipe := loadSample(t, "sample-linear"), samplePipeline("sample-linear")
	ref, _ := sim.New(lvl, pipe, 7)
	want, _ := ref.Advance(ref.End(), nil)
	g, _ := sim.New(lvl, pipe, 7)
	lvl.Blocks[sim.Lint] = sim.BlockSpec{Minutes: 9, Runners: 1}
	lvl.BugMix[sim.Logic] = 1000
	got, _ := g.Advance(g.End(), nil)
	if len(got) != len(want) {
		t.Fatalf("editing the level after New changed the run: %d events, want %d", len(got), len(want))
	}
	r, _ := g.Result()
	r.Caught[sim.Lint] = 999
	again, _ := g.Result()
	if again.Caught[sim.Lint] == 999 || got[len(got)-1].Result.Caught[sim.Lint] == 999 {
		t.Error("editing a Result's map changed what Result() or the run_ended event holds")
	}
}
