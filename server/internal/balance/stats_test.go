package balance_test

// Spec 0004 items 14 and 18: the integer statistics and the comparison. Every expected value
// is worked by hand from the spec.

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/vschetko/ship-it/server/internal/balance"
)

func TestPercentileIsTheNearestRank(t *testing.T) { // item 14: sorted[ceil(p*n/100)-1]
	ten := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	hundred := make([]int, 100)
	for i := range hundred {
		hundred[i] = i + 1
	}
	cases := []struct {
		name   string
		sorted []int
		p      int
		want   int
	}{
		{"n=10 p10 is rank 1", ten, 10, 1},
		{"n=10 p50 is rank 5", ten, 50, 5},
		{"n=10 p90 is rank 9", ten, 90, 9},
		{"n=10 p100 is the last", ten, 100, 10},
		{"n=3 p10 is rank ceil(0.3)=1", []int{10, 20, 30}, 10, 10},
		{"n=3 p50 is rank ceil(1.5)=2", []int{10, 20, 30}, 50, 20},
		{"n=3 p90 is rank ceil(2.7)=3", []int{10, 20, 30}, 90, 30},
		{"n=4 p50 is the lower middle, rank 2", []int{10, 20, 30, 40}, 50, 20},
		{"n=4 p90 is rank ceil(3.6)=4", []int{10, 20, 30, 40}, 90, 40},
		{"n=4 p10 is rank ceil(0.4)=1", []int{10, 20, 30, 40}, 10, 10},
		{"n=5 p50 is rank ceil(2.5)=3", []int{1, 2, 3, 4, 5}, 50, 3},
		{"n=1 p10", []int{7}, 10, 7},
		{"n=1 p90", []int{7}, 90, 7},
		{"n=100 p10 is rank 10", hundred, 10, 10},
		{"n=100 p50 is rank 50", hundred, 50, 50},
		{"n=100 p90 is rank 90", hundred, 90, 90},
		{"negative values", []int{-5, -3, -1}, 50, -3},
	}
	for _, c := range cases {
		if got := balance.Percentile(c.sorted, c.p); got != c.want {
			t.Errorf("%s: Percentile(%v, %d) = %d, want %d", c.name, c.sorted, c.p, got, c.want)
		}
	}
}

func TestMean10IsTheMeanTimesTenRoundedDown(t *testing.T) { // item 14: sum x 10 / n, floor
	cases := []struct {
		values []int
		want   int
	}{
		{[]int{1, 2}, 15},
		{[]int{10, 20, 30, 40}, 250},
		{[]int{1, 1, 2}, 13},    // 40/3 = 13.3
		{[]int{0}, 0},           //
		{[]int{-1}, -10},        //
		{[]int{-1, 0}, -5},      // -10/2
		{[]int{-1, -2}, -15},    // -30/2
		{[]int{-1, -1, 0}, -7},  // -20/3 = -6.67, floor is -7 (truncation would give -6)
		{[]int{-1, 0, 0}, -4},   // -10/3 = -3.33, floor is -4
		{[]int{100, 101}, 1005}, // 2010/2
	}
	for _, c := range cases {
		if got := balance.Mean10(c.values); got != c.want {
			t.Errorf("Mean10(%v) = %d, want %d", c.values, got, c.want)
		}
	}
}

func TestSummarize(t *testing.T) { // item 14
	in := []int{40, 10, 30, 20}
	before := slices.Clone(in)
	got := balance.Summarize(in)
	if want := (balance.Stats{Mean10: 250, Median: 20, P10: 10, P90: 40}); got != want {
		t.Errorf("Summarize(%v) = %+v, want %+v", before, got, want)
	}
	if !slices.Equal(in, before) {
		t.Errorf("Summarize modified its input: %v, was %v", in, before)
	}
	if got := balance.Summarize([]int{-4}); got != (balance.Stats{Mean10: -40, Median: -4, P10: -4, P90: -4}) {
		t.Errorf("Summarize of one negative value = %+v", got)
	}
	ten := balance.Summarize([]int{3, 1, 2, 5, 4, 10, 9, 8, 7, 6})
	if want := (balance.Stats{Mean10: 55, Median: 5, P10: 1, P90: 9}); ten != want {
		t.Errorf("Summarize(1..10) = %+v, want %+v", ten, want)
	}
}

func TestSummarizePanicsOnNoValues(t *testing.T) { // item 14 (contract)
	defer func() {
		if recover() == nil {
			t.Error("Summarize(nil) did not panic")
		}
	}()
	balance.Summarize(nil)
}

