package balance

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/vschetko/ship-it/server/internal/bot"
	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// Level is a loaded level file and where it came from.
type Level struct {
	Path string
	File level.File
}

// Options says what Measure runs.
type Options struct {
	First    uint64
	Seeds    int // 1..MaxSeeds
	Policies []PolicySpec
	Workers  int // at least 1
}

// Metric is a mean over the seeds where a DORA metric exists.
type Metric struct {
	Mean10 int `json:"mean10"` // 0 when Seeds is 0
	Seeds  int `json:"seeds"`
}

// Row is the report for one level, pipeline and policy. Counts are means in tenths.
type Row struct {
	Level           string              `json:"level"`
	Pipeline        string              `json:"pipeline"`
	Policy          PolicySpec          `json:"policy"`
	FirstSeed       uint64              `json:"first_seed"`
	Seeds           int                 `json:"seeds"`
	Score           Stats               `json:"score"`
	Stars           [4]int              `json:"stars"` // thousandths of seeds at 0, 1, 2, 3 stars
	Deploys         int                 `json:"deploys_mean10"`
	RevertedDeploys int                 `json:"reverted_deploys_mean10"`
	Rejected        int                 `json:"rejected_mean10"`
	Dropped         int                 `json:"dropped_mean10"`
	DowntimeMinutes int                 `json:"downtime_minutes_mean10"`
	BugsInProd      map[sim.BugType]int `json:"bugs_in_prod_mean10"` // every bug type
	DeployFrequency Metric              `json:"deploy_frequency"`
	LeadTime        Metric              `json:"lead_time_minutes"`
	ChangeFailure   Metric              `json:"change_failure_rate"`
	TimeToRestore   Metric              `json:"time_to_restore_minutes"`
}

func checkRange(first uint64, n, workers int) error {
	if n < 1 || n > MaxSeeds {
		return fmt.Errorf("balance: %d seeds, want 1 to %d", n, MaxSeeds)
	}
	if workers < 1 {
		return fmt.Errorf("balance: %d workers, want at least 1", workers)
	}
	if first+uint64(n-1) < first {
		return fmt.Errorf("balance: seeds from %d overflow", first)
	}
	return nil
}

// Score plays one level, pipeline and policy over seeds first … first+n-1 on a pool of
// workers, and returns the result of each seed in seed order. Each worker writes only its
// own seeds' slots, so the output doesn't depend on scheduling (T8); on an error it
// reports the lowest failing seed, so the error doesn't either.
func Score(ctx context.Context, lvl sim.Level, p sim.Pipeline, pol PolicySpec, first uint64, n, workers int) ([]sim.Result, error) {
	if err := checkRange(first, n, workers); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	results := make([]sim.Result, n)
	errs := make([]error, n)
	var (
		next    atomic.Int64
		stopped atomic.Bool // set on the first error: no new seeds are claimed
		wg      sync.WaitGroup
	)
	for range min(workers, n) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil && !stopped.Load() {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				seed := first + uint64(i)
				run, err := bot.Play(lvl, p, seed, pol.New())
				if err != nil {
					errs[i] = fmt.Errorf("seed %d: %w", seed, err)
					stopped.Store(true)
					return
				}
				results[i] = run.Result
			}
		}()
	}
	wg.Wait()
	// Seeds are claimed in order and a claimed seed always runs to the end, so the lowest
	// failing index here is the lowest failing seed overall, whatever the worker count.
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil { // the caller cancelled: the pool cancels only on an error
		return nil, err
	}
	return results, nil
}

// Measure runs every level × pipeline × policy, in that order.
func Measure(ctx context.Context, levels []Level, opt Options) ([]Row, error) {
	if err := checkRange(opt.First, opt.Seeds, opt.Workers); err != nil {
		return nil, err
	}
	var rows []Row
	for _, l := range levels {
		for _, p := range l.File.Pipelines {
			for _, pol := range opt.Policies {
				res, err := Score(ctx, l.File.Level, p.Pipeline, pol, opt.First, opt.Seeds, opt.Workers)
				if err != nil {
					return nil, fmt.Errorf("%s/%s/%s: %w", l.File.Level.Name, p.Name, pol.Name, err)
				}
				row := aggregate(res)
				row.Level, row.Pipeline, row.Policy = l.File.Level.Name, p.Name, pol
				row.FirstSeed, row.Seeds = opt.First, opt.Seeds
				rows = append(rows, row)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return rows, nil
}

func aggregate(res []sim.Result) Row {
	n := len(res)
	pick := func(f func(sim.Result) int) []int {
		out := make([]int, n)
		for i, r := range res {
			out[i] = f(r)
		}
		return out
	}
	metric := func(f func(sim.Result) *int) Metric {
		var vals []int
		for _, r := range res {
			if v := f(r); v != nil {
				vals = append(vals, *v)
			}
		}
		if len(vals) == 0 {
			return Metric{}
		}
		return Metric{Mean10: Mean10(vals), Seeds: len(vals)}
	}
	row := Row{
		Score:           Summarize(pick(func(r sim.Result) int { return r.Score })),
		Deploys:         Mean10(pick(func(r sim.Result) int { return r.Deploys })),
		RevertedDeploys: Mean10(pick(func(r sim.Result) int { return r.RevertedDeploys })),
		Rejected:        Mean10(pick(func(r sim.Result) int { return r.Rejected })),
		Dropped:         Mean10(pick(func(r sim.Result) int { return r.Dropped })),
		DowntimeMinutes: Mean10(pick(func(r sim.Result) int { return r.DowntimeMinutes })),
		BugsInProd:      map[sim.BugType]int{},
		DeployFrequency: metric(func(r sim.Result) *int { return &r.DeployFrequency }),
		LeadTime:        metric(func(r sim.Result) *int { return r.LeadTimeMinutes }),
		ChangeFailure:   metric(func(r sim.Result) *int { return r.ChangeFailureRate }),
		TimeToRestore:   metric(func(r sim.Result) *int { return r.TimeToRestoreMinutes }),
	}
	var stars [4]int
	for _, r := range res {
		stars[r.Stars]++
	}
	for i := range stars {
		row.Stars[i] = stars[i] * 1000 / n
	}
	for _, bt := range sim.BugTypes() {
		row.BugsInProd[bt] = Mean10(pick(func(r sim.Result) int { return r.BugsInProd[bt] }))
	}
	return row
}

// Check runs the acceptance check (spec 0004 items 17–18): Attentive with BestDelay, minimum
// against reasonable, on the held-out seeds CheckFirstSeed … CheckFirstSeed+seeds-1.
func Check(ctx context.Context, levels []Level, seeds, workers int) ([]Verdict, error) {
	if err := checkRange(CheckFirstSeed, seeds, workers); err != nil {
		return nil, err
	}
	var out []Verdict
	for _, l := range levels {
		var scores [2][]int
		for i, name := range []string{level.Reasonable, level.Minimum} {
			p, ok := l.File.Pipeline(name)
			if !ok {
				return nil, fmt.Errorf("%s: no %s pipeline", l.Path, name)
			}
			res, err := Score(ctx, l.File.Level, p.Pipeline, bestSpec, CheckFirstSeed, seeds, workers)
			if err != nil {
				return nil, fmt.Errorf("%s/%s: %w", l.File.Level.Name, name, err)
			}
			for _, r := range res {
				scores[i] = append(scores[i], r.Score)
			}
		}
		out = append(out, Compare(l.File.Level.Name, scores[0], scores[1]))
	}
	return out, nil
}
