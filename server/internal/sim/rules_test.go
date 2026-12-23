package sim_test

// Spec 0003 items 15-27 and 31: the run-phase rules and the result, on tiny levels with
// rates of 0 or 1000 and equal commit intervals, so every expected tick follows by hand.
// 1 game minute = 10 ticks. A job started at tick t of d minutes completes at t + 10d.

import (
	"testing"

	"github.com/vschetko/ship-it/server/internal/sim"
)

// ---- item 15: tick order ----

func TestRunnerFreedAtATickIsReusedAtThatTick(t *testing.T) {
	// Pool of 1, lint -> prod, 1 minute each, a commit every minute, run of 3 minutes (End 30).
	// c1: lint 0..10, prod 10..20 (deployed at 20). At 10 c1's lint frees the runner and c2
	// arrives; the queue is c1 prod (ready 10) then c2 lint (ready 10), ordered by commit id,
	// so c1 prod starts at 10. At 20 c1's prod frees the runner: c2 lint (ready 10) starts
	// before c3 lint (ready 20). c2 lint would complete at 30 = End: not played.
	lvl := tinyLevel()
	lvl.Runners = 1
	lvl.RunMinutes = 3
	evs, _ := play(t, lvl, chain(lint, prod), 1)
	eq(t, "job_started", trace(evs, sim.EvJobStarted), []string{
		"0 job_started c1 lint #1",
		"10 job_started c1 prod #1",
		"20 job_started c2 lint #1",
	})
	eq(t, "commit_deployed", trace(evs, sim.EvCommitDeployed), []string{"20 commit_deployed c1"})
	eq(t, "job_queued", trace(evs, sim.EvJobQueued), []string{
		"0 job_queued c1 lint #1",
		"10 job_queued c1 prod #1",
		"10 job_queued c2 lint #1",
		"20 job_queued c3 lint #1",
	})
}

func TestTickPhasesRunInOrder(t *testing.T) {
	// Pool 2, prod only, every commit has a logic bug, incident delay 1 minute, 3 minute run.
	// c1 deploys at 10 so its incident starts at 20. At tick 20 c2's prod job completes
	// (phase 2), c1's incident starts (phase 3), c3 arrives (phase 4), its job starts (phase 5).
	lvl := tinyLevel()
	lvl.RunMinutes = 3
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 1000}
	lvl.IncidentDelayMinutes[sim.Logic] = 1
	evs, _ := play(t, lvl, chain(prod), 1)
	tick20 := at(evs, 20)
	done := firstIndex(tick20, sim.EvJobCompleted)
	incident := firstIndex(tick20, sim.EvIncidentStarted)
	arrived := firstIndex(tick20, sim.EvCommitArrived)
	started := firstIndex(tick20, sim.EvJobStarted)
	if done < 0 || incident < 0 || arrived < 0 || started < 0 {
		t.Fatalf("tick 20 is missing events: %v", trace(tick20))
	}
	if done >= incident || incident >= arrived || arrived >= started {
		t.Errorf("tick 20 order is %v, want completions, then incidents, then arrivals, then dispatch", trace(tick20))
	}
	if idx := firstIndex(tick20, sim.EvCommitDeployed); idx < 0 || idx > incident {
		t.Errorf("commit_deployed must come before the incident of the previous deploy at the same tick: %v", trace(tick20))
	}
}

func TestRollbackAtATickAppliesBeforeACompletionAtThatTick(t *testing.T) {
	// Pool 1, prod only, 3 minute run. c1 deploys at 10, c2 at 20, c3 is in flight at End.
	// Two rollbacks are stamped 20. Commands apply first (phase 1): the first reverts c1,
	// the second finds no live deploy (c2 is not deployed yet) and is rejected. Had the
	// completion gone first, both would apply and none would be rejected.
	lvl := tinyLevel()
	lvl.Runners = 1
	lvl.RunMinutes = 3
	evs, res := play(t, lvl, chain(prod), 1, sim.Rollback(20), sim.Rollback(20))
	eq(t, "command_rejected", trace(evs, sim.EvCommandRejected), []string{"20 command_rejected"})
	eq(t, "rollback", trace(evs, sim.EvRollback), []string{"20 rollback"})
	eq(t, "commit_deployed", trace(evs, sim.EvCommitDeployed), []string{"10 commit_deployed c1", "20 commit_deployed c2"})
	if res.Deploys != 1 || res.RevertedDeploys != 1 {
		t.Errorf("deploys counted %d, reverted %d; want 1 and 1 (c2 counted, c1 reverted)", res.Deploys, res.RevertedDeploys)
	}
}