func TestTenthsPrintsATenthsIntegerAsADecimal(t *testing.T) { // item 14: printed as x.y
	cases := map[int]string{123: "12.3", -4: "-0.4", 0: "0.0", 5: "0.5", 100: "10.0", -123: "-12.3", -10: "-1.0", 7: "0.7", 1234567: "123456.7", -100: "-10.0"}
	for in, want := range cases {
		if got := balance.Tenths(in); got != want {
			t.Errorf("Tenths(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestConstants(t *testing.T) { // items 13, 17, 18
	if balance.ReportFirstSeed != 1 || balance.CheckFirstSeed != 100001 {
		t.Errorf("seeds: report starts at %d, check at %d; want 1 and 100001", balance.ReportFirstSeed, balance.CheckFirstSeed)
	}
	if balance.DefaultSeeds != 1000 || balance.MaxSeeds != 100000 || balance.MinWinShare != 800 {
		t.Errorf("default seeds %d, max seeds %d, min win share %d; want 1000, 100000, 800", balance.DefaultSeeds, balance.MaxSeeds, balance.MinWinShare)
	}
	if balance.BestDelay != 1 || balance.HumanDelay != 30 {
		t.Errorf("delays: best %d, human %d; want 1 and 30", balance.BestDelay, balance.HumanDelay)
	}
}

// ---- item 18: Compare ----

func TestCompare(t *testing.T) { // item 18
	many := func(n, winners, win, lose int) []int { // n values: the first `winners` are win, the rest lose
		out := make([]int, n)
		for i := range out {
			out[i] = lose
			if i < winners {
				out[i] = win
			}
		}
		return out
	}
	cases := []struct {
		name         string
		reasonable   []int
		minimum      []int
		wantPass     bool
		wantFailed   []string
		wantWinShare int
		wantMedians  [2]int // reasonable, minimum
		wantMean10   [2]int
	}{
		{"wins on exactly 800 of 1000 and higher median and mean pass",
			[]int{5, 5, 5, 5, 0}, []int{1, 1, 1, 1, 1}, true, []string{}, 800, [2]int{5, 1}, [2]int{40, 10}},
		{"799 wins of 1000 fail the win share alone",
			many(1000, 799, 10, 0), many(1000, 0, 0, 5), false, []string{"win share"}, 799, [2]int{10, 5}, [2]int{79, 50}},
		{"a higher median and 800 wins but a lower mean fail the mean alone",
			[]int{2, 2, 2, 2, 0}, []int{1, 1, 1, 1, 1000}, false, []string{"mean"}, 800, [2]int{2, 1}, [2]int{16, 2008}},
		{"a tied median fails the median alone",
			[]int{1, 1, 11, 11, 10}, []int{0, 0, 10, 10, 10}, false, []string{"median"}, 800, [2]int{10, 10}, [2]int{68, 60}},
		{"identical scores fail all three, in order, with no wins",
			[]int{3, 4, 5, 6}, []int{3, 4, 5, 6}, false, []string{"win share", "median", "mean"}, 0, [2]int{4, 4}, [2]int{45, 45}},
		{"win share and mean failing, median passing, keep the fixed order",
			[]int{2, 2, 2, 0, 0}, []int{1, 1, 1, 1, 1000}, false, []string{"win share", "mean"}, 600, [2]int{2, 1}, [2]int{12, 2008}},
		{"negative scores: the means are floored and the lower middle is the median",
			[]int{-1, -1}, []int{-3, -2}, true, []string{}, 1000, [2]int{-1, -3}, [2]int{-10, -25}},
		{"even count: the median is the lower middle value",
			[]int{4, 10}, []int{1, 2}, true, []string{}, 1000, [2]int{4, 1}, [2]int{70, 15}},
		{"win share is floored: 5 of 6 is 833",
			[]int{9, 9, 9, 9, 9, 0}, []int{1, 1, 1, 1, 1, 1}, true, []string{}, 833, [2]int{9, 1}, [2]int{75, 10}},
	}
	for _, c := range cases {
		v := balance.Compare("lvl", c.reasonable, c.minimum)
		if v.Level != "lvl" {
			t.Errorf("%s: Level = %q, want lvl", c.name, v.Level)
		}
		if v.Pass != c.wantPass {
			t.Errorf("%s: Pass = %v, want %v", c.name, v.Pass, c.wantPass)
		}
		if v.Failed == nil || !slices.Equal(v.Failed, c.wantFailed) {
			t.Errorf("%s: Failed = %#v, want %#v (empty, not nil, on a pass)", c.name, v.Failed, c.wantFailed)
		}
		if v.WinShare != c.wantWinShare {
			t.Errorf("%s: WinShare = %d, want %d", c.name, v.WinShare, c.wantWinShare)
		}
		if v.MedianReasonable != c.wantMedians[0] || v.MedianMinimum != c.wantMedians[1] {
			t.Errorf("%s: medians = %d vs %d, want %d vs %d", c.name, v.MedianReasonable, v.MedianMinimum, c.wantMedians[0], c.wantMedians[1])
		}
		if v.Mean10Reasonable != c.wantMean10[0] || v.Mean10Minimum != c.wantMean10[1] {
			t.Errorf("%s: mean10 = %d vs %d, want %d vs %d", c.name, v.Mean10Reasonable, v.Mean10Minimum, c.wantMean10[0], c.wantMean10[1])
		}
	}
}

func TestCompareDoesNotModifyItsInputs(t *testing.T) { // item 18: scores stay in seed order
	r, m := []int{5, 1, 4}, []int{2, 2, 2}
	rb, mb := slices.Clone(r), slices.Clone(m)
	balance.Compare("x", r, m)
	if !slices.Equal(r, rb) || !slices.Equal(m, mb) {
		t.Errorf("Compare modified its inputs: %v %v", r, m)
	}
}

func TestVerdictMarshalsFailedAsAnEmptyArrayOnAPass(t *testing.T) { // item 19 (JSON of checks)
	v := balance.Compare("lvl", []int{5, 5, 5, 5, 5}, []int{1, 1, 1, 1, 1})
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"level", "pass", "failed", "win_share", "median_reasonable", "median_minimum", "mean10_reasonable", "mean10_minimum"} {
		if _, ok := m[key]; !ok {
			t.Errorf("verdict JSON %s has no key %q", b, key)
		}
	}
	if string(m["failed"]) != "[]" {
		t.Errorf(`"failed" = %s, want []`, m["failed"])
	}
}
