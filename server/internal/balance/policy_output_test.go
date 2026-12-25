package balance_test

// Spec 0004 items 13, 15 and 19: policies and output formats, on hand-made rows and verdicts.

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/balance"
	"github.com/vschetko/ship-it/server/internal/bot"
	"github.com/vschetko/ship-it/server/internal/sim"
)

func TestPolicies(t *testing.T) { // item 13
	idle := balance.PolicySpec{Name: "idle", Label: "baseline", Delay: 0}
	best := balance.PolicySpec{Name: "attentive-1", Label: "best play", Delay: 1}
	human := balance.PolicySpec{Name: "attentive-30", Label: "human-like", Delay: 30}
	cases := map[string][]balance.PolicySpec{
		"idle":      {idle},
		"attentive": {best, human},
		"all":       {idle, best, human},
	}
	for which, want := range cases {
		got, err := balance.Policies(which)
		if err != nil {
			t.Errorf("Policies(%q): %v", which, err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Policies(%q) = %+v, want %+v", which, got, want)
		}
	}
	for _, bad := range []string{"", "foo", "ALL", "attentive-1"} {
		if _, err := balance.Policies(bad); err == nil {
			t.Errorf("Policies(%q) accepted an unknown policy", bad)
		}
	}
}

func TestPolicySpecNewBuildsTheNamedBotPolicy(t *testing.T) { // item 13
	lvl, f := loadTestLevel(t, "noisy")
	p, _ := f.File.Pipeline("minimum")
	for _, c := range []struct {
		spec balance.PolicySpec
		mk   func() bot.Policy
	}{
		{balance.PolicySpec{Name: "idle"}, bot.Idle},
		{balance.PolicySpec{Name: "attentive-1", Delay: 1}, func() bot.Policy { return bot.Attentive(1) }},
		{balance.PolicySpec{Name: "attentive-30", Delay: 30}, func() bot.Policy { return bot.Attentive(30) }},
	} {
		for seed := uint64(1); seed <= 8; seed++ {
			got, err := bot.Play(lvl, p.Pipeline, seed, c.spec.New())
			if err != nil {
				t.Fatal(err)
			}
			want, err := bot.Play(lvl, p.Pipeline, seed, c.mk())
			if err != nil {
				t.Fatal(err)
			}
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want)
			if !bytes.Equal(a, b) {
				t.Fatalf("%s seed %d: PolicySpec.New() plays differently from the named bot policy", c.spec.Name, seed)
			}
		}
	}
}

func sampleRows() []balance.Row {
	return []balance.Row{{
		Level: "lvl", Pipeline: "reasonable",
		Policy:    balance.PolicySpec{Name: "attentive-1", Label: "best play", Delay: 1},
		FirstSeed: 1, Seeds: 4,
		Score:   balance.Stats{Mean10: 123, Median: 12, P10: 3, P90: 20},
		Stars:   [4]int{250, 250, 250, 250},
		Deploys: 55, RevertedDeploys: 5, Rejected: 15, Dropped: 0, DowntimeMinutes: 25,
		BugsInProd:      map[sim.BugType]int{sim.Style: 0, sim.Logic: 5, sim.IntegrationBug: 0, sim.Vulnerability: 0, sim.ProductionOnly: 0},
		DeployFrequency: balance.Metric{Mean10: 50, Seeds: 4}, LeadTime: balance.Metric{Mean10: 20, Seeds: 4},
		ChangeFailure: balance.Metric{Mean10: 1500, Seeds: 3}, TimeToRestore: balance.Metric{Mean10: 0, Seeds: 0},
	}}
}

func TestWriteTableShowsTheRowReadably(t *testing.T) { // items 13, 15
	var a, b bytes.Buffer
	if err := balance.WriteTable(&a, sampleRows()); err != nil {
		t.Fatal(err)
	}
	if err := balance.WriteTable(&b, sampleRows()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Errorf("WriteTable is not deterministic")
	}
	out := a.String()
	for _, want := range []string{"lvl", "reasonable", "best play", "12.3"} { // mean 123 tenths = 12.3
		if !strings.Contains(out, want) {
			t.Errorf("table does not contain %q:\n%s", want, out)
		}
	}
}

