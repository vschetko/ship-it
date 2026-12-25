package balance_test

// Spec 0004 items 12, 15, 19, 21: Main, the command line of cmd/balance.

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/balance"
)

const (
	passPath = "testdata/pass/level.yaml"
	failPath = "testdata/fail/level.yaml"
)

func runMain(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = balance.Main(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestMainUsageErrorsExitTwoWithAMessageOnStderr(t *testing.T) { // items 12, 21
	cases := map[string][]string{
		"unknown flag":              {"-bogus", passPath},
		"seeds zero":                {"-seeds", "0", passPath},
		"seeds above the cap":       {"-seeds", "100001", passPath},
		"seeds not a number":        {"-seeds", "abc", passPath},
		"first not a number":        {"-first", "abc", passPath},
		"unknown policy":            {"-policy", "foo", passPath},
		"no level path":             {"-seeds", "5"},
		"redact without check":      {"-redact", passPath},
		"redact with json":          {"-check", "-redact", "-json", passPath},
		"level file does not exist": {"-seeds", "5", "testdata/nope/level.yaml"},
		"level fails to load":       {"-seeds", "5", "../level/testdata/bp_absent/level.yaml"},
	}
	for name, args := range cases {
		code, out, errs := runMain(args...)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
		if strings.TrimSpace(errs) == "" {
			t.Errorf("%s: no message on stderr", name)
		}
		if out != "" {
			t.Errorf("%s: stdout %q, want empty", name, out)
		}
	}
}

func TestMainPrintsATableByDefaultAndExitsZero(t *testing.T) { // items 12, 13, 15
	code, out, errs := runMain("-seeds", "10", passPath)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errs)
	}
	for _, want := range []string{"passlevel", "minimum", "reasonable", "baseline", "best play", "human-like"} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "PASS") || strings.Contains(out, "FAIL") {
		t.Errorf("verdict lines without -check:\n%s", out)
	}
}

type jsonOut struct {
	Rows   []balance.Row     `json:"rows"`
	Checks []balance.Verdict `json:"checks"`
}

func decodeOne(t *testing.T, out string) jsonOut {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	var o jsonOut
	if err := dec.Decode(&o); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if dec.More() {
		t.Errorf("more than one JSON value:\n%s", out)
	}
	return o
}

func TestMainJSONUsesFirstSeedsAndPolicy(t *testing.T) { // items 12, 13, 15, 17
	code, out, errs := runMain("-json", "-first", "7", "-seeds", "5", "-policy", "idle", passPath)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errs)
	}
	o := decodeOne(t, out)
	if len(o.Rows) != 2 || len(o.Checks) != 0 || !strings.Contains(out, `"checks":[]`) {
		t.Fatalf("rows %d, checks %v; want 2 rows (minimum, reasonable) and checks []:\n%s", len(o.Rows), o.Checks, out)
	}
	for _, r := range o.Rows {
		if r.FirstSeed != 7 || r.Seeds != 5 || r.Policy.Name != "idle" {
			t.Errorf("row %+v: want first seed 7, 5 seeds, idle", r)
		}
	}
}

func TestMainCheckExitCodesAndOutputOrder(t *testing.T) { // items 19, 20
	code, out, errs := runMain("-check", "-seeds", "20", passPath)
	if code != 0 {
		t.Fatalf("pass: exit %d, stderr %q", code, errs)
	}
	i, j := strings.Index(out, "best play"), strings.Index(out, "PASS passlevel: wins 1000‰, median 0 vs ")
	if i < 0 || j < 0 || i > j || !strings.Contains(out, ", mean 0.0 vs ") {
		t.Errorf("want the report, then the PASS line:\n%s", out)
	}
	code, out, _ = runMain("-check", "-seeds", "20", failPath)
	if code != 1 {
		t.Errorf("fail: exit %d, want 1", code)
	}
	if !strings.Contains(out, "FAIL faillevel: wins 0‰, ") || !strings.HasSuffix(strings.TrimSpace(out), "(failed: win share, median, mean)") {
		t.Errorf("FAIL line missing:\n%s", out)
	}
	code, out, _ = runMain("-check", "-seeds", "20", passPath, failPath)
	if code != 1 || !strings.Contains(out, "PASS passlevel") || !strings.Contains(out, "FAIL faillevel") {
		t.Errorf("mixed: exit %d, output:\n%s", code, out)
	}
	if code, _, _ := runMain("-seeds", "20", failPath); code != 0 {
		t.Errorf("a failing level without -check: exit %d, want 0", code)
	}
}

func TestMainJSONWithCheckHoldsTheVerdictsAndNoVerdictLines(t *testing.T) { // items 15, 19
	code, out, _ := runMain("-json", "-check", "-seeds", "5", "-policy", "idle", failPath)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	o := decodeOne(t, out)
	if len(o.Checks) != 1 || o.Checks[0].Level != "faillevel" || o.Checks[0].Pass {
		t.Errorf("checks = %+v", o.Checks)
	}
	if strings.Contains(out, "FAIL faillevel") {
		t.Errorf("verdict lines printed with -json")
	}
}

func TestMainRedactPrintsOnlyVerdictLinesWithNoNumbers(t *testing.T) { // item 21
	code, out, _ := runMain("-check", "-redact", "-seeds", "20", passPath, failPath)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := "PASS passlevel\nFAIL faillevel (failed: win share, median, mean)\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	if strings.ContainsAny(strings.NewReplacer("passlevel", "", "faillevel", "").Replace(out), "0123456789‰") {
		t.Errorf("redacted output has digits: %q", out)
	}
}

func TestMainBothSamplesPassCheckRedacted(t *testing.T) { // item 20
	code, out, errs := runMain("-check", "-redact", "-policy", "idle",
		"../../../levels/samples/sample-linear.yaml", "../../../levels/samples/sample-parallel.yaml")
	if code != 0 || out != "PASS sample-linear\nPASS sample-parallel\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
}

func TestMainRedactHidesLoadErrorDetails(t *testing.T) { // item 21, review fix: stderr is in CI logs too
	// This level's error names a block of the hidden reference pipeline ("lint").
	path := "../level/testdata/bp_minimum_not_required/level.yaml"
	_, _, plain := runMain("-check", "-seeds", "5", path)
	if !strings.Contains(plain, `"lint"`) {
		t.Fatalf("the fixture's error no longer names the block; stderr: %q", plain)
	}
	code, out, errs := runMain("-check", "-redact", "-seeds", "5", path)
	if code != 2 || out != "" {
		t.Errorf("exit %d, stdout %q; want 2 and nothing", code, out)
	}
	if strings.Contains(errs, `"lint"`) || strings.Contains(errs, "required block") || !strings.Contains(errs, path) {
		t.Errorf("redacted stderr leaks details or doesn't name the file: %q", errs)
	}
}
