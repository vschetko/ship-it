package level_test

// Spec 0003 items 1-4: the level loader and the sample levels.
// Spec 0004 items 8-10: balance_pipelines, File, and the sample pipelines.

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

func TestLoadReadsPublicAndTuningFilesIntoOneLevel(t *testing.T) { // item 3
	f, err := level.Load(filepath.Join("testdata", "valid", "level.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	lvl := f.Level // spec 0004 item 9: callers move to File.Level
	if lvl.Name != "tiny" || lvl.Brief != "A tiny level for loader tests." || lvl.RunMinutes != 30 || lvl.Runners != 2 {
		t.Errorf("public fields: name %q brief %q run_minutes %d runners %d", lvl.Name, lvl.Brief, lvl.RunMinutes, lvl.Runners)
	}
	if want := []sim.BlockKind{sim.Lint, sim.Build, sim.Prod}; !reflect.DeepEqual(lvl.Available, want) {
		t.Errorf("Available = %v, want %v", lvl.Available, want)
	}
	if want := []sim.BlockKind{sim.Build, sim.Prod}; !reflect.DeepEqual(lvl.Required, want) {
		t.Errorf("Required = %v, want %v", lvl.Required, want)
	}
	wantLint := sim.BlockSpec{Minutes: 1, Runners: 1, Catch: map[sim.BugType]int{sim.Style: 900}, Flaky: 50}
	if got := lvl.Blocks[sim.Lint]; !reflect.DeepEqual(got, wantLint) {
		t.Errorf("Blocks[lint] = %+v, want %+v", got, wantLint)
	}
	if got := lvl.Blocks[sim.Build]; got.Minutes != 2 || got.Runners != 1 || got.Catch[sim.Logic] != 500 || got.Flaky != 0 {
		t.Errorf("Blocks[build] = %+v, want 2 minutes, 1 runner, catch logic 500, flaky 0", got)
	}
	if lvl.CommitIntervalMin != 1 || lvl.CommitIntervalMax != 3 {
		t.Errorf("commit interval %d..%d, want 1..3", lvl.CommitIntervalMin, lvl.CommitIntervalMax)
	}
	if lvl.BugMix[sim.Style] != 100 || lvl.BugMix[sim.Logic] != 200 {
		t.Errorf("BugMix = %v", lvl.BugMix)
	}
	if lvl.FlakyTimeoutMinutes != 5 || lvl.DeployPoints != 10 || lvl.DowntimePenaltyPerMinute != 2 {
		t.Errorf("flaky timeout %d deploy points %d downtime penalty %d, want 5, 10, 2",
			lvl.FlakyTimeoutMinutes, lvl.DeployPoints, lvl.DowntimePenaltyPerMinute)
	}
	wantDelay := map[sim.BugType]int{sim.Style: 1, sim.Logic: 2, sim.IntegrationBug: 3, sim.Vulnerability: 4, sim.ProductionOnly: 5}
	if !reflect.DeepEqual(lvl.IncidentDelayMinutes, wantDelay) {
		t.Errorf("IncidentDelayMinutes = %v, want %v", lvl.IncidentDelayMinutes, wantDelay)
	}
	if !reflect.DeepEqual(lvl.BugPenalty, wantDelay) { // the same numbers 1..5 in the file
		t.Errorf("BugPenalty = %v, want %v", lvl.BugPenalty, wantDelay)
	}
	if lvl.StarThresholds != [3]int{10, 20, 30} {
		t.Errorf("StarThresholds = %v", lvl.StarThresholds)
	}
}

func TestLoadErrorsNameTheFileAndTheField(t *testing.T) { // item 3
	cases := []struct {
		dir   string
		file  string // the file the error must name
		field string // the field (or value) it must name
	}{
		{"unknown_field_public", "level.yaml", "colour"},
		{"unknown_field_tuning", "level.tuning.yaml", "bonus_points"},
		{"missing_public_field", "level.yaml", "runners"},
		{"missing_tuning_field", "level.tuning.yaml", "deploy_points"},
		{"negative_number", "level.yaml", "minutes"},
		{"rate_above_1000", "level.tuning.yaml", "flaky"},
		{"bug_mix_above_1000", "level.tuning.yaml", "bug_mix"},
		{"interval_min_above_max", "level.tuning.yaml", "commit_interval_minutes"},
		{"thresholds_not_ascending", "level.tuning.yaml", "star_thresholds"},
		{"unknown_block", "level.yaml", "teleport"},
		{"no_tuning_file", "level.tuning.yaml", "level.tuning.yaml"},
	}
	for _, c := range cases {
		t.Run(c.dir, func(t *testing.T) {
			_, err := level.Load(filepath.Join("testdata", c.dir, "level.yaml"))
			if err == nil {
				t.Fatalf("Load accepted testdata/%s", c.dir)
			}
			if !strings.Contains(err.Error(), c.file) {
				t.Errorf("error %q does not name the file %q", err, c.file)
			}
			if !strings.Contains(err.Error(), c.field) {
				t.Errorf("error %q does not name the field %q", err, c.field)
			}
		})
	}
}

func TestLoadMissingPublicFileIsAnError(t *testing.T) { // item 3
	_, err := level.Load(filepath.Join("testdata", "does_not_exist", "level.yaml"))
	if err == nil || !strings.Contains(err.Error(), "level.yaml") {
		t.Errorf("Load of a missing file: err = %v, want an error naming the file", err)
	}
}

func samplePath(name string) string {
	return filepath.Join("..", "..", "..", "levels", "samples", name+".yaml")
}

func TestSampleLinearLoadsAndSimNewAcceptsItsPipeline(t *testing.T) { // items 1, 4
	f, err := level.Load(samplePath("sample-linear"))
	if err != nil {
		t.Fatalf("Load(sample-linear): %v", err)
	}
	lvl := f.Level
	if lvl.Name != "sample-linear" || lvl.RunMinutes != 60 || lvl.Runners != 2 {
		t.Errorf("name %q run_minutes %d runners %d, want sample-linear, 60, 2", lvl.Name, lvl.RunMinutes, lvl.Runners)
	}
	want := []sim.BlockKind{sim.Lint, sim.Unit, sim.Build, sim.Prod}
	if !reflect.DeepEqual(lvl.Available, want) {
		t.Errorf("Available = %v, want %v", lvl.Available, want)
	}
	p := sim.Pipeline{Blocks: want, Edges: []sim.Edge{
		{From: sim.Start, To: "lint"}, {From: "lint", To: "unit"}, {From: "unit", To: "build"}, {From: "build", To: "prod"},
	}}
	if _, err := sim.New(lvl, p, 1); err != nil {
		t.Errorf("sim.New refused the pipeline of sample-linear's brief: %v", err)
	}
}

func TestSampleParallelLoadsAndSimNewAcceptsItsPipeline(t *testing.T) { // items 1, 4
	f, err := level.Load(samplePath("sample-parallel"))
	if err != nil {
		t.Fatalf("Load(sample-parallel): %v", err)
	}
	lvl := f.Level
	if lvl.Name != "sample-parallel" || lvl.RunMinutes != 60 || lvl.Runners != 3 {
		t.Errorf("name %q run_minutes %d runners %d, want sample-parallel, 60, 3", lvl.Name, lvl.RunMinutes, lvl.Runners)
	}
	if lvl.Blocks[sim.Integration].Runners != 2 {
		t.Errorf("integration needs %d runners, want 2", lvl.Blocks[sim.Integration].Runners)
	}
	all := []sim.BlockKind{sim.Lint, sim.Unit, sim.Integration, sim.Build, sim.Security, sim.Canary, sim.Prod}
	if !reflect.DeepEqual(lvl.Available, all) {
		t.Errorf("Available = %v, want %v", lvl.Available, all)
	}
	e := func(a, b string) sim.Edge { return sim.Edge{From: a, To: b} }
	p := sim.Pipeline{Blocks: all, Edges: []sim.Edge{
		e(sim.Start, "lint"), e("lint", "unit"), e("lint", "integration"), e("lint", "security"),
		e("unit", "build"), e("integration", "build"), e("security", "build"),
		e("build", "canary"), e("canary", "prod"),
	}}
	if _, err := sim.New(lvl, p, 1); err != nil {
		t.Errorf("sim.New refused the pipeline of sample-parallel's brief: %v", err)
	}
}

func TestSampleLevelsHaveTheTuningFieldsSet(t *testing.T) { // item 2: nonzero rates in both samples
	for _, name := range []string{"sample-linear", "sample-parallel"} {
		f, err := level.Load(samplePath(name))
		if err != nil {
			t.Fatalf("Load(%s): %v", name, err)
		}
		lvl := f.Level
		mix := 0
		for _, v := range lvl.BugMix {
			mix += v
		}
		catch, flaky := 0, 0
		for _, b := range lvl.Blocks {
			flaky += b.Flaky
			for _, c := range b.Catch {
				catch += c
			}
		}
		if mix == 0 || catch == 0 || flaky == 0 {
			t.Errorf("%s: bug mix %d, total catch %d, total flaky %d; each must be nonzero", name, mix, catch, flaky)
		}
		if lvl.FlakyTimeoutMinutes <= 0 || lvl.DeployPoints <= 0 || lvl.CommitIntervalMin <= 0 || lvl.CommitIntervalMax < lvl.CommitIntervalMin {
			t.Errorf("%s: timeout %d, deploy points %d, interval %d..%d", name, lvl.FlakyTimeoutMinutes, lvl.DeployPoints, lvl.CommitIntervalMin, lvl.CommitIntervalMax)
		}
	}
}

// ---- spec 0004 items 8-10: balance pipelines ----

func edgeList(p sim.Pipeline) []string {
	out := []string{}
	for _, e := range p.Edges {
		out = append(out, e.From+">"+e.To)
	}
	slices.Sort(out)
	return out
}

func blockList(p sim.Pipeline) []string {
	out := []string{}
	for _, b := range p.Blocks {
		out = append(out, string(b))
	}
	slices.Sort(out)
	return out
}

func TestLoadReturnsTheBalancePipelinesSortedByName(t *testing.T) { // items 8, 9
	f, err := level.Load(filepath.Join("testdata", "valid", "level.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	names := []string{}
	for _, p := range f.Pipelines {
		names = append(names, p.Name)
	}
	if want := []string{"alpha", "minimum", "reasonable"}; !slices.Equal(names, want) {
		t.Fatalf("pipeline names = %v, want %v (sorted by name; other names are allowed)", names, want)
	}
	minimum, ok := f.Pipeline("minimum")
	if !ok {
		t.Fatal("File.Pipeline(minimum) = not found")
	}
	if want := []sim.BlockKind{sim.Build, sim.Prod}; !reflect.DeepEqual(minimum.Blocks, want) {
		t.Errorf("minimum blocks = %v, want %v (in the order of the file)", minimum.Blocks, want)
	}
	if want := []sim.Edge{{From: sim.Start, To: "build"}, {From: "build", To: "prod"}}; !reflect.DeepEqual(minimum.Edges, want) {
		t.Errorf("minimum edges = %v, want %v", minimum.Edges, want)
	}
	reasonable, _ := f.Pipeline("reasonable")
	if want := []sim.BlockKind{sim.Lint, sim.Build, sim.Prod}; !reflect.DeepEqual(reasonable.Blocks, want) {
		t.Errorf("reasonable blocks = %v, want %v", reasonable.Blocks, want)
	}
	alpha, _ := f.Pipeline("alpha")
	if want := []string{"build>prod", "lint>prod", "start>build", "start>lint"}; !slices.Equal(edgeList(alpha.Pipeline), want) {
		t.Errorf("alpha edges = %v, want %v", edgeList(alpha.Pipeline), want)
	}
	if _, ok := f.Pipeline("nope"); ok {
		t.Errorf("File.Pipeline(nope) found a pipeline that is not in the file")
	}
	for _, p := range f.Pipelines {
		if _, err := sim.New(f.Level, p.Pipeline, 1); err != nil {
			t.Errorf("sim.New refused the loaded pipeline %q: %v", p.Name, err)
		}
	}
}

func TestLoadBalancePipelinesErrorsNameTheFileAndThePipeline(t *testing.T) { // items 8, 9
	cases := []struct {
		dir   string
		wants []string // every one must appear in the error
	}{
		{"bp_absent", []string{"level.tuning.yaml", "balance_pipelines"}},
		{"bp_no_minimum", []string{"level.tuning.yaml", "balance_pipelines", "minimum"}},
		{"bp_no_reasonable", []string{"level.tuning.yaml", "balance_pipelines", "reasonable"}},
		{"bp_missing_blocks", []string{"level.tuning.yaml", "balance_pipelines.reasonable", "blocks"}},
		{"bp_missing_edges", []string{"level.tuning.yaml", "balance_pipelines.reasonable", "edges"}},
		{"bp_unknown_block", []string{"level.tuning.yaml", "balance_pipelines.reasonable", "teleport"}},
		{"bp_edge_not_a_pair", []string{"level.tuning.yaml", "balance_pipelines.reasonable", "edges[1]"}},
		{"bp_edge_of_one", []string{"level.tuning.yaml", "balance_pipelines.minimum", "edges[1]"}},
		{"bp_minimum_not_required", []string{"level.tuning.yaml", "balance_pipelines.minimum", "lint"}},
		{"bp_unknown_field", []string{"level.tuning.yaml", "colour"}},
		// review fix: every balance pipeline must contain all the required blocks
		{"bp_minimum_lacks_required", []string{"level.tuning.yaml", "balance_pipelines.minimum", "Build"}},
		{"bp_reasonable_lacks_required", []string{"level.tuning.yaml", "balance_pipelines.reasonable", "Build"}},
	}
	for _, c := range cases {
		t.Run(c.dir, func(t *testing.T) {
			_, err := level.Load(filepath.Join("testdata", c.dir, "level.yaml"))
			if err == nil {
				t.Fatalf("Load accepted testdata/%s", c.dir)
			}
			for _, w := range c.wants {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}

func TestLoadRefusesAPipelineSimNewRefusesAndSaysWhy(t *testing.T) { // item 9: "with its cause"
	f, err := level.Load(filepath.Join("testdata", "valid", "level.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// minimum of bp_sim_refuses: build is not on a path from start to prod.
	bad := sim.Pipeline{Blocks: []sim.BlockKind{sim.Build, sim.Prod}, Edges: []sim.Edge{{From: sim.Start, To: "prod"}}}
	_, cause := sim.New(f.Level, bad, 1)
	if cause == nil {
		t.Fatal("sim.New accepted a block that is not on a path from start to prod; the fixture is wrong")
	}
	_, err = level.Load(filepath.Join("testdata", "bp_sim_refuses", "level.yaml"))
	if err == nil {
		t.Fatal("Load accepted a pipeline that sim.New refuses")
	}
	// The validator refuses it first, in the player's words (spec 0006 item 11, D31).
	for _, w := range []string{"level.tuning.yaml", "balance_pipelines.minimum", "not_connected", "Build"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not contain %q", err, w)
		}
	}
}

func TestSamplePipelines(t *testing.T) { // item 10
	e := func(a, b string) string { return a + ">" + b }
	cases := []struct {
		sample, name string
		blocks       []string // sorted
		edges        []string // sorted
	}{
		{"sample-linear", "minimum", []string{"build", "prod"}, []string{e("build", "prod"), e("start", "build")}},
		{"sample-linear", "reasonable", []string{"build", "lint", "prod", "unit"},
			[]string{e("build", "prod"), e("lint", "unit"), e("start", "lint"), e("unit", "build")}},
		{"sample-parallel", "minimum", []string{"build", "prod", "security"},
			[]string{e("build", "prod"), e("security", "build"), e("start", "security")}},
		{"sample-parallel", "reasonable", []string{"build", "canary", "integration", "lint", "prod", "security", "unit"},
			[]string{e("build", "canary"), e("canary", "prod"), e("integration", "build"), e("lint", "integration"),
				e("lint", "security"), e("lint", "unit"), e("security", "build"), e("start", "lint"), e("unit", "build")}},
	}
	for _, c := range cases {
		t.Run(c.sample+"/"+c.name, func(t *testing.T) {
			f, err := level.Load(samplePath(c.sample))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			p, ok := f.Pipeline(c.name)
			if !ok {
				t.Fatalf("%s has no %s pipeline", c.sample, c.name)
			}
			if got := blockList(p.Pipeline); !slices.Equal(got, c.blocks) {
				t.Errorf("blocks = %v, want %v", got, c.blocks)
			}
			if got := edgeList(p.Pipeline); !slices.Equal(got, c.edges) {
				t.Errorf("edges = %v, want %v", got, c.edges)
			}
			if _, err := sim.New(f.Level, p.Pipeline, 1); err != nil {
				t.Errorf("sim.New refused it: %v", err)
			}
		})
	}
}
