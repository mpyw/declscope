package declscope_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/mpyw/declscope"
)

// The fixtures of //declscope:shared(test) (#471) report much in the test
// variant alone: a use from a test file is seen there only. A want comment
// in a non-test file must hold in both variants, so these tests read each
// variant's diagnostics directly and compare them with a listing, one line
// per diagnostic: where, which rule, the text the fix inserts (- for none),
// and the start of the message.

// sharedTestListing renders the diagnostics of each variant: the non-test
// one first, then the one with the tests.
func sharedTestListing(t *testing.T, pkg string) [][]string {
	t.Helper()
	var w fixesWantless
	results := analysistest.Run(&w, analysistest.TestData(), declscope.Analyzer, pkg)
	var out [][]string
	for _, r := range results {
		// The generated main package of the test binary declares nothing.
		if strings.HasSuffix(r.Pass.Pkg.Path(), ".test") {
			continue
		}
		var lines []string
		for _, d := range r.Diagnostics {
			p := r.Pass.Fset.Position(d.Pos)
			fix := "-"
			if len(d.SuggestedFixes) > 0 {
				var text []string
				for _, e := range d.SuggestedFixes[0].TextEdits {
					text = append(text, strings.TrimSpace(string(e.NewText)))
				}
				fix = strings.Join(text, " ")
				if fix == "" {
					fix = "(delete)"
				}
			}
			lines = append(lines, fmt.Sprintf("%s:%d %s %s | %s", filepath.Base(p.Filename), p.Line, d.Category, fix, d.Message))
		}
		slices.Sort(lines)
		out = append(out, lines)
	}
	return out
}

// sharedTestCheck compares each variant's listing with want. A want line
// matches a diagnostic line that starts with it, so a line may stop before
// the end of the message.
func sharedTestCheck(t *testing.T, pkg string, want ...[]string) {
	t.Helper()
	got := sharedTestListing(t, pkg)
	if len(got) != len(want) {
		for _, g := range got {
			t.Logf("%s:\n\t%s", pkg, strings.Join(g, "\n\t"))
		}
		t.Fatalf("%s: %d variants, want %d", pkg, len(got), len(want))
	}
	for v := range got {
		ok := len(got[v]) == len(want[v])
		for i := 0; ok && i < len(got[v]); i++ {
			ok = strings.HasPrefix(got[v][i], want[v][i])
		}
		if !ok {
			t.Errorf("%s, variant %d:\ngot:\n\t%s\nwant:\n\t%s", pkg, v, strings.Join(got[v], "\n\t"), strings.Join(want[v], "\n\t"))
		}
	}
}

// TestSharedTestCells pins each row of the Uses × scope table, for a
// default-bound, a shared(test) and a shared declaration, and the uses
// between test files.
func TestSharedTestCells(t *testing.T) {
	userPlain := `user.go:10 boundary //declscope:shared | func userPlain is private to namespace "user", but is used from namespace "order"`
	userBoth := `user.go:12 boundary //declscope:shared | func userBoth is private to namespace "user", but is used from namespace "order"`
	openPlain := `user.go:21 boundary - | func userOpenPlain is declared shared(test) by //declscope:shared(test), but is used from namespace "order" outside its tests`
	openBoth := `user.go:24 boundary - | func userOpenBoth is declared shared(test) by //declscope:shared(test), but is used from namespace "order" outside its tests`
	sharedTestCheck(t, "sharedtestcells",
		// Without the tests: no use from a test file is seen, and surplus
		// cannot rule a use out.
		[]string{userPlain, userBoth, openPlain, openBoth},
		[]string{
			// A test file's declaration used from another test file needs
			// shared: a test file cannot state shared(test).
			`order_test.go:12 boundary //declscope:shared | func orderFixture is private to namespace "order", but is used from namespace "helper"`,
			userPlain, userBoth,
			`user.go:14 surplus - | //declscope:shared(test) on userOpenNone: no use from another namespace is visible to declscope`,
			openPlain, openBoth,
			`user.go:26 surplus - | //declscope:shared on userSharedNone: no use from another namespace is visible to declscope`,
			`user.go:29 surplus - | //declscope:shared on userSharedTest: every use from another namespace visible to declscope is in a test file, which //declscope:shared(test) admits`,
			`user.go:8 boundary //declscope:shared(test) | func userTest is private to namespace "user", but is used from namespace "order"`,
		})
}

