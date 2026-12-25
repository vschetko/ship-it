package level

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// nameRule is the level id rule: names are ids in URLs and in the API (spec 0005 item 4).
var nameRule = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// LoadDir loads every level in dir: each *.yaml file that is not a *.tuning.yaml file, with
// its tuning file beside it. The levels come back sorted by name. Any bad level, a
// duplicate name, a name that breaks the id rule, or a directory with no level is an error,
// so the server refuses to start rather than serve part of its levels (spec 0005 item 1).
func LoadDir(dir string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("level: read %s: %w", dir, err)
	}
	var files []File
	seen := map[string]string{} // name -> path
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".yaml") || strings.HasSuffix(n, ".tuning.yaml") {
			continue
		}
		path := filepath.Join(dir, n)
		f, err := Load(path)
		if err != nil {
			return nil, err
		}
		name := f.Level.Name
		if !nameRule.MatchString(name) {
			return nil, fieldError(path, "name", "%q is not a level id (1-64 of a-z, 0-9 and -)", name)
		}
		if first, ok := seen[name]; ok {
			return nil, fieldError(path, "name", "%q is already the name of %s", name, first)
		}
		seen[name] = path
		files = append(files, f)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("level: %s holds no level", dir)
	}
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Level.Name, b.Level.Name) })
	return files, nil
}
