package bot_test

// Spec 0004 items 1-6: the bot. Rule tests on tiny levels written in Go with rates of 0 or
// 1000, so every expected command follows from the spec. 1 game minute = 10 ticks.
//
// Timing the spec settles (item 4, and Policy's doc in item 1): a reaction "at t + d" is a
// command stamped t + d. A command applies at its tick before that tick's completions, so a
// rollback stamped T acts on the deploys that landed at ticks before T.

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/vschetko/ship-it/server/internal/bot"
	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

const (
	lint  = sim.Lint
	unit  = sim.Unit
	build = sim.Build
	prod  = sim.Prod
)

func ed(from, to sim.BlockKind) sim.Edge { return sim.Edge{From: string(from), To: string(to)} }

func chain(kinds ...sim.BlockKind) sim.Pipeline {
	p := sim.Pipeline{Blocks: slices.Clone(kinds)}
	prev := sim.BlockKind(sim.Start)
	for _, k := range kinds {
		p.Edges = append(p.Edges, ed(prev, k))
		prev = k
	}
	return p
}

// tinyLevel: every block is 1 game minute and 1 runner, nothing catches or flakes, no bugs, a
// pool of 2 runners, a commit every game minute, a 10-minute run (End = tick 100), no
// incident delay, no penalties.
func tinyLevel() sim.Level {
	blocks := map[sim.BlockKind]sim.BlockSpec{}
	for _, k := range sim.BlockOrder() {
		blocks[k] = sim.BlockSpec{Minutes: 1, Runners: 1}
	}
	delays := map[sim.BugType]int{}
	penalty := map[sim.BugType]int{}
	for _, b := range sim.BugTypes() {
		delays[b] = 0
		penalty[b] = 0
	}
	return sim.Level{
		Name:                     "tiny",
		Brief:                    "A tiny level for bot tests.",
		RunMinutes:               10,
		Runners:                  2,
		Available:                sim.BlockOrder(),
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

const endTick = sim.Tick(100) // tinyLevel's End: 10 minutes

func setBlock(l *sim.Level, k sim.BlockKind, f func(*sim.BlockSpec)) {
	b := l.Blocks[k]
	f(&b)
	l.Blocks[k] = b
}

// flakyLevel: one commit at tick 0; lint always fails (flaky 1000), takes 1 minute.
func flakyLevel() sim.Level {
	lvl := tinyLevel()
	lvl.CommitIntervalMin, lvl.CommitIntervalMax = 1000, 1000 // a single commit
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Flaky = 1000 })
	return lvl
}

// buggyLevel: a commit every minute, each with a logic bug; prod takes 1 minute, so commit k
// (arriving at 10(k-1)) deploys at 10k; an incident starts 2 minutes (20 ticks) after a deploy.
func buggyLevel() sim.Level {
	lvl := tinyLevel()
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 1000}
	lvl.IncidentDelayMinutes[sim.Logic] = 2
	return lvl
}

func mustPlay(t *testing.T, lvl sim.Level, p sim.Pipeline, seed uint64, pol bot.Policy) bot.Run {
	t.Helper()
	run, err := bot.Play(lvl, p, seed, pol)
	if err != nil {
		t.Fatalf("Play(seed %d): %v", seed, err)
	}
	return run
}

func retry(at sim.Tick, commit sim.CommitID, b sim.BlockKind) sim.Command {
	return sim.Retry(at, sim.JobID{Commit: commit, Block: b})
}

func rollbacks(at sim.Tick, n int) []sim.Command {
	out := []sim.Command{}
	for range n {
		out = append(out, sim.Rollback(at))
	}
	return out
}

func count(evs []sim.Event, kind sim.EventKind) int {
	n := 0
	for _, e := range evs {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

func wantCommands(t *testing.T, what string, got, want []sim.Command) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %+v\n want %+v", what, got, want)
	}
}

// ---- item 3: Idle ----

func TestIdleSendsNoCommands(t *testing.T) { // item 3
	lvl := buggyLevel()
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Flaky = 1000 })
	run := mustPlay(t, lvl, chain(lint, prod), 1, bot.Idle())
	wantCommands(t, "Idle's command log", run.Commands, nil)
	if count(run.Events, sim.EvJobFailed) == 0 {
		t.Errorf("the level has flaky lint jobs, so the run must hold failures that Idle ignores")
	}
	if n := count(run.Events, sim.EvRetry) + count(run.Events, sim.EvRollback) + count(run.Events, sim.EvCommandRejected); n != 0 {
		t.Errorf("Idle's run has %d retry, rollback and command_rejected events, want 0", n)
	}
}