// TestSharedTestNesting pins a file's, a block's and a type's shared(test),
// a member beneath a type's, and a promoted field of an embedded type.
func TestSharedTestNesting(t *testing.T) {
	note := `card.go:17 boundary %s | field card.note is declared shared(test) by //declscope:shared(test) on card, but is used from namespace "order" outside its tests`
	floor := `card.go:9 boundary %s | const cardFloor is declared shared(test) by //declscope:shared(test), but is used from namespace "order" outside its tests`
	load := `user.go:13 boundary %s | func userLoad is declared shared(test) by the file's //declscope:shared(test), but is used from namespace "order" outside its tests`
	// The variant without the tests defers a member's fix under an
	// enclosing directive to the one that sees every file.
	listed := func(memberFix string) []string {
		return []string{fmt.Sprintf(note, memberFix), fmt.Sprintf(floor, "//declscope:shared"), fmt.Sprintf(load, "//declscope:shared")}
	}
	sharedTestCheck(t, "sharedtestnesting", listed("-"), listed("//declscope:shared"))
}

// TestSharedTestEnclosed pins the boundary fix on a type that takes
// shared(test) from its file: it narrows the fields in the same edit, as it
// does for a type the default left private. A silenced report moves nothing
// off the file's directive, and a method reached only through a conversion
// keeps the directive in use. A directive only a moved declaration needed is
// reported before the fix, naming it.
func TestSharedTestEnclosed(t *testing.T) {
	itemRow := `item.go:8 boundary //declscope:shared | func itemRow is declared shared(test) by the file's //declscope:shared(test), but is used from namespace "order" outside its tests`
	cardRun := `card.go:12 boundary //declscope:shared | func cardRun is declared shared(test) by the file's //declscope:shared(test), but is used from namespace "order" outside its tests`
	id := `user.go:12 boundary - | field user.id is declared shared(test) by the file's //declscope:shared(test), but is used from namespace "order" outside its tests`
	user := `user.go:9 boundary %s | type user is declared shared(test) by the file's //declscope:shared(test), but is used from namespace "order" outside its tests`
	sharedTestCheck(t, "sharedtestenclosed",
		[]string{cardRun, itemRow, id, fmt.Sprintf(user, "-")},
		[]string{
			cardRun,
			"item.go:1 surplus - | the file's //declscope:shared(test): no use from another namespace is visible to declscope, once //declscope:shared is written on itemRow",
			itemRow,
			"shape.go:9 surplus //\n//declscope:private | type shapeSquare takes shared(test) scope from the file's //declscope:shared(test), but no use from another namespace is visible to declscope",
			id,
			fmt.Sprintf(user, "//declscope:shared //declscope:private //declscope:shared(test)"),
		})
}

// TestSharedTestMembers pins member narrowing under a shared and a
// shared(test) type, where each field may need any of the three scopes.
func TestSharedTestMembers(t *testing.T) {
	plain := `user.go:20 boundary %s | field userOpen.plain is declared shared(test) by //declscope:shared(test) on userOpen, but is used from namespace "order" outside its tests`
	both := `user.go:21 boundary %s | field userOpen.both is declared shared(test) by //declscope:shared(test) on userOpen, but is used from namespace "order" outside its tests`
	sharedTestCheck(t, "sharedtestmembers",
		[]string{fmt.Sprintf(plain, "-"), fmt.Sprintf(both, "-")},
		[]string{
			`user.go:10 surplus //declscope:private | field userWide.none takes shared scope from //declscope:shared on userWide, but no use from another namespace is visible to declscope`,
			`user.go:11 surplus //declscope:shared(test) | field userWide.tests takes shared scope from //declscope:shared on userWide, but every use from another namespace visible to declscope is in a test file, which //declscope:shared(test) admits`,
			`user.go:18 surplus //declscope:private | field userOpen.none takes shared(test) scope from //declscope:shared(test) on userOpen, but no use from another namespace is visible to declscope`,
			fmt.Sprintf(plain, "//declscope:shared"),
			fmt.Sprintf(both, "//declscope:shared"),
		})
}

