package level_test

// Spec 0003 items 1-4: the level loader and the sample levels.

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

func TestLoadReadsPublicAndTuningFilesIntoOneLevel(t *testing.T) { // item 3
	lvl, err := level.Load(filepath.Join("testdata", "valid", "level.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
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
	lvl, err := level.Load(samplePath("sample-linear"))
	if err != nil {
		t.Fatalf("Load(sample-linear): %v", err)
	}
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
	lvl, err := level.Load(samplePath("sample-parallel"))
	if err != nil {
		t.Fatalf("Load(sample-parallel): %v", err)
	}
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
		lvl, err := level.Load(samplePath(name))
		if err != nil {
			t.Fatalf("Load(%s): %v", name, err)
		}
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
