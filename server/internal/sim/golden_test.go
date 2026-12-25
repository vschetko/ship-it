package sim_test

// Spec 0003 items 33-34 and spec 0004 items 22-23: golden files and the -update guard.
//
//	go test ./internal/sim -run Golden -update
//
// writes missing golden files. It rewrites one with the same events and only the header to
// refresh (spec 0003 D37). It rewrites one with changed events only when the file's
// engine_version is older than sim.EngineVersion (spec 0003 D17), or, for a golden file of a
// level loaded from levels/ (not strict), when the level's fingerprint changed (spec 0004
// item 22). The strict fixture level is written in this file: its fingerprint is ignored, so
// changed events always need an EngineVersion bump (spec 0004 item 23).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vschetko/ship-it/server/internal/sim"
)

var update = flag.Bool("update", false, "write golden files; refuses to change the events of a file at the current EngineVersion unless the level changed")

const goldenSeed uint64 = 20261223

// goldenHeader is the first line of a golden file (spec 0004 item 22: level_sha256 is new).
type goldenHeader struct {
	EngineVersion int    `json:"engine_version"`
	Level         string `json:"level"`
	LevelSHA256   string `json:"level_sha256"`
	Seed          uint64 `json:"seed"`
}

// fingerprint is the SHA-256 of the loaded level as JSON; encoding/json sorts map keys.
func fingerprint(t *testing.T, lvl sim.Level) string {
	t.Helper()
	b, err := json.Marshal(lvl)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// renderGolden is the JSON Lines file: a header line, then one event per line.
func renderGolden(t *testing.T, lvl sim.Level, seed uint64, evs []sim.Event) []byte {
	t.Helper()
	var buf bytes.Buffer
	line, err := json.Marshal(goldenHeader{EngineVersion: sim.EngineVersion, Level: lvl.Name, LevelSHA256: fingerprint(t, lvl), Seed: seed})
	if err != nil {
		t.Fatal(err)
	}
	buf.Write(line)
	buf.WriteByte('\n')
	for _, e := range evs {
		line, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

// splitHeader returns the header line and the events part of a golden file.
func splitHeader(b []byte) (header, events []byte) {
	header, events, _ = bytes.Cut(b, []byte("\n"))
	return header, events
}

var errGoldenGuard = errors.New("refusing to rewrite a golden file whose events changed without an EngineVersion bump or a level change")

// goldenUpdate decides what -update does with one file: write it, or leave it alone, or
// refuse (spec 0003 item 34, spec 0004 items 22-23). strict ignores the level fingerprint.
func goldenUpdate(existing []byte, exists bool, fresh []byte, engineVersion int, strict bool) (write bool, err error) {
	if !exists {
		return true, nil
	}
	if bytes.Equal(existing, fresh) {
		return false, nil // unchanged files are left alone
	}
	oldHeader, oldEvents := splitHeader(existing)
	newHeader, newEvents := splitHeader(fresh)
	var oldH, newH goldenHeader
	if err := json.Unmarshal(oldHeader, &oldH); err != nil {
		return false, fmt.Errorf("golden header: %w", err)
	}
	if err := json.Unmarshal(newHeader, &newH); err != nil {
		return false, fmt.Errorf("golden header of the fresh file: %w", err)
	}
	if bytes.Equal(oldEvents, newEvents) {
		return true, nil // only the header to refresh
	}
	if oldH.EngineVersion < engineVersion {
		return true, nil // changed events after a bump
	}
	if !strict && oldH.LevelSHA256 != newH.LevelSHA256 {
		return true, nil // the level changed, not the engine
	}
	return false, errGoldenGuard
}

func TestGoldenUpdateGuard(t *testing.T) { // spec 0003 item 34; spec 0004 items 22-23
	hdr := func(v int, sha string) string {
		return fmt.Sprintf(`{"engine_version":%d,"level":"x","level_sha256":%q,"seed":1}`+"\n", v, sha)
	}
	oldFile := []byte(hdr(1, "aaa") + `{"seq":1}` + "\n")
	cases := []struct {
		name    string
		exists  bool
		existed []byte
		fresh   []byte
		engine  int
		strict  bool
		write   bool
		refuse  bool
	}{
		{"missing file is written", false, nil, []byte(hdr(1, "aaa") + `{"seq":1}` + "\n"), 1, false, true, false},
		{"missing strict file is written", false, nil, []byte(hdr(1, "aaa") + `{"seq":1}` + "\n"), 1, true, true, false},
		{"identical file is left alone", true, oldFile, oldFile, 1, false, false, false},
		{"identical strict file is left alone", true, oldFile, oldFile, 1, true, false, false},
		{"same events with a new version refresh the header", true, oldFile, []byte(hdr(2, "aaa") + `{"seq":1}` + "\n"), 2, false, true, false},
		{"same events with a new version refresh the header, strict", true, oldFile, []byte(hdr(2, "aaa") + `{"seq":1}` + "\n"), 2, true, true, false},
		{"same events with a new fingerprint refresh the header", true, oldFile, []byte(hdr(1, "bbb") + `{"seq":1}` + "\n"), 1, false, true, false},
		{"same events with a new fingerprint refresh the header, strict", true, oldFile, []byte(hdr(1, "bbb") + `{"seq":1}` + "\n"), 1, true, true, false},
		{"changed events at the same version and fingerprint are refused", true, oldFile, []byte(hdr(1, "aaa") + `{"seq":2}` + "\n"), 1, false, false, true},
		{"changed events at the same version and fingerprint are refused, strict", true, oldFile, []byte(hdr(1, "aaa") + `{"seq":2}` + "\n"), 1, true, false, true},
		{"changed events after a bump are written", true, oldFile, []byte(hdr(2, "aaa") + `{"seq":2}` + "\n"), 2, false, true, false},
		{"changed events after a bump are written, strict", true, oldFile, []byte(hdr(2, "aaa") + `{"seq":2}` + "\n"), 2, true, true, false},
		{"changed events with a changed level are written", true, oldFile, []byte(hdr(1, "bbb") + `{"seq":2}` + "\n"), 1, false, true, false},
		{"strict: changed events with a changed level are refused", true, oldFile, []byte(hdr(1, "bbb") + `{"seq":2}` + "\n"), 1, true, false, true},
		{"strict: changed events with a changed level and a bump are written", true, oldFile, []byte(hdr(2, "bbb") + `{"seq":2}` + "\n"), 2, true, true, false},
		{"an old file without a fingerprint, same version: changed events are refused", true,
			[]byte(`{"engine_version":1,"level":"x","seed":1}` + "\n" + `{"seq":1}` + "\n"),
			[]byte(hdr(1, "aaa") + `{"seq":2}` + "\n"), 1, true, false, true},
		{"an unreadable header is an error", true, []byte("not json\n{\"seq\":1}\n"), []byte(hdr(1, "aaa") + `{"seq":2}` + "\n"), 1, false, false, true},
	}
	for _, c := range cases {
		write, err := goldenUpdate(c.existed, c.exists, c.fresh, c.engine, c.strict)
		if (err != nil) != c.refuse || write != c.write {
			t.Errorf("%s: write=%v err=%v, want write=%v refuse=%v", c.name, write, err, c.write, c.refuse)
		}
	}
}

func TestGoldenFingerprintIsTheSHA256OfTheLevelAsJSON(t *testing.T) { // spec 0004 item 22
	lvl := tinyLevel()
	a := fingerprint(t, lvl)
	if len(a) != 64 {
		t.Errorf("fingerprint %q is not 64 hex characters", a)
	}
	if b := fingerprint(t, tinyLevel()); a != b {
		t.Errorf("the same level gave two fingerprints: %s, %s", a, b)
	}
	lvl.DeployPoints++
	if b := fingerprint(t, lvl); a == b {
		t.Errorf("changing deploy_points did not change the fingerprint")
	}
}

// goldenCase is one golden file: the level it runs, whether the guard is strict for it, and
// the policy that drives it.
type goldenCase struct {
	file   string
	level  sim.Level
	pipe   sim.Pipeline
	pol    policy
	strict bool
}

func goldenCases(t *testing.T) []goldenCase {
	t.Helper()
	var cases []goldenCase
	for _, name := range sampleNames {
		lvl := loadSample(t, name)
		for _, pol := range []policy{policyRecover, policyNone} {
			cases = append(cases, goldenCase{name + "-" + pol.name, lvl, samplePipeline(name), pol, false})
		}
	}
	// Spec 0004 item 23: a level written in Go, never loaded from levels/.
	cases = append(cases, goldenCase{"fixture-strict", strictFixtureLevel(), strictFixturePipeline(), policyRecover, true})
	return cases
}

func TestGolden(t *testing.T) { // spec 0003 item 33; spec 0004 items 22-23
	for _, c := range goldenCases(t) {
		t.Run(c.file, func(t *testing.T) {
			evs, _, _ := drive(t, c.level, c.pipe, goldenSeed, c.pol)
			fresh := renderGolden(t, c.level, goldenSeed, evs)
			path := filepath.Join("testdata", c.file+".golden")
			existing, readErr := os.ReadFile(path)
			exists := readErr == nil
			if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
				t.Fatal(readErr)
			}

			if *update {
				write, err := goldenUpdate(existing, exists, fresh, sim.EngineVersion, c.strict)
				if err != nil {
					t.Fatalf("%s: %v; bump sim.EngineVersion and give the reason in the PR", path, err)
				}
				if write {
					if err := os.MkdirAll("testdata", 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, fresh, 0o644); err != nil {
						t.Fatal(err)
					}
					t.Logf("wrote %s", path)
				}
				return
			}

			if !exists {
				t.Fatalf("golden file %s is missing: run `go test ./internal/sim -run Golden -update` and review the diff", path)
			}
			if bytes.Equal(existing, fresh) {
				return
			}
			got, want := bytes.Split(fresh, []byte("\n")), bytes.Split(existing, []byte("\n"))
			for i := 0; i < max(len(got), len(want)); i++ {
				var g, w []byte
				if i < len(got) {
					g = got[i]
				}
				if i < len(want) {
					w = want[i]
				}
				if !bytes.Equal(g, w) {
					t.Fatalf("%s differs from the engine at line %d:\n got  %s\n want %s\nIf the change is intended: bump sim.EngineVersion (or, for a level change, update the level), run with -update, and give the reason in the PR",
						path, i+1, g, w)
				}
			}
		})
	}
}

func TestGoldenHeadersCarryTheLevelFingerprint(t *testing.T) { // spec 0004 item 22
	for _, c := range goldenCases(t) {
		t.Run(c.file, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", c.file+".golden"))
			if err != nil {
				t.Fatalf("golden file missing: %v", err)
			}
			header, _ := splitHeader(b)
			var h goldenHeader
			if err := json.Unmarshal(header, &h); err != nil {
				t.Fatal(err)
			}
			if want := fingerprint(t, c.level); h.LevelSHA256 != want {
				t.Errorf("level_sha256 = %q, want %q (SHA-256 of the level as JSON)", h.LevelSHA256, want)
			}
			wantStart := fmt.Sprintf(`{"engine_version":%d,"level":%q,"level_sha256":`, h.EngineVersion, c.level.Name)
			if !bytes.HasPrefix(header, []byte(wantStart)) {
				t.Errorf("header %s does not start with %s (fixed field order)", header, wantStart)
			}
		})
	}
}

// ---- the strict fixture (spec 0004 item 23) ----

// strictFixtureLevel is written here, never loaded from levels/, so a retune of a sample can't
// change it. It has flaky jobs, catches, bugs that reach prod, and incidents, so the golden
// file exercises the engine's event kinds. Lint and Unit tests both take 1 minute, so a flaky
// failure and a catch can land on the same tick (which makes a retry of a rejected commit).
// Rates are mixed so that one seed shows each.
func strictFixtureLevel() sim.Level {
	lvl := tinyLevel()
	lvl.Name = "fixture-strict"
	lvl.Brief = "A level written in Go for the strict golden file."
	lvl.RunMinutes = 40
	lvl.Runners = 3
	lvl.CommitIntervalMin, lvl.CommitIntervalMax = 1, 3
	lvl.BugMix = map[sim.BugType]int{sim.Style: 150, sim.Logic: 400, sim.IntegrationBug: 100, sim.Vulnerability: 50}
	lvl.FlakyTimeoutMinutes = 2
	lvl.DeployPoints = 10
	lvl.DowntimePenaltyPerMinute = 2
	lvl.StarThresholds = [3]int{30, 60, 90}
	for _, b := range sim.BugTypes() {
		lvl.IncidentDelayMinutes[b] = 1
		lvl.BugPenalty[b] = 5
	}
	setBlock(&lvl, lint, func(b *sim.BlockSpec) {
		b.Minutes = 1
		b.Catch = map[sim.BugType]int{sim.Style: 700}
		b.Flaky = 400
	})
	setBlock(&lvl, unit, func(b *sim.BlockSpec) {
		b.Minutes = 1
		b.Catch = map[sim.BugType]int{sim.Logic: 800}
		b.Flaky = 150
	})
	setBlock(&lvl, build, func(b *sim.BlockSpec) {
		b.Minutes = 1
		b.Flaky = 100
	})
	setBlock(&lvl, prod, func(b *sim.BlockSpec) { b.Minutes = 1 })
	return lvl
}

func strictFixturePipeline() sim.Pipeline {
	return graph([]sim.BlockKind{lint, unit, build, prod},
		ed(startNode, lint), ed(startNode, unit),
		ed(lint, build), ed(unit, build),
		ed(build, prod),
	)
}

func TestStrictFixtureExercisesTheEngine(t *testing.T) { // spec 0004 item 23
	evs, _, log := drive(t, strictFixtureLevel(), strictFixturePipeline(), goldenSeed, policyRecover)
	kinds := map[sim.EventKind]int{}
	for _, e := range evs {
		kinds[e.Kind]++
	}
	for _, k := range []sim.EventKind{
		sim.EvCommitArrived, sim.EvJobQueued, sim.EvJobStarted, sim.EvJobCompleted, sim.EvJobFailed,
		sim.EvJobCancelled, sim.EvCommitRejected, sim.EvCommitDeployed, sim.EvIncidentStarted,
		sim.EvIncidentResolved, sim.EvRollback, sim.EvRetry, sim.EvCommandRejected, sim.EvRunEnded,
	} {
		if kinds[k] == 0 {
			t.Errorf("the strict fixture's run has no %s event", k)
		}
	}
	// commit_dropped is not required: policyRecover retries every failure at once, so no commit
	// waits out the timeout (see the report's question on this).
	if len(log) == 0 {
		t.Errorf("the strict fixture's command log is empty")
	}
}