// ---- item 1: Run and Play ----

func TestPlayReturnsTheSeedTheEventsAndTheResult(t *testing.T) { // item 1
	run := mustPlay(t, buggyLevel(), chain(prod), 42, bot.Idle())
	if run.Seed != 42 {
		t.Errorf("Run.Seed = %d, want 42", run.Seed)
	}
	if len(run.Events) == 0 || run.Events[len(run.Events)-1].Kind != sim.EvRunEnded {
		t.Fatalf("Run.Events must end with run_ended")
	}
	if got := run.Events[len(run.Events)-1].Result; got == nil || !reflect.DeepEqual(*got, run.Result) {
		t.Errorf("Run.Result = %+v, want the result carried by run_ended (%+v)", run.Result, got)
	}
	// the first event is the first commit at tick 0
	if e := run.Events[0]; e.Tick != 0 || e.Kind != sim.EvCommitArrived {
		t.Errorf("first event = %+v, want commit_arrived at tick 0", e)
	}
}

func TestRunMarshalsToJSONWithSeedCommandsEventsResultInThatOrder(t *testing.T) { // item 1, item 5
	run := mustPlay(t, flakyLevel(), chain(lint, prod), 3, bot.Attentive(5))
	b, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	idx := []int{}
	for _, key := range []string{`"seed":`, `"commands":`, `"events":`, `"result":`} {
		i := bytes.Index(b, []byte(key))
		if i < 0 {
			t.Fatalf("JSON %.200s has no %s", b, key)
		}
		idx = append(idx, i)
	}
	if !slices.IsSorted(idx) {
		t.Errorf("JSON keys are not in the order seed, commands, events, result: %v", idx)
	}
}

type recorder struct {
	calls  []sim.Tick
	events [][]sim.Event
}

func (r *recorder) Decide(now sim.Tick, events []sim.Event) []sim.Command {
	r.calls = append(r.calls, now)
	r.events = append(r.events, slices.Clone(events))
	return nil
}

func TestPlayCallsDecideAfterEveryTickIncludingTheEndWithThatTicksEvents(t *testing.T) { // item 1, item 2
	rec := &recorder{}
	run := mustPlay(t, buggyLevel(), chain(prod), 1, rec)
	if len(rec.calls) != int(endTick)+1 {
		t.Fatalf("Decide was called %d times, want %d (ticks 0 to End, also ticks with no events)", len(rec.calls), endTick+1)
	}
	var all []sim.Event
	for i, now := range rec.calls {
		if now != sim.Tick(i) {
			t.Fatalf("call %d has now = %d, want %d", i, now, i)
		}
		for _, e := range rec.events[i] {
			if e.Tick != now {
				t.Errorf("Decide(%d) got an event of tick %d", now, e.Tick)
			}
		}
		all = append(all, rec.events[i]...)
	}
	if !reflect.DeepEqual(all, run.Events) {
		t.Errorf("the events given to Decide, joined, differ from Run.Events (%d vs %d events)", len(all), len(run.Events))
	}
	if len(rec.events[3]) != 0 {
		t.Errorf("tick 3 has no events in this level (the first deploy is at 10), Decide got %d", len(rec.events[3]))
	}
}

// ---- item 2: errors and the command log ----

type funcPolicy func(now sim.Tick, events []sim.Event) []sim.Command

func (f funcPolicy) Decide(now sim.Tick, events []sim.Event) []sim.Command { return f(now, events) }

func TestPlayErrorsWhenSimNewRefusesThePipeline(t *testing.T) { // item 2
	_, err := bot.Play(tinyLevel(), sim.Pipeline{}, 1, bot.Idle()) // no start, no prod
	if err == nil {
		t.Fatal("Play accepted a pipeline with no start and no prod")
	}
	_, cause := sim.New(tinyLevel(), sim.Pipeline{}, 1)
	if cause != nil && !bytes.Contains([]byte(err.Error()), []byte(cause.Error())) {
		t.Errorf("error %q does not carry sim.New's cause %q", err, cause)
	}
}

