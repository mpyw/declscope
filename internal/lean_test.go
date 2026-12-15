//go:build leanmodel

// The helpers here serve every test that holds the Go gates to the Lean model
// in proof/, on every input the model enumerates. Each test lives in the
// namespace of what it tests (lean_finding_test.go joins finding, and so on),
// so what they all use is package-wide. The tests need DECLSCOPE_LEAN_MODEL
// set to the built declscopemodel binary (cd proof && lake build). A missing
// binary fails the test: a differential test that skips proves nothing.
//
//declscope:shared // every lean_*_test.go file reads the model through these

package internal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"

	"github.com/mpyw/declscope/internal/directive"
	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// leanTable runs declscopemodel and decodes one row per line.
func leanTable[R any](t *testing.T, table string) []R {
	t.Helper()
	bin := os.Getenv("DECLSCOPE_LEAN_MODEL")
	if bin == "" {
		t.Fatal("DECLSCOPE_LEAN_MODEL is not set: run `lake build` in proof/ and set it to proof/.lake/build/bin/declscopemodel")
	}
	out, err := exec.Command(bin, table).Output()
	if err != nil {
		t.Fatalf("declscopemodel %s: %v", table, err)
	}
	var rows []R
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		var r R
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("declscopemodel %s printed %q: %v", table, sc.Text(), err)
		}
		rows = append(rows, r)
	}
	return rows
}

// leanScopes and leanDirective decode the model's spelling of a scope and of a
// directive. A directive is written at pos, so that each level is its own
// physical comment.
var leanScopes = map[string]scope.Scope{"shared": scope.Shared, "private": scope.Private}

func leanDirective(s string, pos token.Pos) directive.Decl {
	if s == "none" {
		return directive.Decl{}
	}
	return directive.Decl{Scope: leanScopes[s], HasScope: true, ScopePos: pos}
}

var leanUnusedModes = map[string]rule.UnusedMode{
	"off": rule.UnusedModeOff, "loose": rule.UnusedModeLoose, "strict": rule.UnusedModeStrict,
}

var leanSurplusModes = map[string]rule.SurplusMode{
	"off": rule.SurplusModeOff, "loose": rule.SurplusModeLoose, "strict": rule.SurplusModeStrict,
}

func leanName(base string, exported bool) string {
	if exported {
		return strings.ToUpper(base[:1]) + base[1:]
	}
	return base
}

// The tests of the Unused, Removal and Surplus tables write each row as Go source
// in a folder, run the analyzer over it as a driver would, and compare its
// diagnostics with the model's verdicts. The scope directives, the chains and
// the uses are read from the files, not built by hand.

// leanDiagnostics is the analyzer's output for one pass, by category and line.
//
//declscope:private // only leanAnalyze hands it out, and no caller spells the type
type leanDiagnostics map[string]map[int]analysis.Diagnostic

// at reports whether a diagnostic of the category is at the line, and whether
// it carries a fix.
func (d leanDiagnostics) at(category string, line int) (reported, fixed bool) {
	diag, ok := d[category][line]
	return ok, ok && len(diag.SuggestedFixes) > 0
}

// leanAnalyze runs the analyzer over the variant: the files a driver would
// hand one pass of the package, all in dir. The pass reads its files from
// files. The others are written to dir, which is emptied first, where unseen
// reads them as it reads a package folder.
func leanAnalyze(t *testing.T, dir string, files map[string]string, variant []string, opts Options) leanDiagnostics {
	t.Helper()
	pass := leanPass(t, dir, files, variant)
	out := leanDiagnostics{}
	pass.Report = func(d analysis.Diagnostic) {
		if out[d.Category] == nil {
			out[d.Category] = map[int]analysis.Diagnostic{}
		}
		out[d.Category][pass.Fset.Position(d.Pos).Line] = d
	}
	if _, err := Run(pass, opts); err != nil {
		t.Fatal(err)
	}
	return out
}

// leanPass type-checks the variant and returns the pass a driver would hand
// the analyzer, as leanAnalyze describes, without running it.
func leanPass(t *testing.T, dir string, files map[string]string, variant []string) *analysis.Pass {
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
	pkg, err := (&types.Config{Importer: leanUnsafeOnly{}}).Check("example.com/p", fset, parsed, info)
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

// leanUnsafeOnly imports unsafe, which a row may import to bind a name in
// file scope, and nothing else.
//
//declscope:private // only leanPass type-checks with it
type leanUnsafeOnly struct{}

func (leanUnsafeOnly) Import(path string) (*types.Package, error) {
	if path != "unsafe" {
		return nil, fmt.Errorf("a lean row imports %s: only unsafe is served", path)
	}
	return types.Unsafe, nil
}

// leanSource builds a file line by line and remembers the line of each mark.
type leanSource struct {
	lines []string //declscope:private // read through text alone
	marks map[string]int
}

func (s *leanSource) add(line string) {
	s.lines = append(s.lines, line)
}

// mark adds the line and records it under key.
func (s *leanSource) mark(key, line string) {
	if s.marks == nil {
		s.marks = map[string]int{}
	}
	s.add(line)
	s.marks[key] = len(s.lines)
}

// directive adds a scope directive written as the model spells it, if any.
func (s *leanSource) directive(key, dir, indent string) {
	if dir != "none" {
		s.mark(key, indent+"//declscope:"+dir)
	}
}

func (s *leanSource) text() string { return strings.Join(s.lines, "\n") + "\n" }