// ---- items 18, 19: AND-join and strict FIFO ----

func TestABlockWaitsForAllItsInputs(t *testing.T) {
	// One commit, pool 3. lint (1 min) and unit (3 min) both feed prod (1 min).
	// prod is ready when unit completes, at 30; it starts at 30 and deploys at 40.
	lvl := tinyLevel()
	lvl.Runners = 3
	setBlock(&lvl, unit, func(b *sim.BlockSpec) { b.Minutes = 3 })
	oneCommit(&lvl)
	p := graph([]sim.BlockKind{lint, unit, prod},
		ed(startNode, lint), ed(startNode, unit), ed(lint, prod), ed(unit, prod))
	evs, _ := play(t, lvl, p, 1)
	eq(t, "job_queued", trace(evs, sim.EvJobQueued), []string{
		"0 job_queued c1 lint #1",
		"0 job_queued c1 unit #1",
		"30 job_queued c1 prod #1",
	})
	eq(t, "commit_deployed", trace(evs, sim.EvCommitDeployed), []string{"40 commit_deployed c1"})
}

func TestDispatchIsStrictFIFOAHeadNeedingTwoRunnersBlocksAOneRunnerJob(t *testing.T) {
	// One commit, pool 2. lint (5 min, 1 runner), integration (2 min, 2 runners),
	// build (1 min, 1 runner) all start from the commit; prod (1 min) needs all three.
	// Queue at 0, by block order: lint, integration, build.
	//  0: lint starts (1 free). integration needs 2: head blocks. build would fit but is behind.
	// 50: lint completes, 2 free: integration starts (until 70). build waits.
	// 70: build starts (until 80). 80: prod is ready, starts; deploys at 90.
	lvl := tinyLevel()
	lvl.RunMinutes = 20
	oneCommit(&lvl)
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Minutes = 5 })
	setBlock(&lvl, integ, func(b *sim.BlockSpec) { b.Minutes = 2; b.Runners = 2 })
	p := graph([]sim.BlockKind{lint, integ, build, prod},
		ed(startNode, lint), ed(startNode, integ), ed(startNode, build),
		ed(lint, prod), ed(integ, prod), ed(build, prod))
	evs, _ := play(t, lvl, p, 1)
	eq(t, "job_started", trace(evs, sim.EvJobStarted), []string{
		"0 job_started c1 lint #1",
		"50 job_started c1 integration #1",
		"70 job_started c1 build #1",
		"80 job_started c1 prod #1",
	})
	eq(t, "commit_deployed", trace(evs, sim.EvCommitDeployed), []string{"90 commit_deployed c1"})
}

// ---- items 20, 21: catching ----

func catchLevel() sim.Level {
	// Every commit has a logic bug; lint catches it for sure. Pool 2, run 3 minutes.
	lvl := tinyLevel()
	lvl.RunMinutes = 3
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 1000}
	lvl.BugPenalty[sim.Logic] = 5
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Catch = map[sim.BugType]int{sim.Logic: 1000} })
	setBlock(&lvl, unit, func(b *sim.BlockSpec) { b.Minutes = 5 })
	return lvl
}

var parallelLintUnit = graph([]sim.BlockKind{lint, unit, prod},
	ed(startNode, lint), ed(startNode, unit), ed(lint, prod), ed(unit, prod))