func TestPlayErrorsWhenACommandIsNotAfterNow(t *testing.T) { // item 2
	for _, c := range []struct {
		name string
		now  sim.Tick
		at   func(now sim.Tick) sim.Tick
	}{
		{"at now, at tick 0", 0, func(n sim.Tick) sim.Tick { return n }},
		{"at now, later", 5, func(n sim.Tick) sim.Tick { return n }},
		{"before now", 5, func(n sim.Tick) sim.Tick { return n - 1 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			pol := funcPolicy(func(now sim.Tick, _ []sim.Event) []sim.Command {
				if now == c.now {
					return []sim.Command{sim.Rollback(c.at(now))}
				}
				return nil
			})
			if _, err := bot.Play(buggyLevel(), chain(prod), 1, pol); err == nil {
				t.Errorf("Play accepted a command stamped %d returned by Decide(%d)", c.at(c.now), c.now)
			}
		})
	}
}

func TestPlayDropsCommandsStampedAfterTheEndWithoutErrorAndWithoutLoggingThem(t *testing.T) { // item 2
	pol := funcPolicy(func(now sim.Tick, _ []sim.Event) []sim.Command { return []sim.Command{sim.Rollback(now + 1)} })
	run, err := bot.Play(buggyLevel(), chain(prod), 1, pol)
	if err != nil {
		t.Fatalf("Play: %v", err)
	}
	if len(run.Commands) != int(endTick) {
		t.Fatalf("%d commands logged, want %d (stamped 1 to End; the one stamped End+1 is dropped)", len(run.Commands), endTick)
	}
	if first, last := run.Commands[0].Tick, run.Commands[len(run.Commands)-1].Tick; first != 1 || last != endTick {
		t.Errorf("logged command ticks run from %d to %d, want 1 to %d", first, last, endTick)
	}
}

func TestPlayLogsCommandsInTickOrderThenTheOrderDecideReturnedThem(t *testing.T) { // item 1: Run.Commands
	pol := funcPolicy(func(now sim.Tick, _ []sim.Event) []sim.Command {
		switch now {
		case 0:
			return []sim.Command{sim.Rollback(7), retry(3, 1, lint), sim.Rollback(5)}
		case 1:
			return []sim.Command{retry(5, 1, lint)}
		}
		return nil
	})
	run := mustPlay(t, buggyLevel(), chain(prod), 1, pol)
	wantCommands(t, "command log", run.Commands, []sim.Command{
		retry(3, 1, lint), sim.Rollback(5), retry(5, 1, lint), sim.Rollback(7),
	})
	// they are applied at their ticks: none can act here (no failed job; no deploy before 10)
	rej := []sim.Tick{}
	for _, e := range run.Events {
		if e.Kind == sim.EvCommandRejected {
			rej = append(rej, e.Tick)
		}
	}
	if want := []sim.Tick{3, 5, 5, 7}; !slices.Equal(rej, want) {
		t.Errorf("command_rejected at ticks %v, want %v", rej, want)
	}
}

// ---- item 4: Attentive ----

func TestAttentivePanicsWhenTheDelayIsBelowOne(t *testing.T) { // item 1: delay >= 1
	for _, d := range []sim.Tick{0, -1} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Attentive(%d) did not panic", d)
				}
			}()
			bot.Attentive(d)
		}()
	}
	bot.Attentive(1) // must not panic
}

