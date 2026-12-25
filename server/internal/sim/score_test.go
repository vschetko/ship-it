package sim_test

// Spec 0005 item 16 (D29): Game.Score, the score so far, by the final result's formula.

import (
	"testing"

	"github.com/vschetko/ship-it/server/internal/sim"
)

func TestScoreSoFar(t *testing.T) { // spec 0005 item 16
	l := tinyLevel()
	l.CommitIntervalMin, l.CommitIntervalMax = 100, 100 // one commit
	l.BugMix = map[sim.BugType]int{sim.Logic: 1000}
	l.BugPenalty[sim.Logic] = 16
	l.IncidentDelayMinutes[sim.Logic] = 1
	l.DowntimePenaltyPerMinute = 2
	g, err := sim.New(l, chain(prod), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Score(); got != 0 {
		t.Errorf("score before the first tick = %d, want 0", got)
	}
	steps := []struct {
		to   sim.Tick
		cmds []sim.Command
		want int
		why  string
	}{
		{0, nil, 0, "no deploy yet"},
		{9, nil, 0, "no deploy yet"},
		{10, nil, -6, "one deploy (10) less its bug penalty (16)"},
		{28, nil, -6, "9 ticks of downtime are no whole minute"},
		{29, nil, -8, "one minute of downtime"},
		{30, []sim.Command{sim.Rollback(30)}, -18, "the deploy is reverted, its penalty and downtime stay"},
		{100, nil, -18, "the run has ended"},
	}
	for _, s := range steps {
		if _, err := g.Advance(s.to, s.cmds); err != nil {
			t.Fatal(err)
		}
		if got := g.Score(); got != s.want {
			t.Errorf("score at tick %d = %d, want %d: %s", s.to, got, s.want, s.why)
		}
	}
	r, ok := g.Result()
	if !ok || r.Score != g.Score() {
		t.Errorf("Result().Score = %d (ended %v), Score() = %d; want equal", r.Score, ok, g.Score())
	}
}
