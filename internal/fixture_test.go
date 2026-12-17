package internal

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
	"pgregory.net/rapid"
)

// fixtureDiagnostics is the analyzer's output for one pass, by category and
// line.
type fixtureDiagnostics map[string]map[int]analysis.Diagnostic

// at reports whether a diagnostic of the category is at the line, and whether
// it carries a fix.
//
//declscope:shared // finding_test.go, scopesite_test.go and ignore_test.go inspect diagnostics through it
func (d fixtureDiagnostics) at(category string, line int) (reported, fixed bool) {
	diag, ok := d[category][line]
	return ok, ok && len(diag.SuggestedFixes) > 0
}

// lines returns the sorted line numbers reported under category.
//
//declscope:shared // ignore_test.go compares diagnostic line sets through it
func (d fixtureDiagnostics) lines(category string) []int {
	var out []int
	for line := range d[category] {
		out = append(out, line)
	}
	slices.Sort(out)
	return out
}

// fixtureAnalyze runs the analyzer over variant: the files a driver would hand
// one pass of the package, all in dir. Files not in variant are written to dir
// so unseen reads them from the package folder.
//
//declscope:shared // analyzer unit tests run the analyzer over synthetic packages through it
func fixtureAnalyze(t *testing.T, dir string, files map[string]string, variant []string, opts Options) fixtureDiagnostics {
	t.Helper()
	pass := fixturePass(t, dir, files, variant)
	out := fixtureDiagnostics{}
	pass.Report = func(d analysis.Diagnostic) {
		if out[d.Category] == nil {
			out[d.Category] = map[int]analysis.Diagnostic{}
		}
		out[d.Category][pass.Fset.PositionFor(d.Pos, false).Line] = d
	}
	if _, err := Run(pass, opts); err != nil {
		t.Fatal(err)
	}
	return out
}

// fixturePass type-checks variant and returns the pass a driver would hand the
// analyzer, without running it. Files outside variant are written to dir (which
// is emptied first) so unseen scans see them on disk.
//
//declscope:shared // analyzer unit tests and whole_test.go build analysis passes through it
func fixturePass(t rapid.TB, dir string, files map[string]string, variant []string) *analysis.Pass {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	for name, src := range files {
		if slices.Contains(variant, name) {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fset := token.NewFileSet()
	var parsed []*ast.File
	for _, name := range variant {
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), files[name], parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, f)
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Implicits:  map[ast.Node]types.Object{},
		Instances:  map[*ast.Ident]types.Instance{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	pkg, err := (&types.Config{Importer: fixtureUnsafeOnly{}}).Check("example.com/p", fset, parsed, info)
	if err != nil {
		t.Fatalf("%v\n%s", err, files)
	}
	return &analysis.Pass{
		Fset:      fset,
		Files:     parsed,
		Pkg:       pkg,
		TypesInfo: info,
		ResultOf:  map[*analysis.Analyzer]any{inspect.Analyzer: inspector.New(parsed)},
		ReadFile: func(path string) ([]byte, error) {
			if src, ok := files[filepath.Base(path)]; ok && filepath.Dir(path) == dir {
				return []byte(src), nil
			}
			return os.ReadFile(path)
		},
	}
}

// fixtureUnsafeOnly imports unsafe, which synthetic packages may import to bind
// a name in file scope without external export data.
type fixtureUnsafeOnly struct{}

func (fixtureUnsafeOnly) Import(path string) (*types.Package, error) {
	if path != "unsafe" {
		return nil, fmt.Errorf("fixture imports %s: only unsafe is served", path)
	}
	return types.Unsafe, nil
}

// fixtureSource builds a file line by line and remembers the line of each mark.
//
//declscope:shared // whole_gen_test.go and analyzer unit tests construct marked sources with it
type fixtureSource struct {
	marks map[string]int
	//declscope:private // read through text alone
	lines []string
}

//declscope:shared // callers append unmarked lines
func (s *fixtureSource) add(line string) {
	s.lines = append(s.lines, line)
}

// mark adds the line and records its 1-based line number under key.
//
//declscope:shared // callers mark lines to assert diagnostics against
func (s *fixtureSource) mark(key, line string) {
	if s.marks == nil {
		s.marks = map[string]int{}
	}
	s.add(line)
	s.marks[key] = len(s.lines)
}

//declscope:shared // callers render the built source text
func (s *fixtureSource) text() string { return strings.Join(s.lines, "\n") + "\n" }
