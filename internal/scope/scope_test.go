package scope_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mpyw/declscope/internal/scope"
)

// TestScopeSpellings pins the two names each level has: the directive that
// selects it, which a diagnostic offers as the remedy and a config file writes,
// and the prose name a message reads it back as. A level whose directive did
// not round-trip through Parse would be a scope nobody could state.
func TestScopeSpellings(t *testing.T) {
	tests := []struct {
		s         scope.Scope
		keyword   string
		directive string
		text      string
	}{
		{scope.Shared, "shared", "//declscope:shared", "shared"},
		{scope.SharedTest, "shared(test)", "//declscope:shared(test)", "shared(test)"},
		{scope.Private, "private", "//declscope:private", "private"},
	}
	for _, tt := range tests {
		t.Run(tt.keyword, func(t *testing.T) {
			if got := tt.s.Directive(); got != tt.directive {
				t.Errorf("Directive() = %q, want %q", got, tt.directive)
			}
			if got := tt.s.String(); got != tt.text {
				t.Errorf("String() = %q, want %q", got, tt.text)
			}
			got, ok := scope.Parse(tt.keyword)
			if !ok || got != tt.s {
				t.Errorf("Parse(%q) = %v, %v, want %v, true", tt.keyword, got, ok, tt.s)
			}
		})
	}
}

// TestScopeRejectsUnknown checks the other half: a keyword naming no level is
// refused rather than resolved to the zero value, which would silently narrow
// or widen whatever carried the typo. "package" is the keyword before v0.19.0
// and is refused like any other: see #186. shared(test) has one spelling, so
// every other spelling of it is refused too (#471).
func TestScopeRejectsUnknown(t *testing.T) {
	for _, keyword := range []string{
		"", "public", "Shared", "internal", "package",
		"shared()", "shared(x)", "shared( test )", "shared (test)", "shared(Test)", "private(test)", "test",
	} {
		if got, ok := scope.Parse(keyword); ok {
			t.Errorf("Parse(%q) = %v, true, want false", keyword, got)
		}
	}
	// A value outside the enum renders rather than passing for a level.
	other := scope.Scope(42)
	if got := other.String(); got != "unknown" {
		t.Errorf("String() = %q, want %q", got, "unknown")
	}
	if got := other.Directive(); got != "" {
		t.Errorf("Directive() = %q, want an empty string", got)
	}
	for _, u := range scopeUses() {
		if other.Admits(u) {
			t.Errorf("Scope(42).Admits(%+v) = true, want false", u)
		}
	}
}

func scopeUses() []scope.Use {
	return []scope.Use{
		{Test: false, SameNamespace: false},
		{Test: true, SameNamespace: false},
		{Test: false, SameNamespace: true},
		{Test: true, SameNamespace: true},
	}
}

// TestScopeAdmits pins who may use each level, the table of #471.
func TestScopeAdmits(t *testing.T) {
	want := map[scope.Scope][]bool{
		// production elsewhere, test elsewhere, production same, test same
		scope.Private:    {false, false, true, true},
		scope.SharedTest: {false, true, true, true},
		scope.Shared:     {true, true, true, true},
	}
	for s, row := range want {
		for i, u := range scopeUses() {
			if got := s.Admits(u); got != row[i] {
				t.Errorf("%v.Admits(%+v) = %v, want %v", s, u, got, row[i])
			}
		}
	}
}

// TestScopesNest checks G2 of #471: whatever a level admits, every wider level
// admits too, so All is ordered by who may use the declaration.
func TestScopesNest(t *testing.T) {
	for i := range scope.All {
		for _, wider := range scope.All[i:] {
			for _, u := range scopeUses() {
				if scope.All[i].Admits(u) && !wider.Admits(u) {
					t.Errorf("%v admits %+v and the wider %v does not", scope.All[i], u, wider)
				}
			}
		}
		if i > 0 && scope.All[i-1] >= scope.All[i] {
			t.Errorf("All is not in the order of the values: %v before %v", scope.All[i-1], scope.All[i])
		}
	}
}

// TestScopeNarrowest checks that Narrowest picks the first level of All that
// admits every use, over every set of the four kinds of use.
func TestScopeNarrowest(t *testing.T) {
	kinds := scopeUses()
	for mask := range 1 << len(kinds) {
		var uses []scope.Use
		for i, u := range kinds {
			if mask&(1<<i) != 0 {
				uses = append(uses, u)
			}
		}
		got := scope.Narrowest(uses...)
		for _, u := range uses {
			if !got.Admits(u) {
				t.Errorf("Narrowest(%+v) = %v, which does not admit %+v", uses, got, u)
			}
		}
		for _, s := range scope.All {
			if s >= got {
				break
			}
			if !slices.ContainsFunc(uses, func(u scope.Use) bool { return !s.Admits(u) }) {
				t.Errorf("Narrowest(%+v) = %v, but the narrower %v admits every use", uses, got, s)
			}
		}
	}
	if got := scope.Narrowest(); got != scope.Private {
		t.Errorf("Narrowest() = %v, want private", got)
	}
}

// scopeConstants reads the names of the constants scope.go declares of type
// Scope, from the source.
func scopeConstants(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "scope.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, spec := range g.Specs {
			for _, n := range spec.(*ast.ValueSpec).Names {
				names = append(names, n.Name)
			}
		}
	}
	return names
}

// TestScopeAllIsEveryLevel fails when a level is declared and not listed in
// All, which every exhaustive answer is taken over.
func TestScopeAllIsEveryLevel(t *testing.T) {
	names := scopeConstants(t)
	if len(names) != len(scope.All) {
		t.Fatalf("scope.go declares %v, and All has %d levels", names, len(scope.All))
	}
	for i, s := range scope.All {
		if got, ok := scope.Parse(s.String()); !ok || got != s || int(s) != i {
			t.Errorf("All[%d] = %v does not round-trip in order", i, s)
		}
	}
}

// TestScopeSwitchesAreExhaustive checks G7 of #471 for every switch in the
// analyzer and the commands: a switch with a case naming a level names every
// level. A default arm does not count, since a new level would fall into it
// without anyone deciding what it means there. A comparison with one level
// is not checked here; each was audited when shared(test) was added.
func TestScopeSwitchesAreExhaustive(t *testing.T) {
	names := scopeConstants(t)
	isLevel := func(e ast.Expr, inScope bool) (string, bool) {
		switch e := e.(type) {
		case *ast.SelectorExpr:
			if x, ok := e.X.(*ast.Ident); ok && x.Name == "scope" && slices.Contains(names, e.Sel.Name) {
				return e.Sel.Name, true
			}
		case *ast.Ident:
			if inScope && slices.Contains(names, e.Name) {
				return e.Name, true
			}
		}
		return "", false
	}
	checked := 0
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			inScope := f.Name.Name == "scope"
			ast.Inspect(f, func(n ast.Node) bool {
				sw, ok := n.(*ast.SwitchStmt)
				if !ok {
					return true
				}
				named := map[string]bool{}
				for _, stmt := range sw.Body.List {
					for _, e := range stmt.(*ast.CaseClause).List {
						if name, ok := isLevel(e, inScope); ok {
							named[name] = true
						}
					}
				}
				if len(named) == 0 {
					return true
				}
				checked++
				for _, name := range names {
					if !named[name] {
						t.Errorf("%s: a switch over scope levels has no case for %s", path, name)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked == 0 {
		t.Error("no switch over scope levels was found, so the check checks nothing")
	}
}
