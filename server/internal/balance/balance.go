// Package balance measures levels by playing them with the bot over many seeds (spec 0004
// items 12–21). cmd/balance is a thin wrapper around Main.
//
// Every statistic is an integer, so reports are byte-stable for CI and for the
// balance-analyst agent: means are kept in tenths (Mean10) and percentiles use the nearest
// rank.
package balance

import (
	"fmt"
	"slices"

	"github.com/vschetko/ship-it/server/internal/bot"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// Seed ranges, limits and the acceptance threshold (spec 0004 items 12, 17, 18, 26).
const (
	// ReportFirstSeed is where reports, and so tuning, start by default.
	ReportFirstSeed uint64 = 1
	// CheckFirstSeed is where the acceptance check starts: a held-out range that tuning never
	// uses, so a level can't pass the check by being tuned against it (D23).
	CheckFirstSeed uint64 = 100001
	DefaultSeeds   int    = 1000
	MaxSeeds       int    = 100000
	// MinWinShare is the share of seeds, in thousandths, on which reasonable must beat
	// minimum. Changing it is a logged decision (T4).
	MinWinShare int      = 800
	BestDelay   sim.Tick = 1
	HumanDelay  sim.Tick = 30
)

// PolicySpec names a bot policy in reports.
type PolicySpec struct {
	Name  string   `json:"name"`
	Label string   `json:"label"`
	Delay sim.Tick `json:"delay"` // 0 for idle
}

var (
	idleSpec  = PolicySpec{Name: "idle", Label: "baseline"}
	bestSpec  = PolicySpec{Name: fmt.Sprintf("attentive-%d", BestDelay), Label: "best play", Delay: BestDelay}
	humanSpec = PolicySpec{Name: fmt.Sprintf("attentive-%d", HumanDelay), Label: "human-like", Delay: HumanDelay}
)

// Policies returns the specs for -policy: idle, attentive (both delays) or all.
func Policies(which string) ([]PolicySpec, error) {
	switch which {
	case "idle":
		return []PolicySpec{idleSpec}, nil
	case "attentive":
		return []PolicySpec{bestSpec, humanSpec}, nil
	case "all":
		return []PolicySpec{idleSpec, bestSpec, humanSpec}, nil
	}
	return nil, fmt.Errorf("unknown policy %q, want idle, attentive or all", which)
}

// New returns a fresh bot policy for one run.
func (s PolicySpec) New() bot.Policy {
	if s.Delay == 0 {
		return bot.Idle()
	}
	return bot.Attentive(s.Delay)
}

// Stats summarises a set of values.
type Stats struct {
	Mean10 int `json:"mean10"`
	Median int `json:"median"`
	P10    int `json:"p10"`
	P90    int `json:"p90"`
}

// Summarize returns the statistics of values, which it doesn't modify. It panics on none.
func Summarize(values []int) Stats {
	if len(values) == 0 {
		panic("balance: Summarize of no values")
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return Stats{
		Mean10: Mean10(values),
		Median: Percentile(sorted, 50),
		P10:    Percentile(sorted, 10),
		P90:    Percentile(sorted, 90),
	}
}

// Percentile is the nearest-rank p-th percentile of sorted values: the value at rank
// ⌈p·n/100⌉. So the median of an even count is the lower middle value.
func Percentile(sorted []int, p int) int {
	if len(sorted) == 0 || p < 1 || p > 100 {
		panic(fmt.Sprintf("balance: Percentile(p=%d) of %d values", p, len(sorted)))
	}
	rank := (p*len(sorted) + 99) / 100
	return sorted[rank-1]
}

// Mean10 is the mean times ten, rounded down (towards minus infinity, also for negatives).
func Mean10(values []int) int {
	if len(values) == 0 {
		panic("balance: Mean10 of no values")
	}
	sum := 0
	for _, v := range values {
		sum += v
	}
	return floorDiv(sum*10, len(values))
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// Tenths prints a number of tenths as a decimal: 123 → "12.3", -4 → "-0.4".
func Tenths(x int) string {
	sign := ""
	if x < 0 {
		sign, x = "-", -x
	}
	return fmt.Sprintf("%s%d.%d", sign, x/10, x%10)
}

// Verdict is the acceptance check's result for one level.
type Verdict struct {
	Level            string   `json:"level"`
	Pass             bool     `json:"pass"`
	Failed           []string `json:"failed"`    // of "win share", "median", "mean", in that order
	WinShare         int      `json:"win_share"` // thousandths of seeds where reasonable > minimum
	MedianReasonable int      `json:"median_reasonable"`
	MedianMinimum    int      `json:"median_minimum"`
	Mean10Reasonable int      `json:"mean10_reasonable"`
	Mean10Minimum    int      `json:"mean10_minimum"`
}

// Compare decides a level from paired scores, seed by seed (spec 0004 item 18): reasonable
// must win on at least MinWinShare of the seeds, and have the higher median and the higher
// mean. Seed-by-seed pairing removes luck, the median shows the typical case, and the mean
// catches a pipeline that wins narrowly but loses badly in the tail (D25). It panics if the
// slices are empty or of different lengths.
func Compare(levelName string, reasonable, minimum []int) Verdict {
	if len(reasonable) == 0 || len(reasonable) != len(minimum) {
		panic(fmt.Sprintf("balance: Compare of %d and %d scores", len(reasonable), len(minimum)))
	}
	wins := 0
	for i := range reasonable {
		if reasonable[i] > minimum[i] {
			wins++
		}
	}
	r, m := Summarize(reasonable), Summarize(minimum)
	v := Verdict{
		Level:            levelName,
		Failed:           []string{},
		WinShare:         wins * 1000 / len(reasonable),
		MedianReasonable: r.Median,
		MedianMinimum:    m.Median,
		Mean10Reasonable: r.Mean10,
		Mean10Minimum:    m.Mean10,
	}
	if v.WinShare < MinWinShare {
		v.Failed = append(v.Failed, "win share")
	}
	if r.Median <= m.Median {
		v.Failed = append(v.Failed, "median")
	}
	if r.Mean10 <= m.Mean10 {
		v.Failed = append(v.Failed, "mean")
	}
	v.Pass = len(v.Failed) == 0
	return v
}