func TestACaughtCommitIsRejectedAtOnceAndItsRunningJobsAreCancelled(t *testing.T) {
	// Pool 2. c1's lint and unit (5 min) start at 0. lint completes at 10 and catches the bug:
	// c1 is rejected at 10 and its running unit job is cancelled, freeing its runner. c2
	// arrives at 10 and both its jobs start at 10: both runners are free. Same at 20 for c2/c3.
	evs, res := play(t, catchLevel(), parallelLintUnit, 1)
	eqSet(t, "rejections and cancellations", trace(evs, sim.EvCommitRejected, sim.EvJobCancelled), []string{
		"10 commit_rejected c1 lint",
		"10 job_cancelled c1 unit #1",
		"20 commit_rejected c2 lint",
		"20 job_cancelled c2 unit #1",
	})
	for _, e := range evs {
		if e.Kind == sim.EvCommitRejected && e.Bug != sim.Logic {
			t.Errorf("commit_rejected carries bug %q, want logic", e.Bug)
		}
	}
	eq(t, "job_started", trace(evs, sim.EvJobStarted), []string{
		"0 job_started c1 lint #1", "0 job_started c1 unit #1",
		"10 job_started c2 lint #1", "10 job_started c2 unit #1",
		"20 job_started c3 lint #1", "20 job_started c3 unit #1",
	})
	eq(t, "unit completions", tail(trace(evs, sim.EvJobCompleted), 2), nil) // only c1 and c2 lint completed
	if res.Rejected != 2 || res.Caught[lint] != 2 || res.Deploys != 0 {
		t.Errorf("rejected %d, caught by lint %d, deploys %d; want 2, 2, 0", res.Rejected, res.Caught[lint], res.Deploys)
	}
	if res.Score != 0 {
		t.Errorf("score = %d, want 0: a caught commit costs no penalty and earns nothing", res.Score)
	}
}

func TestACaughtCommitsQueuedJobsLeaveTheQueue(t *testing.T) {
	// Pool 1. c1 lint starts at 0; c1 unit waits. At 10 lint catches the bug and c1 is
	// rejected: c1 unit leaves the queue (it was ready at 0, ahead of everything), so c2's lint
	// starts at 10, and c1 unit never starts.
	lvl := catchLevel()
	lvl.Runners = 1
	evs, _ := play(t, lvl, parallelLintUnit, 1)
	eq(t, "job_started", trace(evs, sim.EvJobStarted), []string{
		"0 job_started c1 lint #1",
		"10 job_started c2 lint #1",
		"20 job_started c3 lint #1",
	})
}

func TestACleanCommitIsNeverCaught(t *testing.T) {
	lvl := catchLevel()
	lvl.BugMix = map[sim.BugType]int{}
	oneCommit(&lvl)
	evs, res := play(t, lvl, chain(lint, prod), 1)
	if res.Rejected != 0 || len(trace(evs, sim.EvCommitRejected)) != 0 {
		t.Errorf("a clean commit was rejected: %v", trace(evs, sim.EvCommitRejected))
	}
	eq(t, "commit_deployed", trace(evs, sim.EvCommitDeployed), []string{"20 commit_deployed c1"})
}

func TestABlockOnlyCatchesTheBugTypesItHasARateFor(t *testing.T) {
	lvl := catchLevel()
	lvl.BugMix = map[sim.BugType]int{sim.Style: 1000} // lint catches only logic here
	oneCommit(&lvl)
	evs, res := play(t, lvl, chain(lint, prod), 1)
	if res.Rejected != 0 {
		t.Errorf("rejected %d, want 0: lint has no catch rate for style bugs", res.Rejected)
	}
	eq(t, "commit_deployed", trace(evs, sim.EvCommitDeployed), []string{"20 commit_deployed c1"})
	if res.BugsInProd[sim.Style] != 1 {
		t.Errorf("bugs in prod %v, want one style bug", res.BugsInProd)
	}
}

// ---- item 22: deploys ----

func TestDeploysAreIndependentAndALaterCommitMayDeployFirst(t *testing.T) {
	// lint fails half the time. With the retry-at-once policy, a commit whose lint failed
	// is retried one tick later and so reaches prod later than the next commit if that one's
	// lint passed. Over many seeds this happens; a commit never waits for an earlier one.
	lvl := tinyLevel()
	lvl.Runners = 4
	lvl.RunMinutes = 30
	lvl.FlakyTimeoutMinutes = 5
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Flaky = 500 })
	outOfOrder := false
	for seed := uint64(1); seed <= 100 && !outOfOrder; seed++ {
		evs, _, _ := drive(t, lvl, chain(lint, prod), seed, policyRetry)
		var order []sim.CommitID
		for _, e := range evs {
			if e.Kind == sim.EvCommitDeployed {
				for _, earlier := range order {
					if earlier > e.Commit {
						outOfOrder = true
					}
				}
				order = append(order, e.Commit)
			}
		}
	}
	if !outOfOrder {
		t.Error("over 100 seeds, commits always deployed in arrival order; commits deploy independently")
	}
}

