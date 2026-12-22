package rulebook_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/enoraminc/rulebook"

// goSourceFiles returns every Go file in the module. The working directory of this
// test is the module root.
func goSourceFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// ux is not Go, and its installed packages may contain Go files.
			if path == ".git" || path == "ux" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("found no Go files, so nothing was checked")
	}
	return files
}

// isStdlib reports whether an import path is in the standard library. The first part
// of any other path is a host name, which has a dot.
func isStdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

// TestStdlibOnlyImports: the module imports the standard library and itself, and
// nothing else, in tests too.
func TestStdlibOnlyImports(t *testing.T) {
	fset := token.NewFileSet()
	for _, file := range goSourceFiles(t) {
		f, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("%s: unquote import %s: %v", file, imp.Path.Value, err)
			}
			if isStdlib(path) || path == modulePath || strings.HasPrefix(path, modulePath+"/") {
				continue
			}
			t.Errorf("%s imports %q, which is outside the standard library", file, path)
		}
	}
}

// wallClockCalls are the functions in package time that read the clock.
var wallClockCalls = map[string]bool{"Now": true, "Since": true, "Until": true}

// TestNoWallClockOutsideTests: only a test may ask what time it is. All other code
// must be given the time.
func TestNoWallClockOutsideTests(t *testing.T) {
	fset := token.NewFileSet()
	for _, file := range goSourceFiles(t) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		// Find the name that "time" is imported under, so that renaming it does
		// not avoid the check. A dot import would hide the calls, so refuse it.
		timeNames := map[string]bool{}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path != "time" {
				continue
			}
			name := "time"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "." {
				pos := fset.Position(imp.Pos())
				t.Errorf("%s:%d dot-imports time, which hides clock reads", pos.Filename, pos.Line)
				continue
			}
			timeNames[name] = true
		}
		if len(timeNames) == 0 {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || !timeNames[pkg.Name] || !wallClockCalls[sel.Sel.Name] {
				return true
			}
			pos := fset.Position(sel.Pos())
			t.Errorf("%s:%d reads the clock (time.%s); take the time as an argument", pos.Filename, pos.Line, sel.Sel.Name)
			return true
		})
	}
}
