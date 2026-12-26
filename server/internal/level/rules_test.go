package level_test

// Spec 0006 items 11 and 12: the loader applies the validator to balance pipelines, and
// refuses blocks under 1 minute or 1 runner.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/level"
)

// rulesPublic offers Canary and requires only what each case says.
func rulesPublic(required string) string {
	return `name: rules
seed: 1
brief: A level for the rule tests.
run_minutes: 30
runners: 2
available_blocks: [lint, unit, build, canary, prod]
required_blocks: ` + required + `
blocks:
  lint: {minutes: 1, runners: 1}
  unit: {minutes: 1, runners: 1}
  build: {minutes: 1, runners: 1}
  canary: {minutes: 1, runners: 1}
  prod: {minutes: 1, runners: 1}
`
}

// rulesTuning is a complete tuning file with the given balance pipelines.
func rulesTuning(pipelines string) string {
	return `commit_interval_minutes: {min: 1, max: 3}
bug_mix: {style: 100}
blocks:
  lint: {catch: {style: 900}, flaky: 0}
  unit: {flaky: 0}
  build: {flaky: 0}
  canary: {flaky: 0}
  prod: {flaky: 0}
flaky_timeout_minutes: 5
incident_delay_minutes: {style: 1, logic: 2, integration: 3, vulnerability: 4, production-only: 5}
deploy_points: 10
bug_penalty: {style: 1, logic: 2, integration: 3, vulnerability: 4, production-only: 5}
downtime_penalty_per_minute: 2
star_thresholds: [10, 20, 30]
balance_pipelines:
` + pipelines
}

func balance(name, blocks, edges string) string {
	return "  " + name + ":\n    blocks: " + blocks + "\n    edges: " + edges + "\n"
}

// message is the error without the temporary directory, whose path holds the test's name.
func message(err error, path string) string {
	return strings.ReplaceAll(err.Error(), filepath.Dir(path), "")
}

func writeRules(t *testing.T, public, tuning string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"rules.yaml": public, "rules.tuning.yaml": tuning} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "rules.yaml")
}

const (
	okBlocks = "[build, prod]"
	okEdges  = "[[start, build], [build, prod]]"
)

func TestLoadRefusesABalancePipelineThatBreaksARule(t *testing.T) { // spec 0006 item 11
	ok := func(name string) string { return balance(name, okBlocks, okEdges) }
	canaryNotLast := func(name string) string {
		return balance(name, "[build, canary, prod]", "[[start, build], [build, canary], [canary, prod], [build, prod]]")
	}
	cases := []struct {
		name, required, pipelines, pipeline string
		block                               string // the UI name in the first error's message
	}{
		{"minimum without Build, which the level doesn't list as required", "[prod]",
			balance("minimum", "[prod]", "[[start, prod]]") + ok("reasonable"), "minimum", "Build"},
		{"reasonable with Canary not last", "[build, prod]",
			ok("minimum") + canaryNotLast("reasonable"), "reasonable", "Canary"},
		{"another balance pipeline with Canary not last", "[build, prod]",
			ok("minimum") + ok("reasonable") + canaryNotLast("fancy"), "fancy", "Canary"},
		{"the first error: the missing block before Canary not last", "[build, prod]",
			ok("minimum") + ok("reasonable") +
				balance("fancy", "[canary, prod]", "[[start, canary], [canary, prod], [start, prod]]"),
			"fancy", "Build"},
		// The validator replaces the loader's own required-block check.
		{"a required block missing", "[lint, build, prod]",
			balance("minimum", okBlocks, okEdges) +
				balance("reasonable", "[lint, build, prod]", "[[start, lint], [lint, build], [build, prod]]"),
			"minimum", "Lint"},
		{"a block not connected", "[build, prod]",
			ok("minimum") + balance("reasonable", "[unit, build, prod]", "[[start, build], [build, prod], [start, unit]]"),
			"reasonable", "Unit tests"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeRules(t, rulesPublic(c.required), rulesTuning(c.pipelines))
			_, err := level.Load(path)
			if err == nil {
				t.Fatalf("Load accepted the pipeline %q", c.pipeline)
			}
			for _, w := range []string{"rules.tuning.yaml", c.pipeline, c.block} {
				if !strings.Contains(message(err, path), w) {
					t.Errorf("error %q does not contain %q", message(err, path), w)
				}
			}
		})
	}
}

func TestLoadRefusesABlockUnderOneMinuteOrOneRunner(t *testing.T) { // spec 0006 item 12
	// No balance pipeline uses unit, so only the loader's own check can refuse it.
	tuning := rulesTuning(balance("minimum", okBlocks, okEdges) + balance("reasonable", okBlocks, okEdges))
	for field, spec := range map[string]string{
		"minutes": "unit: {minutes: 0, runners: 1}",
		"runners": "unit: {minutes: 1, runners: 0}",
	} {
		t.Run(field, func(t *testing.T) {
			public := strings.Replace(rulesPublic("[build, prod]"), "unit: {minutes: 1, runners: 1}", spec, 1)
			path := writeRules(t, public, tuning)
			_, err := level.Load(path)
			if err == nil {
				t.Fatalf("Load accepted %s", spec)
			}
			for _, w := range []string{"rules.yaml", "blocks.unit." + field} {
				if !strings.Contains(message(err, path), w) {
					t.Errorf("error %q does not contain %q", message(err, path), w)
				}
			}
		})
	}
}
