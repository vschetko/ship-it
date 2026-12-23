package sim_test

// Spec 0003 items 11-13 (keyed streams, fairness), 16 (commit arrivals), 17 (bug mix).

import (
	"fmt"
	"slices"
	"testing"

	"github.com/vschetko/ship-it/server/internal/sim"
)

// randomLevel: a commit every 1-5 game minutes for 60 minutes; a quarter style bugs, a
// quarter logic bugs, half clean commits.
func randomLevel() sim.Level {
	lvl := tinyLevel()
	lvl.RunMinutes = 60
	lvl.Runners = 10
	lvl.CommitIntervalMin = 1
	lvl.CommitIntervalMax = 5
	lvl.BugMix = map[sim.BugType]int{sim.Style: 250, sim.Logic: 250}
	return lvl
}

// arrivals lists "tick commit bug" for every commit_arrived event.
func arrivals(evs []sim.Event) []string {
	out := []string{}
	for _, e := range evs {
		if e.Kind == sim.EvCommitArrived {
			out = append(out, fmt.Sprintf("%d c%d %q", e.Tick, e.Commit, e.Bug))
		}
	}
	return out
}

func TestCommitsArriveFromTickZeroWithGapsInTheIntervalAndNoneAtTheEnd(t *testing.T) { // item 16
	lvl := randomLevel()
	sawOffMinute := false
	minGap, maxGap := sim.Tick(1000), sim.Tick(0)
	for seed := uint64(1); seed <= 60; seed++ {
		evs, _ := play(t, lvl, chain(prod), seed)
		var ticks []sim.Tick
		for _, e := range evs {
			if e.Kind == sim.EvCommitArrived {
				ticks = append(ticks, e.Tick)
				if e.Commit != sim.CommitID(len(ticks)) {
					t.Fatalf("seed %d: commit ids are not 1, 2, 3... in arrival order: got c%d as number %d", seed, e.Commit, len(ticks))
				}
			}
		}
		if len(ticks) == 0 || ticks[0] != 0 {
			t.Fatalf("seed %d: first commit arrives at %v, want tick 0", seed, ticks)
		}
		for i := 1; i < len(ticks); i++ {
			gap := ticks[i] - ticks[i-1]
			if gap < 10 || gap > 50 {
				t.Fatalf("seed %d: gap %d ticks between commits %d and %d, want 10..50 (1..5 game minutes)", seed, gap, i, i+1)
			}
			minGap, maxGap = min(minGap, gap), max(maxGap, gap)
			if gap%10 != 0 {
				sawOffMinute = true
			}
		}
		if last := ticks[len(ticks)-1]; last >= 600 {
			t.Fatalf("seed %d: a commit arrives at tick %d, at or after the end of the run (600)", seed, last)
		}
	}
	if !sawOffMinute {
		t.Error("every gap was a whole number of game minutes; gaps are drawn uniformly in ticks (D22)")
	}
	if minGap > 12 || maxGap < 48 {
		t.Errorf("gaps seen span %d..%d ticks over 60 seeds, want the whole 10..50 range to be used", minGap, maxGap)
	}
}

func TestBugsFollowTheBugMix(t *testing.T) { // item 17
	lvl := randomLevel()
	counts := map[sim.BugType]int{}
	total := 0
	for seed := uint64(1); seed <= 200; seed++ {
		evs, _ := play(t, lvl, chain(prod), seed)
		for _, e := range evs {
			if e.Kind != sim.EvCommitArrived {
				continue
			}
			total++
			counts[e.Bug]++
		}
	}
	for bug := range counts {
		if bug != "" && bug != sim.Style && bug != sim.Logic {
			t.Errorf("commit with bug %q, but the bug mix only has style and logic", bug)
		}
	}
	// Expected 250 / 250 / 500 per thousand, over about 4000 commits: allow 50 either way.
	for bug, want := range map[sim.BugType]int{sim.Style: 250, sim.Logic: 250, "": 500} {
		got := counts[bug] * 1000 / total
		if got < want-50 || got > want+50 {
			t.Errorf("bug %q on %d per thousand of %d commits, want about %d", bug, got, total, want)
		}
	}
}

