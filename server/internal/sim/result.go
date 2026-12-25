package sim

// computeResult scores the run (spec 0003 item 31). Integers only; "none" is a nil pointer.
func (g *Game) computeResult() Result {
	r := Result{
		Rejected:   g.rejected,
		Dropped:    g.dropped,
		BugsInProd: map[BugType]int{},
		Caught:     map[BlockKind]int{},
	}
	for _, b := range g.blocks {
		if n := g.caught[b]; n > 0 {
			r.Caught[b] = n
		}
	}
	var leadTicks Tick
	buggy, penalty := 0, 0
	for _, id := range g.deploys {
		c := g.commits[id]
		if c.bug != "" {
			buggy++
			r.BugsInProd[c.bug]++
			penalty += g.lvl.BugPenalty[c.bug]
		}
		if c.reverted {
			r.RevertedDeploys++
			continue
		}
		r.Deploys++
		leadTicks += c.deployAt - c.arrival
	}
	r.DowntimeMinutes = g.downtime / TicksPerMinute
	r.Score = g.score(r.Deploys, penalty)
	for _, threshold := range g.lvl.StarThresholds {
		if r.Score >= threshold {
			r.Stars++
		}
	}
	r.DeployFrequency = r.Deploys * 60 / g.lvl.RunMinutes
	if r.Deploys > 0 {
		r.LeadTimeMinutes = ptr(int(leadTicks / Tick(r.Deploys*TicksPerMinute)))
	}
	if all := len(g.deploys); all > 0 {
		r.ChangeFailureRate = ptr(buggy * 1000 / all)
	}
	var restore Tick
	started := 0
	for _, in := range g.incidents {
		if !in.started {
			continue
		}
		started++
		until := g.end
		if in.resolved {
			until = in.resolvedAt
		}
		restore += until - in.startAt
	}
	if started > 0 {
		r.TimeToRestoreMinutes = ptr(int(restore / Tick(started*TicksPerMinute)))
	}
	return r
}

// Score is the score so far, by the result's formula: 0 before the first tick, and equal to
// the result's score once the run has ended (spec 0005 item 16, D29).
func (g *Game) Score() int {
	deploys, penalty := 0, 0
	for _, id := range g.deploys {
		c := g.commits[id]
		if c.bug != "" {
			penalty += g.lvl.BugPenalty[c.bug]
		}
		if !c.reverted {
			deploys++
		}
	}
	return g.score(deploys, penalty)
}

// score is the one scoring formula: live deploys earn points; every deploy's bug penalty and
// each whole minute of downtime cost them.
func (g *Game) score(deploys, penalty int) int {
	return g.lvl.DeployPoints*deploys - penalty - g.lvl.DowntimePenaltyPerMinute*(g.downtime/TicksPerMinute)
}

func ptr(n int) *int { return &n }