func TestCanaryIsAnOrdinaryJobThatRollsItsCatch(t *testing.T) {
	// A production-only bug that canary catches for sure: the commit is rejected at canary.
	lvl := tinyLevel()
	oneCommit(&lvl)
	lvl.BugMix = map[sim.BugType]int{sim.ProductionOnly: 1000}
	setBlock(&lvl, canary, func(b *sim.BlockSpec) { b.Catch = map[sim.BugType]int{sim.ProductionOnly: 1000} })
	evs, res := play(t, lvl, chain(build, canary, prod), 1)
	eq(t, "rejection", trace(evs, sim.EvCommitRejected), []string{"20 commit_rejected c1 canary"})
	if len(trace(evs, sim.EvCommitDeployed)) != 0 || res.Caught[canary] != 1 {
		t.Errorf("deployed %v, caught by canary %d; want no deploy and 1 catch", trace(evs, sim.EvCommitDeployed), res.Caught[canary])
	}
}

// ---- items 23, 24, 31: incidents, downtime, rollback, score ----

// incidentLevel: pool 1, prod only, a commit every minute, a 6-minute run (End 60), every
// commit carries a logic bug, incident delay 2 minutes, deploy 10 points, logic bug 4,
// downtime 2 per minute, stars at 10, 20, 30.
//
// Prod takes 1 minute and starts on arrival, so c1..c5 deploy at 10, 20, 30, 40, 50 (c6 is in
// flight at End). Incidents start 20 ticks after each deploy: c1 at 30, c2 at 40, c3 at 50;
// c4's would start at 60 = End and c5's at 70: neither starts.
func incidentLevel() sim.Level {
	lvl := tinyLevel()
	lvl.Runners = 1
	lvl.RunMinutes = 6
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 1000}
	lvl.IncidentDelayMinutes[sim.Logic] = 2
	lvl.DeployPoints = 10
	lvl.BugPenalty[sim.Logic] = 4
	lvl.DowntimePenaltyPerMinute = 2
	return lvl
}

func TestIncidentsStartAfterTheirDelayAndOverlappingDowntimeIsCountedOnce(t *testing.T) {
	// Incidents 1, 2, 3 are active over 30..59, 40..59, 50..59. Downtime is the union:
	// ticks 30..59 = 30 ticks = 3 minutes (not 30+20+10 = 6).
	// score = 10 x 5 deploys - 4 x 5 bugs in prod - 2 x 3 minutes = 50 - 20 - 6 = 24 -> 2 stars.
	evs, res := play(t, incidentLevel(), chain(prod), 1)
	eq(t, "commit_deployed", trace(evs, sim.EvCommitDeployed), []string{
		"10 commit_deployed c1", "20 commit_deployed c2", "30 commit_deployed c3",
		"40 commit_deployed c4", "50 commit_deployed c5"})
	eq(t, "incident_started", trace(evs, sim.EvIncidentStarted), []string{
		"30 incident_started i1", "40 incident_started i2", "50 incident_started i3"})
	for _, e := range evs {
		if e.Kind == sim.EvIncidentStarted && e.Bug != sim.Logic {
			t.Errorf("incident_started carries bug %q, want logic", e.Bug)
		}
	}
	if res.DowntimeMinutes != 3 {
		t.Errorf("downtime = %d minutes, want 3 (overlapping incidents count once, up to the end of the run)", res.DowntimeMinutes)
	}
	if res.Deploys != 5 || res.RevertedDeploys != 0 || res.BugsInProd[sim.Logic] != 5 {
		t.Errorf("deploys %d, reverted %d, logic bugs in prod %d; want 5, 0, 5", res.Deploys, res.RevertedDeploys, res.BugsInProd[sim.Logic])
	}
	if res.Score != 24 || res.Stars != 2 {
		t.Errorf("score %d stars %d, want 24 and 2", res.Score, res.Stars)
	}
	if res.DeployFrequency != 50 { // 5 deploys x 60 / 6 minutes
		t.Errorf("deployment frequency = %d per game hour, want 50", res.DeployFrequency)
	}
	wantInt(t, "lead time", res.LeadTimeMinutes, 1)
	wantInt(t, "change failure rate", res.ChangeFailureRate, 1000)
	// Incidents still active count until the end: 30, 20, 10 ticks = 3, 2, 1 minutes, mean 2.
	wantInt(t, "time to restore", res.TimeToRestoreMinutes, 2)
}