func TestAttentiveRetriesAFailedJobAtFailurePlusDelay(t *testing.T) { // item 4
	// One commit at tick 0. Lint always fails: attempt 1 runs 0..10, a retry stamped T starts
	// the next attempt at T (a runner is free) and it fails at T + 10.
	cases := []struct {
		delay sim.Tick
		want  []sim.Tick
	}{
		// failures at 10, 25, 40, 55, 70, 85 -> retries 5 ticks later; the attempt started at 90
		// would complete at End.
		{5, []sim.Tick{15, 30, 45, 60, 75, 90}},
		// failures at 10, 21, 32, ..., 98
		{1, []sim.Tick{11, 22, 33, 44, 55, 66, 77, 88, 99}},
	}
	for _, c := range cases {
		run := mustPlay(t, flakyLevel(), chain(lint, prod), 1, bot.Attentive(c.delay))
		want := []sim.Command{}
		for _, at := range c.want {
			want = append(want, retry(at, 1, lint))
		}
		wantCommands(t, "Attentive("+itoa(int(c.delay))+")'s command log", run.Commands, want)
		if n := count(run.Events, sim.EvCommandRejected); n != 0 {
			t.Errorf("delay %d: %d commands were rejected, want none", c.delay, n)
		}
		if got := count(run.Events, sim.EvRetry); got != len(want) {
			t.Errorf("delay %d: %d retry events, want %d", c.delay, got, len(want))
		}
		if run.Result.Dropped != 0 {
			t.Errorf("delay %d: %d commits dropped; every retry came within the flaky timeout", c.delay, run.Result.Dropped)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestAttentiveRetriesFailuresOfOneTickInTheOrderOfTheirEvents(t *testing.T) { // item 4
	// Lint and unit both start at 0 (2 runners) and both fail at 10, as two job_failed events.
	lvl := flakyLevel()
	setBlock(&lvl, unit, func(b *sim.BlockSpec) { b.Flaky = 1000 })
	p := sim.Pipeline{
		Blocks: []sim.BlockKind{lint, unit, prod},
		Edges:  []sim.Edge{ed(sim.Start, lint), ed(sim.Start, unit), ed(lint, prod), ed(unit, prod)},
	}
	run := mustPlay(t, lvl, p, 1, bot.Attentive(5))
	failed := []sim.BlockKind{}
	for _, e := range run.Events {
		if e.Kind == sim.EvJobFailed && e.Tick == 10 {
			failed = append(failed, e.Block)
		}
	}
	if len(failed) != 2 {
		t.Fatalf("job_failed events at tick 10: %v, want lint and unit", failed)
	}
	if len(run.Commands) < 2 {
		t.Fatalf("command log %+v has fewer than the two retries", run.Commands)
	}
	for i := range 2 {
		if want := retry(15, 1, failed[i]); run.Commands[i] != want {
			t.Errorf("command %d = %+v, want %+v (retries in the order of their job_failed events: %v)", i, run.Commands[i], want, failed)
		}
	}
}

func TestAttentiveRollsBackOnceForEveryDeployNotYetRevertedFromTheIncidentsCommitOnwards(t *testing.T) { // item 4
	// Every commit has a logic bug. Commit k deploys at 10k; its incident starts at 10k + 20.
	cases := []struct {
		name  string
		delay sim.Tick
		want  []sim.Command
		note  string
	}{
		{"delay 15", 15, append(rollbacks(45, 4), rollbacks(85, 4)...),
			// c1's incident starts at 30 -> reaction at 45, when c1..c4 (deployed at 10..40) are live: 4
			// rollbacks revert c4..c1. c2's incident (40) -> reaction at 55: c2 is reverted, nothing.
			// c3 and c4 never start an incident (their pending incidents end with the rollback).
			// c5's incident starts at 70 -> reaction at 85: c5..c8 are live (50..80): 4 rollbacks.
			// c6's incident (80) -> reaction at 95: reverted, nothing.
			"c5's reaction at 85 counts c5..c8, not the reverted c1..c4"},
		{"delay 1", 1, slices.Concat(rollbacks(31, 3), rollbacks(61, 3), rollbacks(91, 3)),
			// c1's incident starts at 30 -> reaction at 31: c1..c3 are live (10, 20, 30): 3 rollbacks.
			// c2 and c3 are reverted before their incidents start (40, 50). c4 deployed at 40 starts
			// its incident at 60 -> 61: c4..c6 (40, 50, 60): 3. c7's incident starts at 90 -> 91:
			// c7..c9 (70, 80, 90): 3.
			"each reaction counts the deploys landed up to its own tick"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run := mustPlay(t, buggyLevel(), chain(prod), 1, bot.Attentive(c.delay))
			wantCommands(t, c.note, run.Commands, c.want)
			if n := count(run.Events, sim.EvCommandRejected); n != 0 {
				t.Errorf("%d commands rejected, want none", n)
			}
			if got := count(run.Events, sim.EvRollback); got != len(c.want) {
				t.Errorf("%d rollback events, want %d", got, len(c.want))
			}
			if run.Result.RevertedDeploys != len(c.want) {
				t.Errorf("reverted deploys = %d, want %d", run.Result.RevertedDeploys, len(c.want))
			}
		})
	}
}

func TestAttentiveSendsNothingForAnIncidentWhoseDeployIsAlreadyReverted(t *testing.T) { // item 4
	// delay 15 on buggyLevel: c2's incident starts at 40, but c2 was reverted at 45 by the
	// reaction to c1's incident, before c2's reaction is due at 55.
	run := mustPlay(t, buggyLevel(), chain(prod), 1, bot.Attentive(15))
	for _, c := range run.Commands {
		if c.Tick == 55 || c.Tick == 95 {
			t.Errorf("command %+v: a reaction was sent for an incident whose deploy was already reverted", c)
		}
	}
	started := 0
	for _, e := range run.Events {
		if e.Kind == sim.EvIncidentStarted && e.Commit == 2 {
			started++
		}
	}
	if started != 1 {
		t.Fatalf("c2's incident started %d times, want once at tick 40 (the scenario needs it)", started)
	}
}

func TestAttentiveCountsCleanDeploysLandedAfterTheBuggyOneAndNoEarlierOnes(t *testing.T) { // item 4
	// Half the commits carry a logic bug (the rest are clean), 2 minutes to an incident, delay
	// 15. Over seeds where the first incident belongs to commit k in 2..5, the commits before k
	// are clean deploys that stay live, and k..k+3 (deployed at 10k..10k+30, before the
	// reaction stamped 10k+35) are the ones to roll back: 4 rollbacks, not k+3.
	lvl := tinyLevel()
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 500}
	lvl.IncidentDelayMinutes[sim.Logic] = 2
	matched := 0
	for seed := uint64(1); seed <= 300 && matched < 5; seed++ {
		idle := mustPlay(t, lvl, chain(prod), seed, bot.Idle())
		k := sim.CommitID(0)
		for _, e := range idle.Events {
			if e.Kind == sim.EvIncidentStarted {
				k = e.Commit
				break
			}
		}
		if k < 2 || k > 5 {
			continue
		}
		matched++
		run := mustPlay(t, lvl, chain(prod), seed, bot.Attentive(15))
		at := sim.Tick(10*int(k) + 35)
		if len(run.Commands) < 4 {
			t.Fatalf("seed %d (first incident: c%d): %d commands, want at least 4 rollbacks", seed, k, len(run.Commands))
		}
		wantCommands(t, "seed "+itoa(int(seed))+": the first reaction", run.Commands[:4], rollbacks(at, 4))
		for _, c := range run.Commands[4:] {
			if c.Tick <= at {
				t.Errorf("seed %d: extra command %+v at or before the first reaction (%d)", seed, c, at)
			}
		}
	}
	if matched < 3 {
		t.Fatalf("only %d seeds in 1..300 have their first incident at commit 2..5; the scenario needs 3", matched)
	}
}

func TestAttentiveSendsRetriesBeforeRollbacksInTheSameTick(t *testing.T) { // item 4
	// Flaky lint and buggy commits together, delay 10 (a whole minute, so reactions stay on the
	// same tick grid): over many seeds some tick holds both kinds of reaction.
	lvl := tinyLevel()
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 500}
	lvl.IncidentDelayMinutes[sim.Logic] = 2
	lvl.FlakyTimeoutMinutes = 5
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Flaky = 300 })
	p := chain(lint, prod)
	mixed := 0
	for seed := uint64(1); seed <= 200; seed++ {
		run := mustPlay(t, lvl, p, seed, bot.Attentive(10))
		byTick := map[sim.Tick][]sim.CommandKind{}
		for _, c := range run.Commands {
			byTick[c.Tick] = append(byTick[c.Tick], c.Kind)
		}
		for tick, kinds := range byTick {
			seenRollback := false
			for _, k := range kinds {
				if k == sim.CmdRollback {
					seenRollback = true
				}
				if k == sim.CmdRetry && seenRollback {
					t.Fatalf("seed %d, tick %d: a retry comes after a rollback: %v", seed, tick, kinds)
				}
			}
			if seenRollback && slices.Contains(kinds, sim.CmdRetry) {
				mixed++
			}
		}
	}
	if mixed == 0 {
		t.Fatal("no seed in 1..200 puts a retry and a rollback reaction on the same tick; the scenario does not test the order")
	}
}