func TestCommitsAreTheSameWhateverThePipelineAndCommands(t *testing.T) { // items 11, 12
	lvl := randomLevel()
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Flaky = 500; b.Catch = map[sim.BugType]int{sim.Style: 500} })
	setBlock(&lvl, unit, func(b *sim.BlockSpec) { b.Catch = map[sim.BugType]int{sim.Logic: 500} })
	lvl.IncidentDelayMinutes[sim.Logic] = 1

	for seed := uint64(1); seed <= 12; seed++ {
		a, _ := play(t, lvl, chain(prod), seed)
		b, _ := play(t, lvl, chain(lint, unit, prod), seed,
			sim.Rollback(100), sim.Retry(130, sim.JobID{Commit: 2, Block: lint}), sim.Rollback(300), sim.Rollback(301))
		c, _, _ := drive(t, lvl, chain(unit, lint, prod), seed, policyRecover)
		want := arrivals(a)
		if len(want) < 5 {
			t.Fatalf("seed %d: only %d commits", seed, len(want))
		}
		eq(t, fmt.Sprintf("seed %d: commits with a different pipeline and a command log", seed), arrivals(b), want)
		eq(t, fmt.Sprintf("seed %d: commits with another pipeline and a policy", seed), arrivals(c), want)
	}
}

func TestSameSeedSameCommitsDifferentSeedsDiffer(t *testing.T) { // items 11, 12
	lvl := randomLevel()
	a1, _ := play(t, lvl, chain(prod), 1)
	a2, _ := play(t, lvl, chain(prod), 1)
	b, _ := play(t, lvl, chain(prod), 2)
	eq(t, "seed 1 twice", arrivals(a2), arrivals(a1))
	if slices.Equal(arrivals(a1), arrivals(b)) {
		t.Errorf("seeds 1 and 2 produce the same commits: %v", arrivals(a1))
	}
}

// outcomes maps each commit to what its first attempt of the block did.
func outcomes(evs []sim.Event, block sim.BlockKind) map[sim.CommitID]string {
	out := map[sim.CommitID]string{}
	for _, e := range evs {
		if e.Block != block || e.Attempt != 1 {
			continue
		}
		switch e.Kind {
		case sim.EvJobFailed:
			out[e.Commit] = "failed"
		case sim.EvJobCompleted:
			out[e.Commit] = "passed"
		}
	}
	for _, e := range evs {
		if e.Kind == sim.EvCommitRejected && e.Block == block {
			out[e.Commit] = "caught"
		}
	}
	return out
}

func TestAJobAttemptHasTheSameOutcomeInAnyPipelineThatRunsIt(t *testing.T) { // item 13
	lvl := tinyLevel()
	lvl.RunMinutes = 60
	lvl.Runners = 20
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 1000}
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Flaky = 400; b.Catch = map[sim.BugType]int{sim.Logic: 400} })
	setBlock(&lvl, unit, func(b *sim.BlockSpec) { b.Flaky = 200; b.Catch = map[sim.BugType]int{sim.Logic: 300} })

	seen := map[string]int{}
	for seed := uint64(1); seed <= 30; seed++ {
		a, _ := play(t, lvl, chain(lint, prod), seed)
		b, _ := play(t, lvl, chain(unit, lint, prod), seed) // lint runs later, after another block
		oa, ob := outcomes(a, lint), outcomes(b, lint)
		for commit, out := range oa {
			other, ran := ob[commit]
			if !ran {
				continue // commit never reached lint in the second pipeline
			}
			seen[out]++
			if other != out {
				t.Errorf("seed %d commit %d: lint attempt 1 was %q in one pipeline and %q in another", seed, commit, out, other)
			}
		}
	}
	for _, out := range []string{"failed", "caught", "passed"} {
		if seen[out] == 0 {
			t.Errorf("no commit compared with outcome %q: the test would prove nothing (seen %v)", out, seen)
		}
	}
}

func TestARetryRollsAgainSoItCanSucceedAfterAFailure(t *testing.T) { // item 25 "fresh rolls", items 11, 13
	lvl := tinyLevel()
	lvl.RunMinutes = 30
	lvl.Runners = 10
	lvl.FlakyTimeoutMinutes = 5
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Flaky = 500 })
	found := false
	for seed := uint64(1); seed <= 60 && !found; seed++ {
		evs, _, _ := drive(t, lvl, chain(lint, prod), seed, policyRetry)
		o1 := map[sim.CommitID]bool{}
		for _, e := range evs {
			if e.Kind == sim.EvJobFailed && e.Attempt == 1 {
				o1[e.Commit] = true
			}
			if e.Kind == sim.EvJobCompleted && e.Block == lint && e.Attempt == 2 && o1[e.Commit] {
				found = true
			}
		}
	}
	if !found {
		t.Error("no lint job failed at attempt 1 and then completed at attempt 2 over 60 seeds: retries must roll fresh")
	}
}
