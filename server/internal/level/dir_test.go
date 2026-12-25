package level_test

// Spec 0005 items 1, 3 and 4: the seed field, loading a directory of levels, level ids.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/level"
)

func TestLoadReadsTheSeed(t *testing.T) { // spec 0005 item 3
	public := readFixture(t, "level.yaml")
	dir := t.TempDir()
	writeLevel(t, dir, "a", strings.Replace(public, "seed: 1\n", "seed: 18446744073709551615\n", 1))
	f, err := level.Load(filepath.Join(dir, "a.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if f.Seed != 18446744073709551615 {
		t.Errorf("Seed = %d, want 18446744073709551615 (any unsigned integer)", f.Seed)
	}
}

func TestLoadRequiresAnUnsignedSeed(t *testing.T) { // spec 0005 item 3
	for _, dir := range []string{"missing_seed", "negative_seed"} {
		t.Run(dir, func(t *testing.T) {
			_, err := level.Load(filepath.Join("testdata", dir, "level.yaml"))
			if err == nil {
				t.Fatalf("Load accepted testdata/%s", dir)
			}
			for _, w := range []string{"level.yaml", "seed"} {
				if dir == "negative_seed" && w == "seed" {
					continue // a type error from the YAML decoder names the line, not the field
				}
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}

func TestSampleLevelsHaveASeed(t *testing.T) { // spec 0005 item 3
	for _, name := range []string{"sample-linear", "sample-parallel"} {
		data, err := os.ReadFile(samplePath(name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains("\n"+string(data), "\nseed:") {
			t.Errorf("%s.yaml has no seed field", name)
		}
		if _, err := level.Load(samplePath(name)); err != nil {
			t.Errorf("Load(%s): %v", name, err)
		}
	}
}

func readFixture(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "valid", file))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// writeLevel writes <file>.yaml (the given public text) and the valid tuning file beside it.
func writeLevel(t *testing.T, dir, file, public string) {
	t.Helper()
	for path, text := range map[string]string{
		file + ".yaml":        public,
		file + ".tuning.yaml": readFixture(t, "level.tuning.yaml"),
	} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func named(t *testing.T, name string) string {
	t.Helper()
	return strings.Replace(readFixture(t, "level.yaml"), "name: tiny\n", "name: \""+name+"\"\n", 1)
}

func TestLoadDirLoadsEveryLevelSortedByName(t *testing.T) { // spec 0005 item 1
	dir := t.TempDir()
	writeLevel(t, dir, "a-file", named(t, "zulu"))
	writeLevel(t, dir, "b-file", named(t, "alpha-2"))
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not a level"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := level.LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Level.Name)
	}
	if want := []string{"alpha-2", "zulu"}; !slices.Equal(names, want) {
		t.Errorf("names = %v, want %v (tuning files and other files are not levels)", names, want)
	}
}

func TestLoadDirLoadsTheSamples(t *testing.T) { // spec 0005 items 1, 4
	files, err := level.LoadDir(filepath.Join("..", "..", "..", "levels", "samples"))
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if len(files) != 2 || files[0].Level.Name != "sample-linear" || files[1].Level.Name != "sample-parallel" {
		t.Errorf("loaded %d levels, want sample-linear then sample-parallel", len(files))
	}
}

func TestLoadDirErrorsNameTheFile(t *testing.T) { // spec 0005 items 1, 4
	cases := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  []string // at least one of these
	}{
		{"a bad level", func(t *testing.T, dir string) {
			writeLevel(t, dir, "good", named(t, "good"))
			writeLevel(t, dir, "broken", "name: broken\n")
		}, []string{"broken.yaml"}},
		{"a duplicate name", func(t *testing.T, dir string) {
			writeLevel(t, dir, "first", named(t, "same"))
			writeLevel(t, dir, "second", named(t, "same"))
		}, []string{"first.yaml", "second.yaml"}},
		{"an upper-case name", func(t *testing.T, dir string) { writeLevel(t, dir, "upper", named(t, "Tiny")) }, []string{"upper.yaml"}},
		{"a name with a space", func(t *testing.T, dir string) { writeLevel(t, dir, "space", named(t, "a b")) }, []string{"space.yaml"}},
		{"an empty name", func(t *testing.T, dir string) { writeLevel(t, dir, "empty", named(t, "")) }, []string{"empty.yaml"}},
		{"a name of 65 characters", func(t *testing.T, dir string) {
			writeLevel(t, dir, "long", named(t, strings.Repeat("a", 65)))
		}, []string{"long.yaml"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			c.setup(t, dir)
			_, err := level.LoadDir(dir)
			if err == nil {
				t.Fatal("LoadDir succeeded, want an error")
			}
			if !slices.ContainsFunc(c.want, func(w string) bool { return strings.Contains(err.Error(), w) }) {
				t.Errorf("error %q names none of %v", err, c.want)
			}
		})
	}
}

func TestLoadDirAcceptsA64CharacterName(t *testing.T) { // spec 0005 item 4
	dir := t.TempDir()
	writeLevel(t, dir, "long", named(t, strings.Repeat("a", 64)))
	if _, err := level.LoadDir(dir); err != nil {
		t.Errorf("LoadDir: %v", err)
	}
}

func TestLoadDirRefusesAnEmptyOrMissingDirectory(t *testing.T) { // spec 0005 item 1
	for name, dir := range map[string]string{"empty": t.TempDir(), "missing": filepath.Join(t.TempDir(), "nowhere")} {
		t.Run(name, func(t *testing.T) {
			_, err := level.LoadDir(dir)
			if err == nil || !strings.Contains(err.Error(), dir) {
				t.Errorf("err = %v, want an error naming %s", err, dir)
			}
		})
	}
}
