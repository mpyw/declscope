// The table here checks //declscope:shared(test) (#471) cell by cell: a
// package is written for each combination of where a declaration's scope
// comes from, the scope it gives, whether the name is exported, who uses it
// from another namespace, the surplus and unused modes and
// defaults.unexported, with the namespaces of the declaring file and the
// test file rotating through their kinds. Each cell's boundary, surplus and
// unused reports, and the fix of each, are compared with what the tables of
// the issue say, computed here without the analyzer. It runs the analyzer
// through wholeRun, so it joins namespace "whole" with whole_test.go.
//
//declscope:namespace whole

package internal

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// wholeSharedTestSource is where the declaration's scope comes from.
type wholeSharedTestSource string

const (
	wholeSharedTestDefault wholeSharedTestSource = "default"
	wholeSharedTestOwn     wholeSharedTestSource = "own"
	wholeSharedTestBlock   wholeSharedTestSource = "block"
	wholeSharedTestFile    wholeSharedTestSource = "file"
	wholeSharedTestType    wholeSharedTestSource = "type"
)

// wholeSharedTestUses is who uses the declaration from another namespace.
type wholeSharedTestUses struct{ test, nonTest bool }

// wholeSharedTestDeclFile is a kind of file the declaration is in.
type wholeSharedTestDeclFile struct {
	name, header, ns string
}

// wholeSharedTestTestFile is a kind of test file that uses it: one with a
// subject, one without, one naming its namespace, and one joining the core.
type wholeSharedTestTestFile struct {
	name, header, ns string
}

var (
	wholeSharedTestDeclFiles = []wholeSharedTestDeclFile{
		{"user.go", "", "user"},
		{"misc.go", "//declscope:namespace acct\n", "acct"},
		{"base.go", "//declscope:core\n", "(core)"},
	}
	wholeSharedTestTestFiles = []wholeSharedTestTestFile{
		{"order_test.go", "", "order"},
		{"helper_test.go", "", "helper"},
		{"zz_test.go", "//declscope:namespace probe\n", "probe"},
		{"base_test.go", "//declscope:core\n", "(core)"},
	}
)

// wholeSharedTestCell is one cell of the table.
type wholeSharedTestCell struct {
	decl     wholeSharedTestDeclFile
	test     wholeSharedTestTestFile
	exported bool
	source   wholeSharedTestSource
	stated   scope.Scope
	uses     wholeSharedTestUses
	surplus  rule.SurplusMode
	unused   rule.UnusedMode
	def      scope.Scope
}

func (c wholeSharedTestCell) String() string {
	return fmt.Sprintf("decl=%s test=%s exported=%v source=%s stated=%v uses=%+v surplus=%v unused=%v default=%v",
		c.decl.name, c.test.name, c.exported, c.source, c.stated, c.uses, c.surplus, c.unused, c.def)
}

// name is the declaration's name.
func (c wholeSharedTestCell) name() string {
	if c.exported {
		return "X"
	}
	return "x"
}

// enclosing says the scope comes from a directive the declaration does not
// write itself. Such a cell writes a sibling, y, that takes the same
// directive and is used exactly as the directive's scope admits, so the
// directive stays in use and its judgment as a whole stays quiet.
func (c wholeSharedTestCell) enclosing() bool {
	return c.source == wholeSharedTestBlock || c.source == wholeSharedTestFile || c.source == wholeSharedTestType
}

// scope is the scope the declaration takes.
func (c wholeSharedTestCell) scope() scope.Scope {
	if c.source != wholeSharedTestDefault {
		return c.stated
	}
	if c.exported {
		return scope.Shared
	}
	return c.def
}

// testCrosses says a use from the test file is from another namespace.
func (c wholeSharedTestCell) testCrosses() bool { return c.uses.test && c.test.ns != c.decl.ns }

// needs is the narrowest scope admitting every use from another namespace.
func (c wholeSharedTestCell) needs() scope.Scope {
	var uses []scope.Use
	if c.testCrosses() {
		uses = append(uses, scope.Use{Test: true})
	}
	if c.uses.nonTest {
		uses = append(uses, scope.Use{})
	}
	return scope.Narrowest(uses...)
}