func TestRollbackRevertsDeploysInReverseOrderAndEndsPendingAndActiveIncidents(t *testing.T) {
	// Rollbacks at 41, 42, 43, 44 revert c4, c3, c2, c1 in turn (the latest deploy not yet
	// reverted). c4 (deployed 40) and c3 (deployed 30) have incidents still pending (due 60
	// and 50): they never start. c2's incident (started 40) ends at 43, c1's (started 30) at 44.
	// c5 deploys at 50 and is counted; its incident would start at 70.
	// Downtime: ticks 30..43 = 14 ticks = 1 minute (rounded down).
	// score = 10 x 1 counted deploy - 4 x 5 bugs in prod (reverted ones count) - 2 x 1 = -12.
	evs, res := play(t, incidentLevel(), chain(prod), 1,
		sim.Rollback(41), sim.Rollback(42), sim.Rollback(43), sim.Rollback(44))
	eq(t, "rollback", trace(evs, sim.EvRollback), []string{"41 rollback", "42 rollback", "43 rollback", "44 rollback"})
	eq(t, "incident_started", trace(evs, sim.EvIncidentStarted), []string{"30 incident_started i1", "40 incident_started i2"})
	resolved := map[int]sim.Tick{}
	for _, e := range evs {
		if e.Kind == sim.EvIncidentResolved && e.Tick >= 43 {
			resolved[e.Incident] = e.Tick
		}
	}
	if resolved[2] != 43 || resolved[1] != 44 || len(resolved) != 2 {
		t.Errorf("incidents resolved at %v, want incident 2 at 43 and incident 1 at 44", resolved)
	}
	if len(trace(evs, sim.EvCommandRejected)) != 0 {
		t.Errorf("rollbacks rejected: %v", trace(evs, sim.EvCommandRejected))
	}
	if res.Deploys != 1 || res.RevertedDeploys != 4 {
		t.Errorf("deploys %d reverted %d, want 1 counted and 4 reverted", res.Deploys, res.RevertedDeploys)
	}
	if res.BugsInProd[sim.Logic] != 5 {
		t.Errorf("logic bugs in prod = %d, want 5: a reverted deploy's bug still reached prod", res.BugsInProd[sim.Logic])
	}
	if res.DowntimeMinutes != 1 {
		t.Errorf("downtime = %d minutes, want 1 (14 ticks, rounded down)", res.DowntimeMinutes)
	}
	if res.Score != -12 || res.Stars != 0 {
		t.Errorf("score %d stars %d, want -12 (it may be negative) and 0", res.Score, res.Stars)
	}
	wantInt(t, "deployment frequency", ptr(res.DeployFrequency), 10) // 1 counted x 60 / 6
	wantInt(t, "lead time", res.LeadTimeMinutes, 1)                  // only c5 counts: 10 ticks
	wantInt(t, "change failure rate", res.ChangeFailureRate, 1000)   // 5 of 5 deploys, reverted included
	wantInt(t, "time to restore", res.TimeToRestoreMinutes, 0)       // (14 + 3) / 2 = 8.5 ticks
}

func ptr(n int) *int { return &n }

func TestAStarIsAwardedForEveryThresholdTheScoreReaches(t *testing.T) {
	// Clean commits, pool 1, prod only: 5 deploys x 10 points = 50.
	cases := []struct {
		thresholds [3]int
		stars      int
	}{
		{[3]int{51, 60, 70}, 0},
		{[3]int{50, 60, 70}, 1}, // a threshold the score reaches exactly counts
		{[3]int{10, 50, 60}, 2},
		{[3]int{10, 20, 50}, 3},
	}
	for _, c := range cases {
		lvl := tinyLevel()
		lvl.Runners = 1
		lvl.RunMinutes = 6
		lvl.StarThresholds = c.thresholds
		_, res := play(t, lvl, chain(prod), 1)
		if res.Score != 50 || res.Stars != c.stars {
			t.Errorf("thresholds %v: score %d stars %d, want score 50 and %d stars", c.thresholds, res.Score, res.Stars, c.stars)
		}
	}
}

