package sim_test

// Spec 0003 item 35 (ADR 0001): the same seed and commands give the same event log, byte for
// byte. determinismSeeds is 500, or 50 under the race detector (see the two seeds_*_test.go
// files).

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/vschetko/ship-it/server/internal/sim"
)

func logBytes(t *testing.T, evs []sim.Event, res sim.Result) []byte {
	t.Helper()
	b, err := json.Marshal(struct {
		Events []sim.Event `json:"events"`
		Result sim.Result  `json:"result"`
	}{evs, res})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDeterminism(t *testing.T) {
	for _, name := range sampleNames {
		lvl := loadSample(t, name)
		pipe := samplePipeline(name)
		for _, pol := range []policy{policyNone, policyRetry, policyRollback} {
			t.Run(name+"/"+pol.name, func(t *testing.T) {
				for seed := uint64(1); seed <= determinismSeeds; seed++ {
					e1, r1, _ := drive(t, lvl, pipe, seed, pol)
					e2, r2, _ := drive(t, lvl, pipe, seed, pol)
					a, b := logBytes(t, e1, r1), logBytes(t, e2, r2)
					if !bytes.Equal(a, b) {
						t.Fatalf("seed %d: two runs of the same game gave different event logs", seed)
					}
					if len(e1) == 0 || e1[len(e1)-1].Kind != sim.EvRunEnded {
						t.Fatalf("seed %d: the log does not end with run_ended", seed)
					}
				}
			})
		}
	}
}

func TestDeterminismReplayOfTheCommandLogReproducesTheRun(t *testing.T) { // ADR 0001: seed + command log reproduce the run
	for _, name := range sampleNames {
		lvl := loadSample(t, name)
		pipe := samplePipeline(name)
		for seed := uint64(1); seed <= 20; seed++ {
			stepped, res, cmds := drive(t, lvl, pipe, seed, policyRecover)
			g, err := sim.New(lvl, pipe, seed)
			if err != nil {
				t.Fatal(err)
			}
			replayed, err := g.Advance(g.End(), cmds)
			if err != nil {
				t.Fatalf("%s seed %d: replay: %v", name, seed, err)
			}
			res2, _ := g.Result()
			if !bytes.Equal(logBytes(t, stepped, res), logBytes(t, replayed, res2)) {
				t.Fatalf("%s seed %d: replaying the command log in one Advance gave a different run", name, seed)
			}
		}
	}
}

func TestSampleLevelsExerciseCatchesFailuresDropsIncidentsAndRecovery(t *testing.T) { // item 1 / contract: nonzero rates
	for _, name := range sampleNames {
		lvl := loadSample(t, name)
		pipe := samplePipeline(name)
		seen := map[sim.EventKind]bool{}
		for seed := uint64(1); seed <= 50; seed++ {
			for _, pol := range []policy{policyNone, policyRecover} {
				evs, _, _ := drive(t, lvl, pipe, seed, pol)
				for _, e := range evs {
					seen[e.Kind] = true
				}
			}
		}
		for _, k := range []sim.EventKind{
			sim.EvCommitArrived, sim.EvJobQueued, sim.EvJobStarted, sim.EvJobCompleted, sim.EvJobFailed,
			sim.EvCommitRejected, sim.EvCommitDeployed, sim.EvCommitDropped,
			sim.EvIncidentStarted, sim.EvIncidentResolved, sim.EvRollback, sim.EvRetry, sim.EvRunEnded,
		} {
			if !seen[k] {
				t.Errorf("%s: no %s event over 50 seeds with and without the recover policy", name, k)
			}
		}
		if name == "sample-parallel" && !seen[sim.EvJobCancelled] { // parallel branches: a catch cancels siblings
			t.Errorf("%s: no job_cancelled event over 50 seeds", name)
		}
	}
}