// ---- item 5: determinism ----

func samplePath(name string) string {
	return filepath.Join("..", "..", "..", "levels", "samples", name+".yaml")
}

func loadSample(t *testing.T, name, pipeline string) (sim.Level, sim.Pipeline) {
	t.Helper()
	f, err := level.Load(samplePath(name))
	if err != nil {
		t.Fatalf("level.Load(%s): %v", name, err)
	}
	p, ok := f.Pipeline(pipeline)
	if !ok {
		t.Fatalf("%s has no %s pipeline", name, pipeline)
	}
	return f.Level, p.Pipeline
}

func policies() map[string]func() bot.Policy {
	return map[string]func() bot.Policy{
		"idle":         bot.Idle,
		"attentive-1":  func() bot.Policy { return bot.Attentive(1) },
		"attentive-30": func() bot.Policy { return bot.Attentive(30) },
	}
}

func TestPlayIsDeterministicAsJSON(t *testing.T) { // item 5
	for _, name := range []string{"sample-linear", "sample-parallel"} {
		for _, pipeline := range []string{"minimum", "reasonable"} {
			lvl, p := loadSample(t, name, pipeline)
			for polName, mk := range policies() {
				for seed := uint64(1); seed <= 15; seed++ {
					a, err := json.Marshal(mustPlay(t, lvl, p, seed, mk()))
					if err != nil {
						t.Fatal(err)
					}
					b, err := json.Marshal(mustPlay(t, lvl, p, seed, mk()))
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(a, b) {
						t.Fatalf("%s/%s/%s seed %d: two Plays gave different JSON", name, pipeline, polName, seed)
					}
				}
			}
		}
	}
}