func TestLeadTimeIsTheMeanOfCountedDeploysRoundedDown(t *testing.T) {
	// Pool 1, prod takes 3 minutes, a commit every 2 minutes, run 7 minutes (End 70).
	// c1 (arrives 0) deploys at 30: 30 ticks. c2 (arrives 20) waits, runs 30..60: 40 ticks.
	// c3 (arrives 40) would finish at 90. Mean (30 + 40) / 2 = 35 ticks = 3.5 minutes -> 3.
	lvl := tinyLevel()
	lvl.Runners = 1
	lvl.RunMinutes = 7
	lvl.CommitIntervalMin, lvl.CommitIntervalMax = 2, 2
	setBlock(&lvl, prod, func(b *sim.BlockSpec) { b.Minutes = 3 })
	evs, res := play(t, lvl, chain(prod), 1)
	eq(t, "commit_deployed", trace(evs, sim.EvCommitDeployed), []string{"30 commit_deployed c1", "60 commit_deployed c2"})
	wantInt(t, "lead time", res.LeadTimeMinutes, 3)
	wantInt(t, "change failure rate", res.ChangeFailureRate, 0)
	wantNone(t, "time to restore", res.TimeToRestoreMinutes) // no incident started
}

func TestLeadTimeLeavesOutRevertedDeploys(t *testing.T) {
	// As above, with a rollback at 35 reverting c1: only c2 counts, 40 ticks = 4 minutes.
	// The change failure rate still counts both deploys (both clean: 0).
	lvl := tinyLevel()
	lvl.Runners = 1
	lvl.RunMinutes = 7
	lvl.CommitIntervalMin, lvl.CommitIntervalMax = 2, 2
	setBlock(&lvl, prod, func(b *sim.BlockSpec) { b.Minutes = 3 })
	_, res := play(t, lvl, chain(prod), 1, sim.Rollback(35))
	if res.Deploys != 1 || res.RevertedDeploys != 1 {
		t.Fatalf("deploys %d reverted %d, want 1 and 1", res.Deploys, res.RevertedDeploys)
	}
	wantInt(t, "lead time", res.LeadTimeMinutes, 4)
	wantInt(t, "change failure rate", res.ChangeFailureRate, 0)
}

func TestDORAMetricsAreNoneWhenThereIsNothingToMeasure(t *testing.T) {
	// The only commit is caught: no deploys, no incidents.
	lvl := catchLevel()
	oneCommit(&lvl)
	_, res := play(t, lvl, chain(lint, prod), 1)
	if res.Deploys != 0 || res.DeployFrequency != 0 {
		t.Errorf("deploys %d, frequency %d, want 0 and 0", res.Deploys, res.DeployFrequency)
	}
	wantNone(t, "lead time", res.LeadTimeMinutes)
	wantNone(t, "change failure rate", res.ChangeFailureRate)
	wantNone(t, "time to restore", res.TimeToRestoreMinutes)
	if res.Stars != 0 {
		t.Errorf("stars = %d for score %d, want 0", res.Stars, res.Score)
	}
}

func TestCleanDeploysHaveNoFailureAndNoRestoreTime(t *testing.T) {
	// One clean commit, prod takes 3 minutes, 10-minute run: lead time 3, no bugs, no
	// incident, 1 deploy per 10 minutes = 6 per game hour, score 10.
	lvl := tinyLevel()
	oneCommit(&lvl)
	setBlock(&lvl, prod, func(b *sim.BlockSpec) { b.Minutes = 3 })
	_, res := play(t, lvl, chain(prod), 1)
	wantInt(t, "lead time", res.LeadTimeMinutes, 3)
	wantInt(t, "change failure rate", res.ChangeFailureRate, 0)
	wantNone(t, "time to restore", res.TimeToRestoreMinutes)
	if res.DeployFrequency != 6 || res.Score != 10 {
		t.Errorf("frequency %d, score %d, want 6 and 10", res.DeployFrequency, res.Score)
	}
}

// ---- item 25: flaky jobs and retries ----

// flakyLevel: one commit with a logic bug that lint would catch for sure, but lint always
// fails first (flaky 1000). Timeout 3 minutes = 30 ticks. 20-minute run, pool 2.
func flakyLevel() sim.Level {
	lvl := tinyLevel()
	lvl.RunMinutes = 20
	oneCommit(&lvl)
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 1000}
	lvl.BugPenalty[sim.Logic] = 5
	setBlock(&lvl, lint, func(b *sim.BlockSpec) { b.Flaky = 1000; b.Catch = map[sim.BugType]int{sim.Logic: 1000} })
	return lvl
}

