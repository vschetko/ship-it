package balance_test

// Spec 0004 items 13, 16, 17, 18, 20: Measure, Score and Check.

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/balance"
	"github.com/vschetko/ship-it/server/internal/bot"
	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

func loadLevelAt(t *testing.T, path string) balance.Level {
	t.Helper()
	f, err := level.Load(path)
	if err != nil {
		t.Fatalf("level.Load(%s): %v", path, err)
	}
	return balance.Level{Path: path, File: f}
}

// loadTestLevel loads testdata/<dir>/level.yaml and returns its sim.Level too.
func loadTestLevel(t *testing.T, dir string) (sim.Level, balance.Level) {
	t.Helper()
	l := loadLevelAt(t, filepath.Join("testdata", dir, "level.yaml"))
	return l.File.Level, l
}

func sampleLevel(t *testing.T, name string) balance.Level {
	return loadLevelAt(t, filepath.Join("..", "..", "..", "levels", "samples", name+".yaml"))
}

func allPolicies(t *testing.T) []balance.PolicySpec {
	t.Helper()
	p, err := balance.Policies("all")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestScoreIsTheResultPerSeedInSeedOrder(t *testing.T) { // items 16, 17
	lvl, l := loadTestLevel(t, "noisy")
	p, _ := l.File.Pipeline("minimum")
	spec := balance.PolicySpec{Name: "attentive-30", Delay: 30}
	for _, workers := range []int{1, 3} {
		got, err := balance.Score(context.Background(), lvl, p.Pipeline, spec, 5, 4, workers)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 4 {
			t.Fatalf("%d results, want 4", len(got))
		}
		for i, res := range got {
			run, err := bot.Play(lvl, p.Pipeline, uint64(5+i), bot.Attentive(30))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(res, run.Result) {
				t.Errorf("workers %d: result %d is not the result of seed %d", workers, i, 5+i)
			}
		}
	}
}

func TestMeasureRowsAreInLevelPipelinePolicyOrder(t *testing.T) { // item 13
	_, noisy := loadTestLevel(t, "noisy")
	_, pass := loadTestLevel(t, "pass")
	rows, err := balance.Measure(context.Background(), []balance.Level{noisy, pass},
		balance.Options{First: 7, Seeds: 5, Policies: allPolicies(t), Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Level+"/"+r.Pipeline+"/"+r.Policy.Name)
		if r.FirstSeed != 7 || r.Seeds != 5 {
			t.Errorf("row %v: first seed %d, seeds %d, want 7 and 5", got[len(got)-1], r.FirstSeed, r.Seeds)
		}
	}
	var want []string
	for _, l := range []string{"noisylevel:extra,minimum,reasonable", "passlevel:minimum,reasonable"} {
		name, pipes, _ := bytes.Cut([]byte(l), []byte(":"))
		for _, pn := range bytes.Split(pipes, []byte(",")) {
			for _, pol := range []string{"idle", "attentive-1", "attentive-30"} {
				want = append(want, string(name)+"/"+string(pn)+"/"+pol)
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("row order:\n got  %v\n want %v", got, want)
	}
}

func TestMeasureAggregatesAHandCheckableLevel(t *testing.T) { // items 13, 14
	_, l := loadTestLevel(t, "pass")
	rows, err := balance.Measure(context.Background(), []balance.Level{l},
		balance.Options{First: 1, Seeds: 20, Policies: allPolicies(t), Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Stars != [4]int{1000, 0, 0, 0} {
			t.Errorf("%s/%s: stars %v, want [1000 0 0 0]", r.Pipeline, r.Policy.Name, r.Stars)
		}
		if len(r.BugsInProd) != 5 {
			t.Errorf("%s/%s: bugs in prod has %d keys, want every bug type", r.Pipeline, r.Policy.Name, len(r.BugsInProd))
		}
		switch r.Pipeline {
		case "reasonable": // lint catches every commit: nothing deploys, score 0
			if r.Score != (balance.Stats{}) || r.Deploys != 0 || r.DowntimeMinutes != 0 || r.Rejected <= 0 || r.Rejected%10 != 0 {
				t.Errorf("reasonable/%s: score %+v deploys %d downtime %d rejected %d", r.Policy.Name, r.Score, r.Deploys, r.DowntimeMinutes, r.Rejected)
			}
			if r.LeadTime.Seeds != 0 || r.ChangeFailure.Seeds != 0 || r.TimeToRestore.Seeds != 0 {
				t.Errorf("reasonable/%s: metrics with no deploys must count 0 seeds: %+v %+v %+v", r.Policy.Name, r.LeadTime, r.ChangeFailure, r.TimeToRestore)
			}
		case "minimum": // build and prod only: every commit deploys with its bug
			if r.Policy.Name != "idle" {
				// Attentive reverts these deploys, and a reverted deploy doesn't count
				// (spec 0003 D12), so the deploy counts below hold for Idle only.
				break
			}
			if r.Score.Median >= 0 || r.Deploys <= 0 || r.BugsInProd[sim.Logic] <= 0 {
				t.Errorf("minimum/%s: score %+v deploys %d logic bugs %d", r.Policy.Name, r.Score, r.Deploys, r.BugsInProd[sim.Logic])
			}
			if r.ChangeFailure != (balance.Metric{Mean10: 10000, Seeds: 20}) {
				t.Errorf("minimum/%s: change failure %+v, want 1000 thousandths x10 over 20 seeds", r.Policy.Name, r.ChangeFailure)
			}
			if r.LeadTime != (balance.Metric{Mean10: 20, Seeds: 20}) {
				t.Errorf("minimum/%s: lead time %+v, want 2 minutes (20 tenths) over 20 seeds", r.Policy.Name, r.LeadTime)
			}
		}
	}
}

func TestMeasureWithOneWorkerEqualsManyWorkers(t *testing.T) { // item 16, run under -race in CI
	var levels []balance.Level
	for _, d := range []string{"pass", "fail", "noisy"} {
		_, l := loadTestLevel(t, d)
		levels = append(levels, l)
	}
	render := func(workers int) (json, table []byte, rows []balance.Row) {
		rows, err := balance.Measure(context.Background(), levels,
			balance.Options{First: 1, Seeds: 60, Policies: allPolicies(t), Workers: workers})
		if err != nil {
			t.Fatal(err)
		}
		var j, tb bytes.Buffer
		if err := balance.WriteJSON(&j, rows, nil); err != nil {
			t.Fatal(err)
		}
		if err := balance.WriteTable(&tb, rows); err != nil {
			t.Fatal(err)
		}
		return j.Bytes(), tb.Bytes(), rows
	}
	j1, t1, r1 := render(1)
	for _, w := range []int{2, 8} {
		j, tb, r := render(w)
		if !bytes.Equal(j, j1) || !bytes.Equal(tb, t1) || !reflect.DeepEqual(r, r1) {
			t.Errorf("%d workers gave different output from 1 worker", w)
		}
	}
}

func TestCancellingTheContextStopsWithItsError(t *testing.T) { // item 16
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	lvl, l := loadTestLevel(t, "noisy")
	p, _ := l.File.Pipeline("minimum")
	if _, err := balance.Measure(ctx, []balance.Level{l}, balance.Options{First: 1, Seeds: 1000, Policies: allPolicies(t), Workers: 2}); !errors.Is(err, context.Canceled) {
		t.Errorf("Measure: err = %v, want context.Canceled", err)
	}
	if _, err := balance.Score(ctx, lvl, p.Pipeline, balance.PolicySpec{Name: "idle"}, 1, 1000, 2); !errors.Is(err, context.Canceled) {
		t.Errorf("Score: err = %v, want context.Canceled", err)
	}
	if _, err := balance.Check(ctx, []balance.Level{l}, 1000, 2); !errors.Is(err, context.Canceled) {
		t.Errorf("Check: err = %v, want context.Canceled", err)
	}
}

func TestCheckVerdictsOnTheFixtureLevels(t *testing.T) { // items 18, 19
	_, pass := loadTestLevel(t, "pass")
	_, fail := loadTestLevel(t, "fail")
	vs, err := balance.Check(context.Background(), []balance.Level{pass, fail}, 20, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 2 || vs[0].Level != "passlevel" || vs[1].Level != "faillevel" {
		t.Fatalf("verdicts %+v, want passlevel then faillevel", vs)
	}
	if p := vs[0]; !p.Pass || p.WinShare != 1000 || p.MedianReasonable != 0 || p.Mean10Reasonable != 0 || p.MedianMinimum >= 0 || len(p.Failed) != 0 {
		t.Errorf("passlevel: %+v", p)
	}
	if f := vs[1]; f.Pass || f.WinShare != 0 || !reflect.DeepEqual(f.Failed, []string{"win share", "median", "mean"}) {
		t.Errorf("faillevel: %+v", f)
	}
}

func TestCheckUsesAttentiveBestPlayOnTheCheckSeeds(t *testing.T) { // items 17, 18
	lvl, l := loadTestLevel(t, "noisy")
	r, _ := l.File.Pipeline("reasonable")
	m, _ := l.File.Pipeline("minimum")
	best := balance.PolicySpec{Name: "attentive-1", Delay: 1}
	ctx := context.Background()
	rs, err := balance.Score(ctx, lvl, r.Pipeline, best, balance.CheckFirstSeed, 40, 1)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := balance.Score(ctx, lvl, m.Pipeline, best, balance.CheckFirstSeed, 40, 1)
	if err != nil {
		t.Fatal(err)
	}
	var rv, mv []int
	for i := range rs {
		rv, mv = append(rv, rs[i].Score), append(mv, ms[i].Score)
	}
	want := balance.Compare("noisylevel", rv, mv)
	got, err := balance.Check(ctx, []balance.Level{l}, 40, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("Check = %+v, want Compare over seeds 100001..100040 = %+v", got, want)
	}
}

func TestBothSampleLevelsPassTheCheck(t *testing.T) { // item 20
	vs, err := balance.Check(context.Background(), []balance.Level{sampleLevel(t, "sample-linear"), sampleLevel(t, "sample-parallel")}, balance.DefaultSeeds, 4)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		if !v.Pass {
			t.Errorf("%s fails the check: %+v", v.Level, v)
		}
	}
}

func TestScoreReportsTheLowestFailingSeedWhateverTheWorkerCount(t *testing.T) { // item 16, review fix
	lvl, l := loadTestLevel(t, "noisy")
	p, _ := l.File.Pipeline("minimum")
	// Score builds its policies from a PolicySpec, so no failing policy can be injected; a
	// pipeline sim.New refuses makes every seed fail instead. Each error names its seed, and
	// the one reported must be the lowest, seed 50, with any number of workers.
	bad := sim.Pipeline{Blocks: p.Blocks}
	for _, w := range []int{1, 4, 8} {
		_, err := balance.Score(context.Background(), lvl, bad, balance.PolicySpec{Name: "idle"}, 50, 40, w)
		if err == nil || !strings.Contains(err.Error(), "seed 50:") {
			t.Errorf("workers %d: err = %v, want the error of seed 50, the lowest", w, err)
		}
	}
}
