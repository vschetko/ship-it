package simrules_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/vschetko/ship-it/server/internal/simrules"
)

// Spec 0002 item 17 / ADR 0001: the Simulation core must not use go statements,
// floats, channels or select.

func TestSimCoreHasNoDeterminismViolations(t *testing.T) {
	vs, err := simrules.CheckDir("../sim")
	if err != nil {
		t.Fatalf("CheckDir(../sim): %v", err)
	}
	for _, v := range vs {
		t.Errorf("%s: determinism rule %q broken in the Simulation core", v.Pos, v.Rule)
	}
}

func rules(t *testing.T, fixture string) []string {
	t.Helper()
	vs, err := simrules.CheckDir(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatalf("CheckDir(%s): %v", fixture, err)
	}
	out := []string{}
	for _, v := range vs {
		if v.Pos.Line == 0 || v.Pos.Filename == "" {
			t.Errorf("%s: violation %q has no position: %v", fixture, v.Rule, v.Pos)
		}
		out = append(out, v.Rule)
	}
	return out
}

func TestCheckDirRules(t *testing.T) {
	cases := []struct {
		fixture string
		want    []string
	}{
		{"gostmt", []string{"go-statement"}},
		{"float32", []string{"float"}},
		{"float64", []string{"float"}},
		{"floatlit", []string{"float", "float"}}, // 1.5 and 1e3
		{"imaglit", []string{"float"}},           // imaginary literals are floating-point
		{"chan", []string{"channel"}},
		{"chanrecv", []string{"channel"}},
		{"chansend", []string{"channel"}},
		{"selectstmt", []string{"select"}},
		{"clean", []string{}},
		{"testfile", []string{}},      // _test.go files are skipped
		{"lookalike", []string{}},     // integer literals and float-like names are fine
		{"nested", []string{"float"}}, // recursive
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			if got := rules(t, c.fixture); !reflect.DeepEqual(got, c.want) {
				t.Errorf("rules = %v, want %v", got, c.want)
			}
		})
	}
}

func TestCheckDirReportsPositionOfOffendingNode(t *testing.T) {
	vs, err := simrules.CheckDir("testdata/gostmt")
	if err != nil || len(vs) != 1 {
		t.Fatalf("got %v, %v; want one violation", vs, err)
	}
	if vs[0].Pos.Line != 4 || filepath.Base(vs[0].Pos.Filename) != "x.go" {
		t.Errorf("Pos = %v, want x.go line 4", vs[0].Pos)
	}
}

func TestCheckDirMissingDirIsNotAnError(t *testing.T) {
	vs, err := simrules.CheckDir("testdata/does-not-exist")
	if err != nil || len(vs) != 0 {
		t.Errorf("got %v, %v; want no violations and no error", vs, err)
	}
}
