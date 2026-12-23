// Package simrules checks the determinism rules of the simulation core (ADR 0001) that no
// linter reports: go statements, floating-point types and literals, channels and select.
// Imports are policed by depguard and forbidigo in .golangci.yml.
//
// It lives outside internal/sim on purpose (spec 0002 item 17): a change to the core can't
// quietly weaken the checks that police it. Changes here need the owner's review.
package simrules

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Violation is one breach of the determinism rules (ADR 0001) that lint can't catch.
type Violation struct {
	Pos  token.Position // file:line:col of the offending node
	Rule string         // one of: "go-statement", "float", "channel", "select"
}

// CheckDir parses every non-test .go file under dir, recursively (skipping testdata
// directories and *_test.go files), and returns every violation, sorted by file, line,
// column. A dir that does not exist returns no violations and no error. A parse error is
// returned as an error.
func CheckDir(dir string) ([]Violation, error) {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	fset := token.NewFileSet()
	var out []Violation
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != dir && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		out = append(out, checkFile(fset, file)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Pos, out[j].Pos
		if a.Filename != b.Filename {
			return a.Filename < b.Filename
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
	return out, nil
}

func checkFile(fset *token.FileSet, file *ast.File) []Violation {
	var out []Violation
	add := func(n ast.Node, rule string) {
		out = append(out, Violation{Pos: fset.Position(n.Pos()), Rule: rule})
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GoStmt:
			add(n, "go-statement")
		case *ast.SelectStmt:
			add(n, "select")
		case *ast.ChanType:
			add(n, "channel")
		case *ast.BasicLit:
			// Imaginary literals are complex floating-point values.
			if n.Kind == token.FLOAT || n.Kind == token.IMAG {
				add(n, "float")
			}
		case *ast.Ident:
			// Name-based: the predeclared types. Shadowing them is no excuse either.
			if n.Name == "float32" || n.Name == "float64" {
				add(n, "float")
			}
		}
		return true
	})
	return out
}