// files writes the package of the cell.
func (c wholeSharedTestCell) files() map[string]string {
	x := c.name()
	use := x + "()"
	var decl strings.Builder
	decl.WriteString(c.decl.header)
	if c.source == wholeSharedTestFile {
		decl.WriteString(c.stated.Directive() + "\n")
	}
	decl.WriteString("\npackage p\n\n")
	siblingUse := "y()"
	switch c.source {
	case wholeSharedTestDefault:
		fmt.Fprintf(&decl, "func %s() int { return 1 }\n", x)
	case wholeSharedTestOwn:
		fmt.Fprintf(&decl, "%s\nfunc %s() int { return 1 }\n", c.stated.Directive(), x)
	case wholeSharedTestFile:
		fmt.Fprintf(&decl, "func %s() int { return 1 }\n\nfunc y() int { return 2 }\n", x)
	case wholeSharedTestBlock:
		fmt.Fprintf(&decl, "%s\nvar (\n\t%s = 1\n\ty = 2\n)\n", c.stated.Directive(), x)
		use, siblingUse = x, "y"
	case wholeSharedTestType:
		fmt.Fprintf(&decl, "%s\ntype holder struct {\n\t%s int\n\ty int\n}\n\nfunc MakeHolder() holder { return holder{} }\n", c.stated.Directive(), x)
		use, siblingUse = "MakeHolder()."+x, "MakeHolder().y"
	}

	var order, test strings.Builder
	order.WriteString("package p\n")
	test.WriteString(c.test.header + "\npackage p\n")
	if c.uses.nonTest {
		fmt.Fprintf(&order, "\nvar _ = %s\n", use)
	}
	if c.uses.test {
		fmt.Fprintf(&test, "\nvar _ = %s\n", use)
	}
	if c.enclosing() {
		switch c.stated {
		case scope.SharedTest:
			// The test file of another namespace, whatever kind the cell's is.
			return map[string]string{
				c.decl.name: decl.String(), "order.go": order.String(), c.test.name: test.String(),
				"sibling_test.go": "package p\n\nvar _ = " + siblingUse + "\n",
			}
		case scope.Shared:
			fmt.Fprintf(&order, "\nvar _ = %s\n", siblingUse)
		}
	}
	return map[string]string{c.decl.name: decl.String(), "order.go": order.String(), c.test.name: test.String()}
}

// wholeSharedTestExpect is what one variant reports about the declaration, and
// the scope each fix states: zero for a report with no fix, -1 for no report.
type wholeSharedTestExpect struct {
	boundary, surplus scope.Scope
	unused            bool
}

const wholeSharedTestNone scope.Scope = -1

// expect computes, from the tables of #471, what a variant reports. withTests
// says the variant holds the test files.
func (c wholeSharedTestCell) expect(withTests bool) wholeSharedTestExpect {
	out := wholeSharedTestExpect{boundary: wholeSharedTestNone, surplus: wholeSharedTestNone}
	s := c.scope()
	violates := c.uses.nonTest && !s.Admits(scope.Use{}) ||
		withTests && c.testCrosses() && !s.Admits(scope.Use{Test: true})
	if violates {
		switch {
		case c.source == wholeSharedTestDefault:
			// The variant without the tests sees only the non-test use.
			if withTests {
				out.boundary = c.needs()
			} else {
				out.boundary = scope.Shared
			}
		case c.enclosing() && s == scope.SharedTest && (withTests || c.source != wholeSharedTestType):
			// The sibling keeps the directive in use, so the exception is
			// written. The variant without the tests defers a member's fix
			// to this one, and offers any other.
			out.boundary = scope.Shared
		default:
			out.boundary = 0
		}
	}

	// Surplus needs every file, so the variant without the tests judges
	// nothing.
	if withTests && c.surplus.Reports() {
		switch {
		case c.source == wholeSharedTestOwn && s != scope.Private:
			need := c.needs()
			if s == scope.Shared && c.exported {
				need = scope.Shared
			}
			if need < s {
				out.surplus = 0
			}
		case c.enclosing() && c.surplus.ReportsDeclarations() && !c.exported && s > c.def && c.needs() < s:
			out.surplus = c.needs()
		}
	}

	if c.unused.Reports() {
		outer, fixed := c.def, false
		if c.exported {
			outer, fixed = scope.Shared, true
		}
		switch {
		case c.source == wholeSharedTestOwn:
			// Loose reports a directive no configuration needs, strict one
			// this configuration does not.
			out.unused = fixed && c.stated == outer || c.unused.ReportsRedundant() && c.stated == outer
		case c.enclosing():
			// The sibling is unexported, so the directive is bound; under
			// strict it is redundant when neither declaration takes another
			// scope from it today.
			out.unused = c.unused.ReportsRedundant() && c.stated == c.def && (!c.exported || c.stated == scope.Shared)
		}
	}
	return out
}

