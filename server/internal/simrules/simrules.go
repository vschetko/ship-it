// Package simrules checks the determinism rules of the simulation core (ADR 0001) that no
// linter reports: go statements, floating-point types and literals, channels and select.
// Imports are policed by depguard and forbidigo in .golangci.yml.
//
// It lives outside internal/sim on purpose (spec 0002 item 17): a change to the core can't
// quietly weaken the checks that police it. Changes here need the owner's review.
package simrules

import (
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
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

// CheckDir parses and type-checks every non-test .go file under dir, recursively (one
// package per directory, skipping testdata directories and *_test.go files), and returns
// every violation, sorted by file, line, column. A dir that does not exist returns no
// violations and no error. A parse or type error is returned as an error: the check must
// not pass because it couldn't see the code.
//
// Written types and literals are found syntactically. Type information adds the floats,
// complex numbers and channels that arrive without being spelled out: results of calls
// (x := r.Float64(), ch := events.Stream()) and values from other packages.
func CheckDir(dir string) ([]Violation, error) {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	pkgs := map[string][]string{} // directory -> its non-test .go files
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
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			pkgs[filepath.Dir(path)] = append(pkgs[filepath.Dir(path)], path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, len(pkgs))
	for d := range pkgs {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)

	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "source", nil)
	var out []Violation
	for _, d := range dirs {
		vs, err := checkPackage(fset, imp, d, pkgs[d])
		if err != nil {
			return nil, err
		}
		out = append(out, vs...)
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

func checkPackage(fset *token.FileSet, imp types.Importer, dir string, paths []string) ([]Violation, error) {
	sort.Strings(paths)
	files := make([]*ast.File, 0, len(paths))
	for _, path := range paths {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Uses:  map[*ast.Ident]types.Object{},
	}
	conf := types.Config{Importer: imp}
	pkg, err := conf.Check(dir, fset, files, info)
	if err != nil {
		return nil, fmt.Errorf("type-check %s: %w", dir, err)
	}
	var out []Violation
	for _, file := range files {
		out = append(out, checkFile(fset, file, info, pkg)...)
	}
	return out, nil
}

func checkFile(fset *token.FileSet, file *ast.File, info *types.Info, pkg *types.Package) []Violation {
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
		case *ast.SendStmt:
			add(n, "channel")
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				add(n, "channel")
			}
		case *ast.BasicLit:
			// Imaginary literals are complex floating-point values.
			if n.Kind == token.FLOAT || n.Kind == token.IMAG {
				add(n, "float")
			}
		case *ast.Ident:
			// Name-based: the predeclared types. Shadowing them is no excuse either.
			switch n.Name {
			case "float32", "float64", "complex64", "complex128":
				add(n, "float")
			}
		case *ast.CallExpr:
			if rule := inferred(info, n, isCall(info, n)); rule != "" {
				add(n, rule)
			}
		case *ast.SelectorExpr:
			// A value from another package (pkg.Rate), whose type isn't written here.
			if obj := info.Uses[n.Sel]; obj != nil && obj.Pkg() != nil && obj.Pkg() != pkg {
				if _, isVar := obj.(*types.Var); isVar || isConst(obj) {
					if rule := inferred(info, n, true); rule != "" {
						add(n, rule)
					}
				}
			}
		}
		return true
	})
	return out
}

// isCall reports whether c is a real call, not a conversion (float64(x)) or make/new,
// whose type is already written in the call and caught syntactically.
func isCall(info *types.Info, c *ast.CallExpr) bool {
	if tv, ok := info.Types[c.Fun]; ok && tv.IsType() {
		return false
	}
	if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok {
		if b, ok := info.Uses[id].(*types.Builtin); ok && (b.Name() == "make" || b.Name() == "new") {
			return false
		}
	}
	return true
}

func isConst(obj types.Object) bool {
	_, ok := obj.(*types.Const)
	return ok
}

// inferred returns the rule broken by e's type (float, complex or channel, also inside a
// multi-value result), or "" when check is false or the type is clean.
func inferred(info *types.Info, e ast.Expr, check bool) string {
	if !check {
		return ""
	}
	tv, ok := info.Types[e]
	if !ok || tv.Type == nil {
		return ""
	}
	if tuple, ok := tv.Type.(*types.Tuple); ok {
		for i := range tuple.Len() {
			if rule := ruleFor(tuple.At(i).Type()); rule != "" {
				return rule
			}
		}
		return ""
	}
	return ruleFor(tv.Type)
}

func ruleFor(t types.Type) string {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		if u.Info()&(types.IsFloat|types.IsComplex) != 0 {
			return "float"
		}
	case *types.Chan:
		return "channel"
	}
	return ""
}