func TestWriteJSONIsOneObjectWithRowsThenChecks(t *testing.T) { // item 15
	var buf bytes.Buffer
	if err := balance.WriteJSON(&buf, sampleRows(), nil); err != nil {
		t.Fatal(err)
	}
	out := buf.Bytes()
	if i, j := bytes.Index(out, []byte(`"rows"`)), bytes.Index(out, []byte(`"checks"`)); i < 0 || j < i {
		t.Errorf(`"rows" must come before "checks" (fixed field order): %s`, out)
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	var obj struct {
		Rows   []map[string]json.RawMessage `json:"rows"`
		Checks json.RawMessage              `json:"checks"`
	}
	if err := dec.Decode(&obj); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if dec.More() {
		t.Errorf("more than one JSON value in the output")
	}
	if string(obj.Checks) != "[]" {
		t.Errorf(`"checks" = %s without a check, want []`, obj.Checks)
	}
	if len(obj.Rows) != 1 {
		t.Fatalf("%d rows, want 1", len(obj.Rows))
	}
	for _, key := range []string{"level", "pipeline", "policy", "first_seed", "seeds", "score", "stars", "deploys_mean10",
		"reverted_deploys_mean10", "rejected_mean10", "dropped_mean10", "downtime_minutes_mean10", "bugs_in_prod_mean10",
		"deploy_frequency", "lead_time_minutes", "change_failure_rate", "time_to_restore_minutes"} {
		if _, ok := obj.Rows[0][key]; !ok {
			t.Errorf("row JSON has no key %q", key)
		}
	}
	// "sorted keys": the bug types come in alphabetical order
	bugs := string(obj.Rows[0]["bugs_in_prod_mean10"])
	last := -1
	for _, k := range []string{`"integration"`, `"logic"`, `"production-only"`, `"style"`, `"vulnerability"`} {
		i := strings.Index(bugs, k)
		if i < 0 || i < last {
			t.Fatalf("bugs_in_prod_mean10 = %s: keys missing or not sorted at %s", bugs, k)
		}
		last = i
	}
}

func TestWriteJSONIncludesTheChecks(t *testing.T) { // items 15, 19
	v := balance.Compare("lvl", []int{5, 5, 5, 5, 5}, []int{1, 1, 1, 1, 1})
	var buf bytes.Buffer
	if err := balance.WriteJSON(&buf, sampleRows(), []balance.Verdict{v}); err != nil {
		t.Fatal(err)
	}
	var obj struct {
		Checks []balance.Verdict `json:"checks"`
	}
	if err := json.Unmarshal(buf.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if len(obj.Checks) != 1 || !reflect.DeepEqual(obj.Checks[0], v) {
		t.Errorf("checks = %+v, want [%+v]", obj.Checks, v)
	}
}

func TestWriteVerdictsLines(t *testing.T) { // items 19, 21
	pass := balance.Verdict{Level: "sample-linear", Pass: true, Failed: []string{}, WinShare: 912,
		MedianReasonable: 41, MedianMinimum: 17, Mean10Reasonable: 403, Mean10Minimum: 169}
	fail := balance.Verdict{Level: "sample-parallel", Pass: false, Failed: []string{"win share", "mean"}, WinShare: 700,
		MedianReasonable: 30, MedianMinimum: 12, Mean10Reasonable: 150, Mean10Minimum: 160}
	median := balance.Verdict{Level: "third", Pass: false, Failed: []string{"median"}, WinShare: 850,
		MedianReasonable: 5, MedianMinimum: 5, Mean10Reasonable: -10, Mean10Minimum: -25}
	vs := []balance.Verdict{pass, fail, median}
	cases := []struct {
		redact bool
		want   string
	}{
		{false, "PASS sample-linear: wins 912‰, median 41 vs 17, mean 40.3 vs 16.9\n" +
			"FAIL sample-parallel: wins 700‰, median 30 vs 12, mean 15.0 vs 16.0 (failed: win share, mean)\n" +
			"FAIL third: wins 850‰, median 5 vs 5, mean -1.0 vs -2.5 (failed: median)\n"},
		{true, "PASS sample-linear\nFAIL sample-parallel (failed: win share, mean)\nFAIL third (failed: median)\n"},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		if err := balance.WriteVerdicts(&buf, vs, c.redact); err != nil {
			t.Fatal(err)
		}
		if buf.String() != c.want {
			t.Errorf("redact=%v:\n got  %q\n want %q", c.redact, buf.String(), c.want)
		}
	}
}

func TestWriteVerdictsRedactedHasNoDigitsBeyondTheLevelName(t *testing.T) { // item 21
	vs := []balance.Verdict{
		{Level: "alpha", Pass: true, Failed: []string{}, WinShare: 999, MedianReasonable: 123, MedianMinimum: 45, Mean10Reasonable: 1230, Mean10Minimum: 450},
		{Level: "beta", Pass: false, Failed: []string{"win share", "median", "mean"}, WinShare: 123, MedianReasonable: 4, MedianMinimum: 5, Mean10Reasonable: 6, Mean10Minimum: 7},
	}
	var buf bytes.Buffer
	if err := balance.WriteVerdicts(&buf, vs, true); err != nil {
		t.Fatal(err)
	}
	rest := strings.NewReplacer("alpha", "", "beta", "").Replace(buf.String())
	if strings.ContainsAny(rest, "0123456789‰") {
		t.Errorf("redacted verdicts leak numbers: %q", buf.String())
	}
	if want := "PASS alpha\nFAIL beta (failed: win share, median, mean)\n"; buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestPolicySpecsUsedByNames(t *testing.T) { // item 13: names are sorted-stable identifiers
	all, err := balance.Policies("all")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, p := range all {
		names = append(names, p.Name)
	}
	if want := []string{"idle", "attentive-1", "attentive-30"}; !slices.Equal(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
}