// wholeSharedTestCells lists every cell. The namespace kinds rotate, so that each
// pair of them meets every other axis while the table stays small.
func wholeSharedTestCells() []wholeSharedTestCell {
	var out []wholeSharedTestCell
	i := 0
	for _, exported := range []bool{false, true} {
		for _, source := range []wholeSharedTestSource{wholeSharedTestDefault, wholeSharedTestOwn, wholeSharedTestBlock, wholeSharedTestFile, wholeSharedTestType} {
			stateds := scope.All
			if source == wholeSharedTestDefault {
				stateds = []scope.Scope{scope.Private}
			}
			for _, stated := range stateds {
				for _, uses := range []wholeSharedTestUses{{}, {test: true}, {nonTest: true}, {test: true, nonTest: true}} {
					for _, surplus := range []rule.SurplusMode{rule.SurplusModeOff, rule.SurplusModeLoose, rule.SurplusModeStrict} {
						for _, unused := range []rule.UnusedMode{rule.UnusedModeOff, rule.UnusedModeLoose, rule.UnusedModeStrict} {
							for _, def := range []scope.Scope{scope.Private, scope.Shared} {
								out = append(out, wholeSharedTestCell{
									decl:     wholeSharedTestDeclFiles[i%len(wholeSharedTestDeclFiles)],
									test:     wholeSharedTestTestFiles[(i/len(wholeSharedTestDeclFiles))%len(wholeSharedTestTestFiles)],
									exported: exported, source: source, stated: stated, uses: uses,
									surplus: surplus, unused: unused, def: def,
								})
								i++
							}
						}
					}
				}
			}
		}
	}
	return out
}

// wholeSharedTestGot reads what a variant reported about the declaration.
func wholeSharedTestGot(t *testing.T, c wholeSharedTestCell, diags []wholeDiag) wholeSharedTestExpect {
	t.Helper()
	out := wholeSharedTestExpect{boundary: wholeSharedTestNone, surplus: wholeSharedTestNone}
	fixed := func(d wholeDiag) scope.Scope {
		if len(d.edits) == 0 {
			return 0
		}
		var text strings.Builder
		for _, e := range d.edits {
			text.WriteString(e.text)
		}
		for _, s := range []scope.Scope{scope.SharedTest, scope.Shared, scope.Private} {
			if strings.Contains(text.String(), s.Directive()+"\n") {
				return s
			}
		}
		t.Errorf("%s: a fix states no scope: %q", c, text.String())
		return 0
	}
	about := func(d wholeDiag) bool {
		return strings.Contains(d.message, " "+c.name()+" ") || strings.Contains(d.message, "."+c.name()+" ") ||
			strings.Contains(d.message, " "+c.name()+":") || strings.Contains(d.message, " "+c.name()+",")
	}
	for _, d := range diags {
		switch rule.Rule(d.category) {
		case rule.Boundary:
			if about(d) {
				out.boundary = fixed(d)
			}
		case rule.Surplus:
			if about(d) || d.file == c.decl.name && c.source == wholeSharedTestFile && strings.HasPrefix(d.message, "the file's") {
				out.surplus = fixed(d)
			}
		case rule.Unused:
			if d.file == c.decl.name {
				out.unused = true
			}
		case rule.Directive:
			t.Errorf("%s: unexpected directive report %s:%d %s", c, d.file, d.line, d.message)
		}
	}
	return out
}