func TestAFlakyJobFailsAtCompletionFreesItsRunnersAndTheCommitIsDroppedAtTheTimeout(t *testing.T) {
	// Pool 1, a commit every minute, 6-minute run, lint flaky 1000, timeout 30 ticks.
	// c1's lint fails at 10 (no catch roll: no rejection), and its runner is free for c2 at
	// 10. c1 is dropped at 10 + 30 = 40, c2 (fails at 20) at 50. c3 would drop at 60 = End.
	lvl := flakyLevel()
	lvl.CommitIntervalMin, lvl.CommitIntervalMax = 1, 1
	lvl.Runners = 1
	lvl.RunMinutes = 6
	evs, res := play(t, lvl, chain(lint, prod), 1)
	eq(t, "first failures", head(trace(evs, sim.EvJobFailed), 3), []string{
		"10 job_failed c1 lint #1", "20 job_failed c2 lint #1", "30 job_failed c3 lint #1"})
	eq(t, "commit_dropped", trace(evs, sim.EvCommitDropped), []string{"40 commit_dropped c1", "50 commit_dropped c2"})
	if len(trace(evs, sim.EvCommitRejected, sim.EvJobCompleted)) != 0 {
		t.Errorf("a failed job must make no catch roll and not complete: %v", trace(evs, sim.EvCommitRejected, sim.EvJobCompleted))
	}
	if res.Dropped != 2 || res.Rejected != 0 || res.Caught[lint] != 0 || res.Score != 0 {
		t.Errorf("dropped %d rejected %d caught %d score %d; want 2, 0, 0, 0 (a drop costs no penalty)",
			res.Dropped, res.Rejected, res.Caught[lint], res.Score)
	}
}

func TestARetryIsANewAttemptWithItsFullDurationAndTheTimeoutRestartsAtTheNextFailure(t *testing.T) {
	// c1's lint fails at 10. Retry stamped 15: attempt 2 is queued and starts at 15, takes the
	// full minute and fails (flaky 1000) at 25. Timeout runs from that failure: dropped at 55.
	evs, _ := play(t, flakyLevel(), chain(lint, prod), 1, sim.Retry(15, sim.JobID{Commit: 1, Block: lint}))
	eq(t, "job and retry events", trace(evs, sim.EvJobQueued, sim.EvJobStarted, sim.EvJobFailed, sim.EvRetry, sim.EvCommitDropped), []string{
		"0 job_queued c1 lint #1",
		"0 job_started c1 lint #1",
		"10 job_failed c1 lint #1",
		"15 retry",
		"15 job_queued c1 lint #2",
		"15 job_started c1 lint #2",
		"25 job_failed c1 lint #2",
		"55 commit_dropped c1",
	})
}

func TestARetryGoesToTheBackOfTheRunnerQueue(t *testing.T) {
	// Pool 1, a commit every minute, 4-minute run (End 40). c1 fails at 10; c2's lint runs
	// 10..20. Retry c1 at 12: it waits (ready 12). At 20 the runner is free: c1 attempt 2
	// (ready 12) goes before c3 (ready 20); c3 starts at 30 when attempt 2 fails.
	lvl := flakyLevel()
	lvl.CommitIntervalMin, lvl.CommitIntervalMax = 1, 1
	lvl.Runners = 1
	lvl.RunMinutes = 4
	evs, _ := play(t, lvl, chain(lint, prod), 1, sim.Retry(12, sim.JobID{Commit: 1, Block: lint}))
	eq(t, "job_started", trace(evs, sim.EvJobStarted), []string{
		"0 job_started c1 lint #1",
		"10 job_started c2 lint #1",
		"20 job_started c1 lint #2",
		"30 job_started c3 lint #1",
	})
}

func TestARetryStampedAtTheTimeoutTickSavesTheCommit(t *testing.T) {
	// Failure at 10, timeout 30 ticks: the drop is at 40, in phase 2. A retry stamped 40
	// applies in phase 1 and saves the commit. Attempt 2 starts at 40, fails at 50; dropped at 80.
	evs, res := play(t, flakyLevel(), chain(lint, prod), 1, sim.Retry(40, sim.JobID{Commit: 1, Block: lint}))
	eq(t, "commit_dropped", trace(evs, sim.EvCommitDropped), []string{"80 commit_dropped c1"})
	eq(t, "attempt 2", tail(trace(evs, sim.EvJobStarted), 1), []string{"40 job_started c1 lint #2"})
	if res.Dropped != 1 {
		t.Errorf("dropped = %d, want 1", res.Dropped)
	}
}