func TestPlayDiffersBetweenSeeds(t *testing.T) { // item 5: the seed matters
	lvl, p := loadSample(t, "sample-linear", "reasonable")
	a, _ := json.Marshal(mustPlay(t, lvl, p, 1, bot.Idle()))
	b, _ := json.Marshal(mustPlay(t, lvl, p, 2, bot.Idle()))
	if bytes.Equal(a, b) {
		t.Errorf("seeds 1 and 2 gave the same run")
	}
}

// ---- item 6: replay ----

func replay(t *testing.T, lvl sim.Level, p sim.Pipeline, run bot.Run) ([]sim.Event, sim.Result) {
	t.Helper()
	g, err := sim.New(lvl, p, run.Seed)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}
	evs, err := g.Advance(g.End(), run.Commands)
	if err != nil {
		t.Fatalf("Advance(End) with the command log: %v", err)
	}
	res, ok := g.Result()
	if !ok {
		t.Fatal("Result() reports the run as not ended")
	}
	return evs, res
}

func checkReplay(t *testing.T, what string, lvl sim.Level, p sim.Pipeline, seed uint64, mk func() bot.Policy) {
	t.Helper()
	run := mustPlay(t, lvl, p, seed, mk())
	evs, res := replay(t, lvl, p, run)
	got, _ := json.Marshal(struct {
		E []sim.Event `json:"e"`
		R sim.Result  `json:"r"`
	}{evs, res})
	want, _ := json.Marshal(struct {
		E []sim.Event `json:"e"`
		R sim.Result  `json:"r"`
	}{run.Events, run.Result})
	if !bytes.Equal(got, want) {
		t.Fatalf("%s seed %d: replaying the command log through sim.New and Advance gave a different run", what, seed)
	}
}

func TestReplayingTheCommandLogReproducesTheRun(t *testing.T) { // item 6
	for _, name := range []string{"sample-linear", "sample-parallel"} {
		lvl, p := loadSample(t, name, "reasonable")
		for polName, mk := range policies() {
			for seed := uint64(1); seed <= 15; seed++ {
				checkReplay(t, name+"/"+polName, lvl, p, seed, mk)
			}
		}
	}
	// and on levels where the policy has plenty to do
	for polName, mk := range policies() {
		checkReplay(t, "flaky/"+polName, flakyLevel(), chain(lint, prod), 1, mk)
		checkReplay(t, "buggy/"+polName, buggyLevel(), chain(prod), 1, mk)
	}
}

func TestReplayIncludesRunsWhereAttentiveActed(t *testing.T) { // item 6: the replay test must not be vacuous
	lvl, p := loadSample(t, "sample-linear", "reasonable")
	acted := 0
	for seed := uint64(1); seed <= 30; seed++ {
		if len(mustPlay(t, lvl, p, seed, bot.Attentive(1)).Commands) > 0 {
			acted++
		}
	}
	if acted == 0 {
		t.Errorf("Attentive(1) sent no command in 30 seeds of sample-linear; the replay test would prove nothing")
	}
}
