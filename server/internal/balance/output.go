package balance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// WriteTable writes rows as a readable table.
func WriteTable(w io.Writer, rows []Row) error {
	var buf bytes.Buffer // writes to a buffer can't fail; w's one error is returned below
	tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "LEVEL\tPIPELINE\tPOLICY\tSEEDS\tSCORE mean\tmedian\tp10\tp90\tSTARS‰ 0/1/2/3\tDEPLOYS\tREVERTED\tREJECTED\tDROPPED\tDOWNTIME min\tDEPLOYS/h\tLEAD min\tCFR‰\tRESTORE min\tBUGS IN PROD")
	for _, r := range rows {
		var bugs []string
		for _, bt := range sim.BugTypes() {
			bugs = append(bugs, string(bt)+"="+Tenths(r.BugsInProd[bt]))
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s (%s)\t%d from %d\t%s\t%d\t%d\t%d\t%d/%d/%d/%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			r.Level, r.Pipeline, r.Policy.Label, r.Policy.Name, r.Seeds, r.FirstSeed,
			Tenths(r.Score.Mean10), r.Score.Median, r.Score.P10, r.Score.P90,
			r.Stars[0], r.Stars[1], r.Stars[2], r.Stars[3],
			Tenths(r.Deploys), Tenths(r.RevertedDeploys), Tenths(r.Rejected), Tenths(r.Dropped), Tenths(r.DowntimeMinutes),
			metric(r.DeployFrequency, r.Seeds), metric(r.LeadTime, r.Seeds), metric(r.ChangeFailure, r.Seeds), metric(r.TimeToRestore, r.Seeds),
			strings.Join(bugs, " "))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

// metric prints a mean, with the number of seeds it covers when that isn't all of them.
func metric(m Metric, seeds int) string {
	switch m.Seeds {
	case 0:
		return "-"
	case seeds:
		return Tenths(m.Mean10)
	}
	return fmt.Sprintf("%s (%d)", Tenths(m.Mean10), m.Seeds)
}

// WriteJSON writes one JSON object, {"rows":[...],"checks":[...]}, for the balance-analyst
// agent. Field order is fixed and map keys are sorted, so the bytes are stable.
func WriteJSON(w io.Writer, rows []Row, verdicts []Verdict) error {
	if rows == nil {
		rows = []Row{}
	}
	if verdicts == nil {
		verdicts = []Verdict{}
	}
	b, err := json.Marshal(struct {
		Rows   []Row     `json:"rows"`
		Checks []Verdict `json:"checks"`
	}{rows, verdicts})
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// WriteVerdicts writes one PASS or FAIL line per level. Redacted lines carry no numbers at
// all: they are what CI prints for the encrypted real levels, whose logs are public (D22).
func WriteVerdicts(w io.Writer, verdicts []Verdict, redact bool) error {
	for _, v := range verdicts {
		line := "PASS " + v.Level
		if !v.Pass {
			line = "FAIL " + v.Level
		}
		if !redact {
			line += fmt.Sprintf(": wins %d‰, median %d vs %d, mean %s vs %s",
				v.WinShare, v.MedianReasonable, v.MedianMinimum, Tenths(v.Mean10Reasonable), Tenths(v.Mean10Minimum))
		}
		if !v.Pass {
			line += " (failed: " + strings.Join(v.Failed, ", ") + ")"
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

const usage = `usage: balance [-seeds N] [-first N] [-policy idle|attentive|all] [-json] [-check] [-redact] LEVEL.yaml...

Plays each level's balance pipelines with the bot over many seeds and reports the scores.
-check also runs the acceptance check on the held-out seeds from %d and exits 1 if a level
fails it. -redact (with -check, not with -json) prints only PASS or FAIL per level.

`

// Main is cmd/balance. It returns the exit code: 0 ok, 1 a level failed -check, 2 a usage,
// load or run error. Nothing goes to stdout unless the run succeeds.
func Main(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("balance", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, usage, CheckFirstSeed) // nowhere to report a failed write to stderr
		fs.PrintDefaults()
	}
	seeds := fs.Int("seeds", DefaultSeeds, fmt.Sprintf("seeds per row, 1 to %d", MaxSeeds))
	first := fs.Uint64("first", ReportFirstSeed, "first seed of the report")
	policy := fs.String("policy", "all", "idle, attentive (best play and human-like) or all")
	asJSON := fs.Bool("json", false, "write JSON instead of a table")
	check := fs.Bool("check", false, "run the acceptance check")
	redact := fs.Bool("redact", false, "with -check: print only PASS or FAIL per level")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	fail := func(format string, a ...any) int {
		_, _ = fmt.Fprintf(stderr, "balance: "+format+"\n", a...)
		return 2
	}
	pols, err := Policies(*policy)
	switch {
	case err != nil:
		return fail("%v", err)
	case *seeds < 1 || *seeds > MaxSeeds:
		return fail("-seeds %d, want 1 to %d", *seeds, MaxSeeds)
	case *first+uint64(*seeds-1) < *first:
		return fail("-first %d with -seeds %d overflows", *first, *seeds)
	case fs.NArg() == 0:
		return fail("no level file given")
	case *redact && !*check:
		return fail("-redact needs -check")
	case *redact && *asJSON:
		return fail("-redact can't be used with -json: redacted output has no numbers")
	}
	// With -redact, errors name only the level file: a load or run error can quote tuning
	// values or the reference pipelines, and CI logs of a public repository are public (D22).
	hidden := func(path, what string, err error) int {
		if *redact {
			return fail("%s: %s (details hidden by -redact; run without it locally to see them)", path, what)
		}
		return fail("%v", err)
	}
	var levels []Level
	for _, path := range fs.Args() {
		f, err := level.Load(path)
		if err != nil {
			return hidden(path, "can't load the level", err)
		}
		levels = append(levels, Level{Path: path, File: f})
	}
	workers := runtime.GOMAXPROCS(0)

	var rows []Row
	if !*redact { // a redacted run computes nothing it won't print
		if rows, err = Measure(ctx, levels, Options{First: *first, Seeds: *seeds, Policies: pols, Workers: workers}); err != nil {
			return fail("%v", err)
		}
	}
	var verdicts []Verdict
	if *check {
		if verdicts, err = Check(ctx, levels, *seeds, workers); err != nil {
			return hidden(strings.Join(fs.Args(), ", "), "the check failed to run", err)
		}
	}

	switch {
	case *redact:
		err = WriteVerdicts(stdout, verdicts, true)
	case *asJSON:
		err = WriteJSON(stdout, rows, verdicts)
	default:
		if err = WriteTable(stdout, rows); err == nil {
			err = WriteVerdicts(stdout, verdicts, false)
		}
	}
	if err != nil {
		return fail("write: %v", err)
	}
	for _, v := range verdicts {
		if !v.Pass {
			return 1
		}
	}
	return 0
}
