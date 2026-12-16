package internal

import (
	"fmt"
	"slices"
	"testing"

	"github.com/mpyw/declscope/internal/rule"
)

// TestIgnoreUnusedOrderIndependent pins that judging unused ignores does not
// depend on the order ignores appear in a comment group or at file level:
// answers are settled before reporting, a bare declaration-level ignore never
// answers its sibling, a sibling naming unused does, and a file-level ignore
// covering unused answers any other ignore in the file.
func TestIgnoreUnusedOrderIndependent(t *testing.T) {
	t.Run("declaration siblings both orders", func(t *testing.T) {
		dir := t.TempDir()
		run := func(first, second string, crossed bool) ([]int, map[string]int) {
			var src fixtureSource
			src.add("package p")
			src.add("")
			src.mark("a", first)
			src.mark("b", second)
			src.add("func load() int { return 1 }")
			files := map[string]string{"user.go": src.text()}
			variant := []string{"user.go"}
			if crossed {
				files["order.go"] = "package p\n\nvar _ = load()\n"
				variant = append(variant, "order.go")
			}
			opts := DefaultOptions()
			opts.Unused = rule.UnusedModeLoose
			return fixtureAnalyze(t, dir, files, variant, opts).lines(string(rule.Unused)), src.marks
		}

		// unused + other (neither silences anything): both settle each other in either order.
		if got, _ := run("//declscope:ignore unused", "//declscope:ignore boundary", false); len(got) != 0 {
			t.Errorf("unused before boundary: got unused lines %v, want none", got)
		}
		if got, _ := run("//declscope:ignore boundary", "//declscope:ignore unused", false); len(got) != 0 {
			t.Errorf("boundary before unused: got unused lines %v, want none", got)
		}

		// bare + other (neither silences anything): bare does NOT answer sibling; both reported in either order.
		if got, marks := run("//declscope:ignore", "//declscope:ignore boundary", false); !slices.Equal(got, []int{marks["a"], marks["b"]}) {
			t.Errorf("bare before boundary: got unused lines %v, want [%d %d]", got, marks["a"], marks["b"])
		}
		if got, marks := run("//declscope:ignore boundary", "//declscope:ignore", false); !slices.Equal(got, []int{marks["a"], marks["b"]}) {
			t.Errorf("boundary before bare: got unused lines %v, want [%d %d]", got, marks["a"], marks["b"])
		}

		// unused + already-used boundary sibling: boundary silenced the crossing, so ONLY unused is reported in either order.
		if got, marks := run("//declscope:ignore unused", "//declscope:ignore boundary", true); !slices.Equal(got, []int{marks["a"]}) {
			t.Errorf("unused before used boundary: got unused lines %v, want [%d] (the unused ignore)", got, marks["a"])
		}
		if got, marks := run("//declscope:ignore boundary", "//declscope:ignore unused", true); !slices.Equal(got, []int{marks["b"]}) {
			t.Errorf("used boundary before unused: got unused lines %v, want [%d] (the unused ignore)", got, marks["b"])
		}
	})

	t.Run("file-level and declaration-level ignores in both orders", func(t *testing.T) {
		dir := t.TempDir()
		run := func(fileFirst, fileSecond string) []int {
			var src fixtureSource
			src.add(fileFirst)
			src.add(fileSecond)
			src.add("")
			src.add("package p")
			src.add("")
			src.add("//declscope:ignore boundary")
			src.add("func load() int { return 1 }")
			opts := DefaultOptions()
			opts.Unused = rule.UnusedModeLoose
			return fixtureAnalyze(t, dir, map[string]string{"user.go": src.text()}, []string{"user.go"}, opts).lines(string(rule.Unused))
		}
		// File-level bare answers both the file-level boundary ignore and the
		// declaration-level boundary ignore, in either file-level order.
		if got := run("//declscope:ignore", "//declscope:ignore boundary"); len(got) != 0 {
			t.Errorf("bare before boundary at file level: got unused lines %v, want none", got)
		}
		if got := run("//declscope:ignore boundary", "//declscope:ignore"); len(got) != 0 {
			t.Errorf("boundary before bare at file level: got unused lines %v, want none", got)
		}
	})
}

// TestIgnoreUnseenTwoTags pins unused-ignore verdicts across all four build
// configurations of two independent build-constrained files (one.go and two.go):
// an ignore needed in any configuration must not be reported unused in any
// other, while a qualify ignore is never kept by an unseen file.
func TestIgnoreUnseenTwoTags(t *testing.T) {
	var decl fixtureSource
	decl.add("package p")
	decl.add("")
	// Crossed by name only in one.go.
	decl.mark("byName", "//declscope:ignore boundary")
	decl.add("func declByName() int { return 1 }")
	decl.add("")
	// Crossed by unkeyed literal through container type only in two.go.
	decl.add("type declItem struct {")
	decl.mark("byContainer", "\t//declscope:ignore boundary")
	decl.add("\tx int")
	decl.add("\ty int")
	decl.add("}")
	decl.add("type declItems []declItem")
	decl.add("")
	// Surplus ignore: kept whenever any excluded file stands surplus down;
	// needed when both files are read and nothing crosses.
	decl.add("//declscope:shared")
	decl.mark("surplus", "//declscope:ignore surplus")
	decl.add("func declShared() int { return 2 }")
	decl.add("")
	// Qualify ignore on a name that already carries its namespace: always unused,
	// even when one.go / two.go are excluded.
	decl.mark("qualify", "//declscope:ignore qualify")
	decl.add("func declCarried() int { return 3 }")

	files := map[string]string{
		"decl.go": decl.text(),
		"one.go":  "//go:build one\n\npackage p\n\nvar _ = declByName()\n",
		"two.go":  "//go:build two\n\npackage p\n\nvar _ = declItems{{1, 2}}\n",
	}
	dir := t.TempDir()
	opts := DefaultOptions()
	opts.Qualify = rule.QualifyModeAlways

	for _, readsOne := range []bool{false, true} {
		for _, readsTwo := range []bool{false, true} {
			name := fmt.Sprintf("one=%v/two=%v", readsOne, readsTwo)
			t.Run(name, func(t *testing.T) {
				variant := []string{"decl.go"}
				if readsOne {
					variant = append(variant, "one.go")
				}
				if readsTwo {
					variant = append(variant, "two.go")
				}
				diags := fixtureAnalyze(t, dir, files, variant, opts)
				got := diags.lines(string(rule.Unused))
				want := []int{decl.marks["qualify"]}
				if !slices.Equal(got, want) {
					t.Errorf("unused lines = %v, want %v (only qualify ignore)", got, want)
				}
			})
		}
	}
}