// TestSharedTestConversion pins that an interface conversion counts from the
// file where it is written: a test file's leaves shared(test) enough.
func TestSharedTestConversion(t *testing.T) {
	sharedTestCheck(t, "sharedtestconversion", []string{}, []string{
		`user.go:6 surplus - | //declscope:shared on probe: every use from another namespace visible to declscope is in a test file, which //declscope:shared(test) admits`,
		`user.go:9 surplus - | //declscope:shared on probe.value: every use from another namespace visible to declscope is in a test file, which //declscope:shared(test) admits`,
	})
}

// TestSharedTestVariant pins what the non-test variant does with
// shared(test): it reads it as private for boundary, and defers surplus.
func TestSharedTestVariant(t *testing.T) {
	probe := `user.go:14 boundary - | func userProbe is declared shared(test) by //declscope:shared(test), but is used from namespace "order" outside its tests`
	sharedTestCheck(t, "sharedtestvariant", []string{probe}, []string{
		probe,
		`user.go:6 boundary //declscope:shared(test) | func userFixture is private to namespace "user", but is used from namespace "order"`,
	})
}

// TestSharedTestMalformed pins every malformed spelling and placement. Each
// report is the directive rule's, in both variants or in the test variant
// alone for a test file, so want comments hold.
func TestSharedTestMalformed(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), declscope.Analyzer, "sharedtestmalformed")
}

// TestSharedTestFixChoosesShared pins the two cases where a test-only use
// still gets //declscope:shared: a build-excluded non-test file names the
// declaration, and an exported field the type's directive would reach is
// read outside the tests.
func TestSharedTestFixChoosesShared(t *testing.T) {
	sharedTestCheck(t, "sharedtestexcluded", []string{}, []string{
		`user.go:7 boundary //declscope:shared | func userFixture is private to namespace "user", but is used from namespace "order"`,
	})
	sharedTestCheck(t, "sharedtestexportedmember", []string{}, []string{
		`user.go:7 boundary //declscope:shared | type userBox is private to namespace "user", but is used from namespace "order"`,
	})
}

// TestSharedTestReachFromTests pins two reaches without a crossing that
// count from the test file they are written in: an instantiation whose type
// argument satisfies the constraint, and an unkeyed literal through a type
// parameter whose type set holds the struct.
func TestSharedTestReachFromTests(t *testing.T) {
	sharedTestCheck(t, "sharedtestinstances", []string{}, []string{
		`user.go:10 surplus - | //declscope:shared on userProbe.value: every use from another namespace visible to declscope is in a test file, which //declscope:shared(test) admits`,
		`user.go:7 surplus - | //declscope:shared on userProbe: every use from another namespace visible to declscope is in a test file, which //declscope:shared(test) admits`,
	})
	sharedTestCheck(t, "sharedtesttypeset", []string{}, []string{
		`user.go:6 surplus - | //declscope:shared on userRow, userRow.count: every use from another namespace visible to declscope is in a test file, which //declscope:shared(test) admits`,
	})
}

// TestSharedTestMovedMembers pins what a member's boundary fix under an
// enclosing shared(test) moves: strict judges the type without the member,
// and unused strict deletes the type's redundant directive in the same run.
func TestSharedTestMovedMembers(t *testing.T) {
	right := `user.go:10 boundary %s | field userPair.right is declared shared(test) by the file's //declscope:shared(test), but is used from namespace "order" outside its tests`
	sharedTestCheck(t, "sharedtestmemberleaving",
		[]string{fmt.Sprintf(right, "-")},
		[]string{
			fmt.Sprintf(right, "//declscope:shared"),
			"user.go:8 surplus //\n//declscope:private | type userPair takes shared(test) scope from the file's //declscope:shared(test), but no use from another namespace is visible to declscope",
		})
	card := `user.go:10 unused %s | unused //declscope:shared(test) on userCard: it already has shared(test) scope`
	note := `user.go:13 boundary %s | field userCard.note is declared shared(test) by //declscope:shared(test) on userCard, but is used from namespace "order" outside its tests`
	sharedTestCheck(t, "sharedtestrestated",
		[]string{fmt.Sprintf(card, "-"), fmt.Sprintf(note, "-")},
		[]string{fmt.Sprintf(card, "(delete)"), fmt.Sprintf(note, "//declscope:shared")})
}

// TestSharedTestMalformedFile pins a malformed spelling before the package
// clause of a non-test file.
func TestSharedTestMalformedFile(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), declscope.Analyzer, "sharedtestmalformedfile")
}