func TestACommitIsDroppedWhenNoRetryComesInTime(t *testing.T) {
	// Without a retry the drop is at 40; a retry stamped 41 comes too late and the commit
	// never runs again.
	evs, _ := play(t, flakyLevel(), chain(lint, prod), 1, sim.Retry(41, sim.JobID{Commit: 1, Block: lint}))
	eq(t, "commit_dropped", trace(evs, sim.EvCommitDropped), []string{"40 commit_dropped c1"})
	if starts := trace(evs, sim.EvJobStarted); len(starts) != 1 {
		t.Errorf("job_started = %v, want only attempt 1: a dropped commit does not run again", starts)
	}
}

// ---- item 26: commands ----

func TestACommandThatCannotApplyIsRejectedAndChangesNothingElse(t *testing.T) {
	// At 5 nothing has failed and nothing is deployed: both commands are rejected.
	lvl := tinyLevel()
	lvl.RunMinutes = 3
	p := chain(lint, prod)
	base, baseRes := play(t, lvl, p, 1)
	evs, res := play(t, lvl, p, 1, sim.Retry(5, sim.JobID{Commit: 1, Block: lint}), sim.Rollback(5))

	rejected := at(evs, 5)
	if len(rejected) != 2 || rejected[0].Kind != sim.EvCommandRejected || rejected[1].Kind != sim.EvCommandRejected {
		t.Fatalf("events at tick 5 = %v, want two command_rejected", trace(rejected))
	}
	for _, e := range rejected {
		if e.Reason == "" {
			t.Errorf("command_rejected has no reason")
		}
	}
	var rest []sim.Event
	for _, e := range evs {
		if e.Kind != sim.EvCommandRejected {
			rest = append(rest, e)
		}
	}
	eq(t, "all other events", trace(rest), trace(base))
	if res.Score != baseRes.Score || res.Deploys != baseRes.Deploys || res.RevertedDeploys != 0 {
		t.Errorf("rejected commands changed the result: %+v vs %+v", res, baseRes)
	}
}

// ---- item 27: the end of the run ----

func TestTheRunStopsHardAtTheEnd(t *testing.T) {
	// One commit, prod takes 5 minutes, run 5 minutes (End 50): the job would complete at 50,
	// the tick the run stops. It is discarded: no deploy, no penalty. Only run_ended is at 50.
	lvl := tinyLevel()
	lvl.RunMinutes = 5
	oneCommit(&lvl)
	lvl.BugMix = map[sim.BugType]int{sim.Logic: 1000}
	lvl.BugPenalty[sim.Logic] = 5
	setBlock(&lvl, prod, func(b *sim.BlockSpec) { b.Minutes = 5 })
	evs, res := play(t, lvl, chain(prod), 1)
	end := at(evs, 50)
	if len(end) != 1 || end[0].Kind != sim.EvRunEnded {
		t.Fatalf("events at the End tick = %v, want only run_ended", trace(end))
	}
	if evs[len(evs)-1].Kind != sim.EvRunEnded {
		t.Errorf("run_ended is not the last event")
	}
	if len(trace(evs, sim.EvCommitDeployed, sim.EvJobCompleted)) != 0 {
		t.Errorf("a job in flight at the End completed: %v", trace(evs, sim.EvCommitDeployed, sim.EvJobCompleted))
	}
	if res.Deploys != 0 || res.Score != 0 || res.Dropped != 0 || res.Rejected != 0 {
		t.Errorf("result %+v, want no deploys, drops, rejections and a score of 0: in-flight jobs cost nothing", res)
	}
}

func TestNoCommitArrivesAtOrAfterTheEnd(t *testing.T) {
	// A commit every minute for 3 minutes: commits at 0, 10, 20. Not at 30 = End.
	lvl := tinyLevel()
	lvl.RunMinutes = 3
	evs, _ := play(t, lvl, chain(prod), 1)
	eq(t, "commit_arrived", trace(evs, sim.EvCommitArrived), []string{
		"0 commit_arrived c1", "10 commit_arrived c2", "20 commit_arrived c3"})
}

func head(s []string, n int) []string { return s[:min(n, len(s))] }
func tail(s []string, from int) []string {
	if from > len(s) {
		return []string{}
	}
	return s[from:]
}
