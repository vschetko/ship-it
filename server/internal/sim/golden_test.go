package sim_test

// Spec 0003 items 33-34: golden files and the -update guard.
//
//	go test ./internal/sim -run Golden -update
//
// writes missing golden files, and rewrites one only when the file's engine_version is older
// than sim.EngineVersion (D17): with changed events, or with the same events and only the
// header to refresh. Changed events at the current version are refused. Refreshing the
// header matters: a file left at an old version would let the next change through without
// a bump.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vschetko/ship-it/server/internal/sim"
)

var update = flag.Bool("update", false, "write golden files; refuses to change the events of a file at the current EngineVersion")

const goldenSeed uint64 = 20261223

type goldenHeader struct {
	EngineVersion int    `json:"engine_version"`
	Level         string `json:"level"`
	Seed          uint64 `json:"seed"`
}

// renderGolden is the JSON Lines file: a header line, then one event per line.
func renderGolden(t *testing.T, level string, seed uint64, evs []sim.Event) []byte {
	t.Helper()
	var buf bytes.Buffer
	line, err := json.Marshal(goldenHeader{EngineVersion: sim.EngineVersion, Level: level, Seed: seed})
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

var errGoldenGuard = errors.New("refusing to rewrite a golden file whose events changed without an EngineVersion bump")

// goldenUpdate decides what -update does with one file: write it, or leave it alone, or
// refuse (item 34).
func goldenUpdate(existing []byte, exists bool, fresh []byte, engineVersion int) (write bool, err error) {
	if !exists {
		return true, nil
	}
	if bytes.Equal(existing, fresh) {
		return false, nil // unchanged files are left alone
	}
	oldHeader, oldEvents := splitHeader(existing)
	_, newEvents := splitHeader(fresh)
	var h goldenHeader
	if err := json.Unmarshal(oldHeader, &h); err != nil {
		return false, fmt.Errorf("golden header: %w", err)
	}
	if h.EngineVersion >= engineVersion && !bytes.Equal(oldEvents, newEvents) {
		return false, errGoldenGuard
	}
	return true, nil // changed events after a bump, or only the header to refresh
}

func TestGoldenUpdateGuard(t *testing.T) { // item 34
	hdr := func(v int) string { return fmt.Sprintf(`{"engine_version":%d,"level":"x","seed":1}`+"\n", v) }
	oldFile := []byte(hdr(1) + `{"seq":1}` + "\n")
	cases := []struct {
		name    string
		exists  bool
		existed []byte
		fresh   []byte
		write   bool
		refuse  bool
	}{
		{"missing file is written", false, nil, []byte(hdr(1) + `{"seq":1}` + "\n"), true, false},
		{"unchanged events are left alone", true, oldFile, []byte(hdr(1) + `{"seq":1}` + "\n"), false, false},
		{"unchanged events with a new version refresh the header", true, oldFile, []byte(hdr(2) + `{"seq":1}` + "\n"), true, false},
		{"changed events at the same version are refused", true, oldFile, []byte(hdr(1) + `{"seq":2}` + "\n"), false, true},
		{"changed events after a bump are written", true, oldFile, []byte(hdr(2) + `{"seq":2}` + "\n"), true, false},
	}
	for _, c := range cases {
		engine, _ := splitHeader(c.fresh)
		var h goldenHeader
		if err := json.Unmarshal(engine, &h); err != nil {
			t.Fatal(err)
		}
		write, err := goldenUpdate(c.existed, c.exists, c.fresh, h.EngineVersion)
		if (err != nil) != c.refuse || write != c.write {
			t.Errorf("%s: write=%v err=%v, want write=%v refuse=%v", c.name, write, err, c.write, c.refuse)
		}
	}
}

func TestGolden(t *testing.T) { // item 33
	for _, name := range sampleNames {
		lvl := loadSample(t, name)
		pipe := samplePipeline(name)
		for _, pol := range []policy{policyRecover, policyNone} {
			t.Run(name+"-"+pol.name, func(t *testing.T) {
				evs, _, _ := drive(t, lvl, pipe, goldenSeed, pol)
				fresh := renderGolden(t, name, goldenSeed, evs)
				path := filepath.Join("testdata", name+"-"+pol.name+".golden")
				existing, readErr := os.ReadFile(path)
				exists := readErr == nil
				if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
					t.Fatal(readErr)
				}

				if *update {
					write, err := goldenUpdate(existing, exists, fresh, sim.EngineVersion)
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
						t.Fatalf("%s differs from the engine at line %d:\n got  %s\n want %s\nIf the change is intended: bump sim.EngineVersion, run with -update, and give the reason in the PR",
							path, i+1, g, w)
					}
				}
			})
		}
	}
}
