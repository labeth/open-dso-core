// ENGMODEL-OWNER-UNIT: FU-DSO-FAULTS

// Package scan finds goroutines started past package faults, for the tests of
// the core and of each scope's application.
package scan

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

// Bare are the places below root, but not in the directories skip (paths from
// root), where a goroutine starts that no Keeper keeps: a go statement, a
// WaitGroup's Go, a time.AfterFunc. Tests are not looked at.
// TRLC-LINKS: REQ-DSO-1101
func Bare(root string, skip ...string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); slices.Contains(skip, filepath.ToSlash(rel)) || name == "testdata" || name == "node_modules" || rel != "." && strings.HasPrefix(name, ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if what := starts(n); what != "" {
				out = append(out, fmt.Sprintf("%s:%d: %s", rel, fset.Position(n.Pos()).Line, what))
			}
			return true
		})
		return nil
	})
	return out, err
}

// starts is how n starts a goroutine by itself, "" when it does not. A Keeper's
// Go has a name before its function, a WaitGroup's none.
// TRLC-LINKS: REQ-DSO-1101
func starts(n ast.Node) string {
	if _, ok := n.(*ast.GoStmt); ok {
		return "a go statement"
	}
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return ""
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	switch {
	case !ok:
	case sel.Sel.Name == "Go" && len(call.Args) == 1:
		return "a WaitGroup's Go"
	case sel.Sel.Name == "AfterFunc":
		if x, ok := sel.X.(*ast.Ident); ok && x.Name == "time" {
			return "time.AfterFunc"
		}
	}
	return ""
}