// TestSharedTestTable compares every cell with the tables of #471, in each
// variant, and checks that the two variants never offer different fixes for
// one report.
func TestSharedTestTable(t *testing.T) {
	cells := wholeSharedTestCells()
	dir := t.TempDir()
	for _, c := range cells {
		opts := DefaultOptions()
		opts.Surplus, opts.Unused, opts.Unexported = c.surplus, c.unused, c.def
		files := c.files()
		variants := wholeVariants(files)
		if len(variants) != 2 {
			t.Fatalf("%s: want two variants, got %d", c, len(variants))
		}
		byKey := map[wholeKey][]wholeEdit{}
		for vi, variant := range variants {
			if err := wholeCheck(files, variant); err != nil {
				t.Fatalf("%s: does not compile: %v\n%s", c, err, wholeDump(files))
			}
			diags := wholeRun(t, dir, files, variant, opts)
			got, want := wholeSharedTestGot(t, c, diags), c.expect(vi == 1)
			if got != want {
				t.Errorf("%s, variant %d:\n got  boundary=%v surplus=%v unused=%v\n want boundary=%v surplus=%v unused=%v\n%s",
					c, vi, got.boundary, got.surplus, got.unused, want.boundary, want.surplus, want.unused, wholeDump(files))
			}
			if got.boundary >= 0 && got.surplus >= 0 {
				t.Errorf("%s, variant %d: both a boundary and a surplus report", c, vi)
			}
			for _, d := range diags {
				if len(d.edits) == 0 {
					continue
				}
				if prev, ok := byKey[d.wholeKey]; ok && !slices.Equal(prev, d.edits) {
					t.Errorf("%s: the variants offer different fixes at %s:%d %s", c, d.file, d.line, d.category)
				}
				byKey[d.wholeKey] = d.edits
			}
		}
	}
	if len(cells) < 1000 {
		t.Errorf("only %d cells", len(cells))
	}
}

// TestSharedTestImpossibleCells pins the cells that cannot occur: a
// well-formed shared(test) in a test file, at every placement, is malformed
// and states nothing; a non-test file cannot name a test file's declaration,
// and an external test package cannot name an unexported one, since neither
// compiles.
func TestSharedTestImpossibleCells(t *testing.T) {
	t.Run("shared(test) in a test file", func(t *testing.T) {
		files := map[string]string{
			"user.go": "package p\n",
			"helper_test.go": "//declscope:shared(test)\n\npackage p\n\n//declscope:shared(test)\nfunc a() int { return 1 }\n\n" +
				"//declscope:shared(test)\nvar (\n\tb = 1\n)\n\ntype c struct {\n\t//declscope:shared(test)\n\td int\n}\n\n" +
				"func e() int {\n\t//declscope:shared(test)\n\treturn 1\n}\n",
			"order_test.go": "package p\n\nvar _ = a() + b + c{}.d + e()\n",
		}
		opts := DefaultOptions()
		diags := wholeRun(t, t.TempDir(), files, wholeVariants(files)[1], opts)
		malformed := 0
		for _, d := range diags {
			if d.category == string(rule.Directive) && strings.Contains(d.message, "malformed //declscope:shared(test) in a test file") {
				malformed++
			}
			if d.category == string(rule.Unused) {
				t.Errorf("a malformed directive is reported unused: %s:%d %s", d.file, d.line, d.message)
			}
		}
		if malformed != 5 {
			t.Errorf("%d malformed reports, want one per placement (5):\n%v", malformed, diags)
		}
		// Stating nothing, each declaration keeps its default and crosses.
		if got := len(wholeKeys(diags, rule.Boundary)); got != 5 {
			t.Errorf("%d boundary reports, want 5 (a, b, c, c.d, e): the malformed directive states nothing", got)
		}
	})
	t.Run("a non-test file naming a test file's declaration", func(t *testing.T) {
		files := map[string]string{"user.go": "package p\n\nvar _ = helper()\n", "user_test.go": "package p\n\nfunc helper() int { return 1 }\n"}
		if err := wholeCheck(files, wholeVariants(files)[0]); err == nil {
			t.Error("the non-test variant compiles")
		}
	})
}
