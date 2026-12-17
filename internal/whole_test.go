// The tests here run the whole analyzer, Run as a driver calls it, over the
// packages whole_gen_test.go writes, once per variant of each package:
//
//   - TestWholeNamespaceCounts: collect.go's namespace counts match an
//     independent computation from the generator, and namespacesWithTests is
//     never smaller than namespaces. Deterministic cases pin empty files,
//     import-only files, and test-only namespaces directly.
//   - TestWholeFixSettles: -fix, applied as the driver merges every variant's
//     fixes, leaves the package compiling, the second run nothing to fix, no
//     unsettled default crossing off a type, no rule reporting more, no new
//     surviving report when no rename ran, and no declaration receiving both
//     the boundary fix and a surplus report. Deterministic multi-rule cases
//     (#89, #381, #410, #421, #456) always run first.
//   - TestWholeRelations: metamorphic invariants over package changes (adding
//     a test file, renaming a file into its own namespace, adding a
//     same-namespace use, and stating shared or private on an unstated
//     declaration).
//   - TestWholeGeneratorCoverage: pins the generator's shape, fix, and
//     relation coverage floors over a deterministic 400-seed corpus so floors
//     run reliably locally and in CI without flakiness under rapid's random
//     seeds.

package internal

import (
	"fmt"
	"go/ast"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"pgregory.net/rapid"

	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// wholeKey is a report as the relations compare it: where, and which rule.
// The wording is left out, since it names the rename another fix may claim.
type wholeKey struct {
	file     string
	line     int
	category string
}

type wholeEdit struct {
	file       string
	start, end int
	text       string
}

// wholeDiag is one diagnostic, with the edits of its first fix, the one the
// driver applies.
type wholeDiag struct {
	wholeKey
	message string
	edits   []wholeEdit
}

// wholeVariants lists the files of each variant of the package a driver
// analyzes: the package, and the package with its tests when it has any.
func wholeVariants(files map[string]string) [][]string {
	names := slices.Sorted(maps.Keys(files))
	plain := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return strings.HasSuffix(n, "_test.go") })
	if len(plain) == len(names) {
		return [][]string{plain}
	}
	return [][]string{plain, names}
}

// wholeRun runs the analyzer over one variant and returns what it reports.
func wholeRun(t rapid.TB, dir string, files map[string]string, variant []string, opts Options) []wholeDiag {
	t.Helper()
	pass := fixturePass(t, dir, files, variant)
	var out []wholeDiag
	pass.Report = func(d analysis.Diagnostic) {
		p := pass.Fset.PositionFor(d.Pos, false)
		w := wholeDiag{wholeKey: wholeKey{filepath.Base(p.Filename), p.Line, d.Category}, message: d.Message}
		if len(d.SuggestedFixes) > 0 {
			for _, e := range d.SuggestedFixes[0].TextEdits {
				start := pass.Fset.PositionFor(e.Pos, false)
				end := start
				if e.End.IsValid() {
					end = pass.Fset.PositionFor(e.End, false)
				}
				w.edits = append(w.edits, wholeEdit{filepath.Base(start.Filename), start.Offset, end.Offset, string(e.NewText)})
			}
		}
		out = append(out, w)
	}
	if _, err := Run(pass, opts); err != nil {
		t.Fatal(err)
	}
	return out
}

// wholeKeys returns the reports of the categories given, or of all with none.
func wholeKeys(diags []wholeDiag, categories ...rule.Rule) map[wholeKey]bool {
	out := map[wholeKey]bool{}
	for _, d := range diags {
		if len(categories) == 0 || slices.Contains(categories, rule.Rule(d.category)) {
			out[d.wholeKey] = true
		}
	}
	return out
}

// wholeCheck type-checks the files of a variant. The files import unsafe
// alone, which the default importer serves without export data.
func wholeCheck(files map[string]string, variant []string) error {
	fset := token.NewFileSet()
	var parsed []*ast.File
	for _, name := range variant {
		f, err := parser.ParseFile(fset, name, files[name], parser.ParseComments)
		if err != nil {
			return err
		}
		parsed = append(parsed, f)
	}
	_, err := (&types.Config{Importer: importer.Default()}).Check("example.com/p", fset, parsed, nil)
	return err
}

// counts is the second computation of collect.go's namespace counts: the
// namespaces that the files of the variant declaring something are in,
// without and with the test files.
func (p *wholePackage) counts(variant []string) (nonTest, withTests int) {
	seen, seenWithTests := map[*wholeNamespace]bool{}, map[*wholeNamespace]bool{}
	for _, f := range p.files {
		if f.generated || !f.declares() || !slices.Contains(variant, f.name) {
			continue
		}
		seenWithTests[f.ns] = true
		if !f.test {
			seen[f.ns] = true
		}
	}
	return len(seen), len(seenWithTests)
}

func (d *wholeDecl) isForeignMethod() bool {
	return d.kind == wholeMethod && d.owner.file.ns != d.file.ns
}

// wholeTally counts what the generated packages hold, so that a floor can
// fail a generator that stopped writing a shape.
type wholeTally map[string]int

func (w wholeTally) floor(t *testing.T, floors map[string]int) {
	t.Helper()
	for _, k := range slices.Sorted(maps.Keys(floors)) {
		if w[k] < floors[k] {
			t.Errorf("%s: %d, below the floor of %d", k, w[k], floors[k])
		}
	}
	t.Logf("tally: %v", map[string]int(w))
}

func wholeKeyList(m map[wholeKey]bool) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(fmt.Sprintf("%s:%d", k.file, k.line)) {
				return
			}
		}
	}
}

func wholeDump(files map[string]string) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(&b, "--- %s\n%s", name, files[name])
	}
	return b.String()
}

// shapes counts the shapes of one package.
func (w wholeTally) shapes(p *wholePackage) {
	has := func(shape string, f func(*wholeFile) bool) {
		if slices.ContainsFunc(p.files, f) {
			w["packages with "+shape]++
		}
	}
	has("a file that declares nothing", func(f *wholeFile) bool { return !f.declares() })
	has("a file that holds only an import", func(f *wholeFile) bool { return f.imports && len(f.decls)+len(f.tail)+len(f.conversions) == 0 })
	has("a namespace only test files declare", func(f *wholeFile) bool {
		return f.test && f.declares() && !slices.ContainsFunc(p.files, func(g *wholeFile) bool {
			return !g.test && !g.generated && g.ns == f.ns && g.declares()
		})
	})
	has("the core and its test file", func(f *wholeFile) bool { return f.ns.core && f.test })
	has("a generated file", func(f *wholeFile) bool { return f.generated })
	has("a file in a stated namespace", func(f *wholeFile) bool { return f.named })
	has("a file-level scope directive", func(f *wholeFile) bool { return f.scope != "" })
	has("a namespace no name can start with", func(f *wholeFile) bool { return f.ns == whole2fa })
	has("a foreign method", func(f *wholeFile) bool {
		return slices.ContainsFunc(f.decls, (*wholeDecl).isForeignMethod)
	})
	has("a shared(test) directive", func(f *wholeFile) bool {
		return f.scope == "shared(test)" || slices.ContainsFunc(f.decls, func(d *wholeDecl) bool {
			return d.slot == "shared(test)" || slices.ContainsFunc(d.fields, func(m *wholeDecl) bool { return m.slot == "shared(test)" })
		})
	})
	has("a file-level shared(test)", func(f *wholeFile) bool { return f.scope == "shared(test)" })
	has("an interface conversion in a test file", func(f *wholeFile) bool { return len(f.conversions) > 0 })
	has("a test file in a stated namespace", func(f *wholeFile) bool { return f.test && f.named })
}

func TestWholeNamespaceCounts(t *testing.T) {
	// Deterministic witnesses for collect.go's namespace counting: empty files
	// are ignored, import-only files count, and test-only namespaces appear
	// only in namespacesWithTests.
	detCases := []struct {
		name          string
		files         map[string]string
		variant       []string
		wantNonTest   int
		wantWithTests int
	}{
		{
			name: "empty file not counted",
			files: map[string]string{
				"user.go":  "package p\n\nfunc load() {}\n",
				"order.go": "package p\n",
			},
			variant:       []string{"user.go", "order.go"},
			wantNonTest:   1,
			wantWithTests: 1,
		},
		{
			name: "import-only file counted",
			files: map[string]string{
				"user.go":  "package p\n\nfunc load() {}\n",
				"order.go": "package p\n\nimport _ \"unsafe\"\n",
			},
			variant:       []string{"user.go", "order.go"},
			wantNonTest:   2,
			wantWithTests: 2,
		},
		{
			name: "test-only namespace excluded from non-test count",
			files: map[string]string{
				"user.go":        "package p\n\nfunc load() {}\n",
				"helper_test.go": "package p\n\nfunc helper() {}\n",
			},
			variant:       []string{"user.go", "helper_test.go"},
			wantNonTest:   1,
			wantWithTests: 2,
		},
	}
	for _, tc := range detCases {
		t.Run(tc.name, func(t *testing.T) {
			c := build(fixturePass(t, t.TempDir(), tc.files, tc.variant), DefaultOptions())
			if c.namespaces != tc.wantNonTest || c.namespacesWithTests != tc.wantWithTests {
				t.Errorf("collect counts (%d, %d), want (%d, %d)",
					c.namespaces, c.namespacesWithTests, tc.wantNonTest, tc.wantWithTests)
			}
		})
	}

	dir := t.TempDir()
	pkgGen := wholePackageGen()
	rapid.Check(t, func(rt *rapid.T) {
		p := pkgGen.Draw(rt, "pkg")
		files := p.render()
		for _, variant := range wholeVariants(files) {
			nonTest, withTests := p.counts(variant)
			c := build(fixturePass(rt, dir, files, variant), p.opts)
			if c.namespaces != nonTest || c.namespacesWithTests != withTests {
				rt.Errorf("variant %v: collect counts %d and %d namespaces, the generator %d and %d\n%s",
					variant, c.namespaces, c.namespacesWithTests, nonTest, withTests, wholeDump(files))
			}
			if c.namespacesWithTests < c.namespaces {
				rt.Errorf("variant %v: %d namespaces with the test files, fewer than %d without\n%s",
					variant, c.namespacesWithTests, c.namespaces, wholeDump(files))
			}
		}
	})
}

// wholeApply applies the first fix of every diagnostic of every variant, as
// the driver does: an edit identical to one already taken is taken once, and
// a fix with an edit that overlaps another is dropped whole.
func wholeApply(files map[string]string, diags []wholeDiag) (map[string]string, map[string]int, []string, error) {
	taken := map[string][]wholeEdit{}
	applied := map[string]int{}
	var dropped []string
	overlaps := func(a, b wholeEdit) bool {
		if a.start == a.end && b.start == b.end {
			return a.start == b.start
		}
		return a.start < b.end && b.start < a.end ||
			a.start == a.end && b.start < a.start && a.start < b.end ||
			b.start == b.end && a.start < b.start && b.start < a.end
	}
next:
	for _, d := range diags {
		if len(d.edits) == 0 {
			continue
		}
		var fresh []wholeEdit
		for _, e := range d.edits {
			if slices.Contains(taken[e.file], e) || slices.Contains(fresh, e) {
				continue
			}
			for _, o := range append(slices.Clone(taken[e.file]), fresh...) {
				if o.file == e.file && overlaps(o, e) {
					dropped = append(dropped, fmt.Sprintf("%s:%d %s: %s", d.file, d.line, d.category, d.message))
					continue next
				}
			}
			fresh = append(fresh, e)
		}
		for _, e := range fresh {
			taken[e.file] = append(taken[e.file], e)
		}
		applied[d.category]++
	}
	out := maps.Clone(files)
	for name, edits := range taken {
		slices.SortFunc(edits, func(a, b wholeEdit) int {
			if a.start != b.start {
				return a.start - b.start
			}
			return a.end - b.end
		})
		src, last := files[name], 0
		var b strings.Builder
		for _, e := range edits {
			b.WriteString(src[last:e.start])
			b.WriteString(e.text)
			last = e.end
		}
		b.WriteString(src[last:])
		formatted, err := format.Source([]byte(b.String()))
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s after -fix: %v\n%s", name, err, b.String())
		}
		out[name] = string(formatted)
	}
	return out, applied, dropped, nil
}

// wholeNormalizeMessage substitutes renamed package identifiers in a diagnostic
// message at whole-identifier boundaries so a surviving diagnostic on a renamed
// declaration still matches its pre-fix counterpart.
func wholeNormalizeMessage(msg string, renames map[string]string) string {
	if len(renames) == 0 {
		return msg
	}
	isIdent := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
	}
	var b strings.Builder
	for i := 0; i < len(msg); {
		if isIdent(msg[i]) && (msg[i] < '0' || msg[i] > '9') {
			j := i + 1
			for j < len(msg) && isIdent(msg[j]) {
				j++
			}
			tok := msg[i:j]
			if repl, ok := renames[tok]; ok {
				b.WriteString(repl)
			} else {
				b.WriteString(tok)
			}
			i = j
			continue
		}
		b.WriteByte(msg[i])
		i++
	}
	return b.String()
}

// wholeVerifyFixSettles checks one package (label, files, opts) through -fix
// and a second analyzer run across every variant. It returns the initial
// diagnostics per variant and the files after -fix so deterministic cases can
// also assert exact fixes and resulting directives.
func wholeVerifyFixSettles(t rapid.TB, dir, label string, files map[string]string, opts Options, tally wholeTally) ([][]wholeDiag, map[string]string) {
	t.Helper()
	variants := wholeVariants(files)
	beforeByVariant := make([][]wholeDiag, len(variants))
	var before []wholeDiag
	for vi, variant := range variants {
		diags := wholeRun(t, dir, files, variant, opts)
		// No declaration receives both the boundary fix and a surplus report.
		fixed := map[wholeKey]bool{}
		for _, d := range diags {
			if d.category == string(rule.Boundary) && len(d.edits) > 0 {
				fixed[wholeKey{d.file, d.line, string(rule.Surplus)}] = true
			}
		}
		for _, d := range diags {
			if fixed[d.wholeKey] {
				t.Errorf("%s, variant %v: %s:%d gets the boundary fix and a surplus report: %s\n%s",
					label, variant, d.file, d.line, d.message, wholeDump(files))
			}
		}
		beforeByVariant[vi] = diags
		before = append(before, diags...)
	}
	after, applied, dropped, err := wholeApply(files, before)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return beforeByVariant, nil
	}
	for _, d := range dropped {
		t.Errorf("%s: the fix of %s overlaps another fix\n%s", label, d, wholeDump(files))
	}
	if tally != nil {
		for category, n := range applied {
			tally["fixes applied, "+category] += n
		}
		if len(applied) > 0 {
			tally["packages -fix changes"]++
		}
	}
	renames := map[string]string{}
	for _, d := range before {
		if d.category == string(rule.Qualify) && len(d.edits) > 0 {
			e := d.edits[0]
			if src, ok := files[e.file]; ok && e.start < e.end && e.end <= len(src) {
				renames[src[e.start:e.end]] = e.text
			}
		}
	}
	afterVariants := wholeVariants(after)
	rerunByVariant := make([][]wholeDiag, len(afterVariants))
	var rerun []wholeDiag
	for vi, variant := range afterVariants {
		if err := wholeCheck(after, variant); err != nil {
			t.Errorf("%s, variant %v: does not compile after -fix: %v\n%s\nafter:\n%s",
				label, variant, err, wholeDump(files), wholeDump(after))
			return beforeByVariant, after
		}
		diags := wholeRun(t, dir, after, variant, opts)
		rerunByVariant[vi] = diags
		rerun = append(rerun, diags...)
	}
	// The second run must offer no fix.
	for _, d := range rerun {
		if len(d.edits) > 0 {
			t.Errorf("%s: the second run still offers a fix at %s:%d %s: %s\nbefore:\n%s\nafter:\n%s",
				label, d.file, d.line, d.category, d.message, wholeDump(files), wholeDump(after))
		}
	}
	// No default-scoped crossing off a type remains unsettled.
	for _, d := range rerun {
		if d.category == string(rule.Boundary) && strings.Contains(d.message, " is private to ") && !strings.HasPrefix(d.message, "type ") {
			t.Errorf("%s: -fix left %s:%d unsettled: %s\nbefore:\n%s\nafter:\n%s",
				label, d.file, d.line, d.message, wholeDump(files), wholeDump(after))
		}
	}
	// No rule may report more after -fix.
	count := func(diags []wholeDiag) map[string]int {
		out := map[string]int{}
		for k := range wholeKeys(diags) {
			out[k.category]++
		}
		return out
	}
	was, is := count(before), count(rerun)
	for category, n := range is {
		if n > was[category] {
			t.Errorf("%s: -fix took %s from %d reports to %d\nbefore:\n%s\nafter:\n%s",
				label, category, was[category], n, wholeDump(files), wholeDump(after))
		}
	}
	// Every surviving diagnostic in each variant must match a distinct pre-fix
	// diagnostic in that same variant (exact message, or after applying the
	// package's qualify renames). This stays active even when qualify renames
	// ran and preserves multiplicity when a file or line carries several
	// diagnostics of the same rule.
	for vi := range min(len(beforeByVariant), len(rerunByVariant)) {
		used := make([]bool, len(beforeByVariant[vi]))
		for _, d := range rerunByVariant[vi] {
			matched := false
			for j, b := range beforeByVariant[vi] {
				if used[j] || b.file != d.file || b.category != d.category {
					continue
				}
				// A surplus report that counted a boundary fix of the run
				// as applied names it, and reads without it once applied.
				pre, _, _ := strings.Cut(b.message, ", once //declscope:shared is written on ")
				if b.message == d.message || pre == d.message || wholeNormalizeMessage(b.message, renames) == d.message {
					used[j] = true
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("%s, variant %v: -fix created a new report %s:%d %s: %s\nbefore:\n%s\nafter:\n%s",
					label, afterVariants[vi], d.file, d.line, d.category, d.message, wholeDump(files), wholeDump(after))
			}
		}
	}
	return beforeByVariant, after
}

func TestWholeFixSettles(t *testing.T) {
	// Deterministic multi-rule and multi-variant convergence regressions
	// (#89, #381, #410, #421, #456, plus ignored-outer and duplicate/conflicting
	// scope directives) always run, including under -short. Each asserts both
	// post-fix convergence and the exact initial fix / resulting directives.
	strictOpts := DefaultOptions()
	strictOpts.Surplus = rule.SurplusModeStrict
	strictOpts.Unused = rule.UnusedModeStrict
	detTally := wholeTally{}

	findDiag := func(diags []wholeDiag, file, cat, substr string) (found, fixed bool) {
		for _, d := range diags {
			if d.file == file && d.category == cat && strings.Contains(d.message, substr) {
				return true, len(d.edits) > 0
			}
		}
		return false, false
	}

	t.Run("#89 type boundary fix subsumes member boundary fix", func(t *testing.T) {
		files := map[string]string{
			"user.go":  "package p\n\ntype widget struct {\n\tcount int\n\tunused int\n}\n",
			"order.go": "package p\n\nvar _ = widget{}.count\n",
		}
		before, after := wholeVerifyFixSettles(t, t.TempDir(), "#89", files, strictOpts, detTally)
		if found, fixed := findDiag(before[0], "user.go", string(rule.Boundary), "type widget"); !found || !fixed {
			t.Errorf("widget boundary: found=%v fixed=%v, want true/true", found, fixed)
		}
		if found, fixed := findDiag(before[0], "user.go", string(rule.Boundary), "widget.count"); !found || fixed {
			t.Errorf("widget.count boundary: found=%v fixed=%v, want true/false (subsumed)", found, fixed)
		}
		got := after["user.go"]
		if !strings.Contains(got, "//declscope:shared\ntype widget") {
			t.Errorf("expected //declscope:shared on widget:\n%s", got)
		}
		if !strings.Contains(got, "//declscope:private\n\tunused int") {
			t.Errorf("expected //declscope:private narrowing on widget.unused:\n%s", got)
		}
		if strings.Contains(got, "//declscope:shared\n\tcount") {
			t.Errorf("widget.count must not receive its own //declscope:shared:\n%s", got)
		}
	})

	t.Run("#381 type boundary fix withheld over member own shared", func(t *testing.T) {
		files := map[string]string{
			"user.go":  "package p\n\ntype widget struct {\n\t//declscope:shared\n\tcount int\n\tother int\n}\n",
			"order.go": "package p\n\nvar _ = widget{}.other\n",
		}
		before, after := wholeVerifyFixSettles(t, t.TempDir(), "#381", files, strictOpts, detTally)
		if found, fixed := findDiag(before[0], "user.go", string(rule.Boundary), "type widget"); !found || fixed {
			t.Errorf("widget boundary: found=%v fixed=%v, want true/false (withheld over count's own shared)", found, fixed)
		}
		if found, fixed := findDiag(before[0], "user.go", string(rule.Boundary), "widget.other"); !found || !fixed {
			t.Errorf("widget.other boundary: found=%v fixed=%v, want true/true", found, fixed)
		}
		got := after["user.go"]
		if strings.Contains(got, "//declscope:shared\ntype widget") {
			t.Errorf("widget must not be widened:\n%s", got)
		}
		if !strings.Contains(got, "//declscope:shared\n\tother int") {
			t.Errorf("widget.other must receive //declscope:shared:\n%s", got)
		}
	})

	t.Run("#410 surplus strict type narrowing withheld over member own private", func(t *testing.T) {
		files := map[string]string{
			"user.go":  "//declscope:shared\n\npackage p\n\nfunc alive() int { return 1 }\n\nfunc quiet() int { return 2 }\n\ntype box struct {\n\t//declscope:private\n\tsecret int\n\tfield  int\n}\n",
			"order.go": "package p\n\nvar _ = alive()\n",
		}
		before, after := wholeVerifyFixSettles(t, t.TempDir(), "#410", files, strictOpts, detTally)
		if found, fixed := findDiag(before[0], "user.go", string(rule.Surplus), "type box"); !found || fixed {
			t.Errorf("box surplus: found=%v fixed=%v, want true/false (withheld over secret's own private)", found, fixed)
		}
		if found, fixed := findDiag(before[0], "user.go", string(rule.Surplus), "func quiet"); !found || !fixed {
			t.Errorf("quiet surplus: found=%v fixed=%v, want true/true", found, fixed)
		}
		got := after["user.go"]
		if strings.Contains(got, "//declscope:private\ntype box") {
			t.Errorf("box must not be narrowed:\n%s", got)
		}
		if !strings.Contains(got, "//declscope:private\nfunc quiet()") {
			t.Errorf("quiet must be narrowed with //declscope:private:\n%s", got)
		}
	})

	t.Run("#421 partial pass defers member boundary fix when test variant widens type", func(t *testing.T) {
		files := map[string]string{
			"user.go":       "package p\n\ntype widget struct {\n\tcount int\n}\n\nfunc MakeWidget() widget { return widget{} }\n",
			"order.go":      "package p\n\nvar _ = MakeWidget().count\n",
			"order_test.go": "package p\n\nvar _ widget\n",
		}
		before, after := wholeVerifyFixSettles(t, t.TempDir(), "#421", files, strictOpts, detTally)
		if len(before) != 2 {
			t.Fatalf("expected 2 variants (ordinary + test), got %d", len(before))
		}
		// Ordinary variant sees only count crossing and defers its fix.
		if found, fixed := findDiag(before[0], "user.go", string(rule.Boundary), "widget.count"); !found || fixed {
			t.Errorf("ordinary variant widget.count: found=%v fixed=%v, want true/false (deferred)", found, fixed)
		}
		// Test variant sees widget crossing from a test file alone, opens it
		// to the tests (#471), and so cannot subsume count, which a non-test
		// file reads: count gets its own //declscope:shared.
		if found, fixed := findDiag(before[1], "user.go", string(rule.Boundary), "type widget"); !found || !fixed {
			t.Errorf("test variant widget: found=%v fixed=%v, want true/true", found, fixed)
		}
		if found, fixed := findDiag(before[1], "user.go", string(rule.Boundary), "widget.count"); !found || !fixed {
			t.Errorf("test variant widget.count: found=%v fixed=%v, want true/true (shared(test) on the type does not cover it)", found, fixed)
		}
		got := after["user.go"]
		if !strings.Contains(got, "//declscope:shared(test)\ntype widget") {
			t.Errorf("expected //declscope:shared(test) on widget:\n%s", got)
		}
		if !strings.Contains(got, "//declscope:shared\n\tcount") {
			t.Errorf("widget.count must receive //declscope:shared:\n%s", got)
		}
	})

	t.Run("#456 field restated shared deleted in same run as type widening", func(t *testing.T) {
		files := map[string]string{
			"user.go":  "package p\n\ntype pair struct {\n\t//declscope:shared\n\tLabel int\n\t//declscope:private\n\thidden int\n}\n",
			"order.go": "package p\n\nvar _ pair\n",
		}
		before, after := wholeVerifyFixSettles(t, t.TempDir(), "#456", files, strictOpts, detTally)
		if found, fixed := findDiag(before[0], "user.go", string(rule.Boundary), "type pair"); !found || !fixed {
			t.Errorf("pair boundary: found=%v fixed=%v, want true/true", found, fixed)
		}
		if found, fixed := findDiag(before[0], "user.go", string(rule.Unused), "Label"); !found || !fixed {
			t.Errorf("Label unused shared: found=%v fixed=%v, want true/true", found, fixed)
		}
		got := after["user.go"]
		if !strings.Contains(got, "//declscope:shared\ntype pair") {
			t.Errorf("expected //declscope:shared on pair:\n%s", got)
		}
		if strings.Contains(got, "//declscope:shared\n\tLabel") {
			t.Errorf("Label's redundant //declscope:shared must be deleted in same run:\n%s", got)
		}
		if !strings.Contains(got, "//declscope:private\n\thidden int") {
			t.Errorf("hidden's //declscope:private must stay:\n%s", got)
		}
	})

	t.Run("ignored outer shared withholds inner shared deletion even alongside qualify rename", func(t *testing.T) {
		opts := strictOpts
		opts.Unexported = scope.Shared
		opts.Qualify = rule.QualifyModeAlways
		opts.NamingFix = true
		files := map[string]string{
			"user.go":  "package p\n\nfunc helper() {}\n\n//declscope:shared\n//declscope:ignore unused\ntype userBox struct {\n\t//declscope:shared\n\tx int\n}\n",
			"order.go": "package p\n",
		}
		before, after := wholeVerifyFixSettles(t, t.TempDir(), "ignored-outer-shared", files, opts, detTally)
		if found, fixed := findDiag(before[0], "user.go", string(rule.Unused), "userBox.x"); !found || fixed {
			t.Errorf("userBox.x unused: found=%v fixed=%v, want true/false (outer shared survives via ignore unused)", found, fixed)
		}
		if found, fixed := findDiag(before[0], "user.go", string(rule.Qualify), "helper"); !found || !fixed {
			t.Errorf("helper qualify: found=%v fixed=%v, want true/true", found, fixed)
		}
		got := after["user.go"]
		if !strings.Contains(got, "func userHelper()") {
			t.Errorf("expected helper renamed to userHelper:\n%s", got)
		}
		if !strings.Contains(got, "//declscope:shared\n\tx int") {
			t.Errorf("userBox.x //declscope:shared must survive:\n%s", got)
		}
	})

	t.Run("conflicting scope directive on inner binding withholds deletion under redundant file shared", func(t *testing.T) {
		files := map[string]string{
			"user.go":  "//declscope:shared\n\npackage p\n\n//declscope:shared\n//declscope:private\n//declscope:ignore directive\nfunc Helper() {}\n",
			"order.go": "package p\n\nvar _ = Helper\n",
		}
		before, after := wholeVerifyFixSettles(t, t.TempDir(), "conflicting-inner-scope", files, strictOpts, detTally)
		if found, fixed := findDiag(before[0], "user.go", string(rule.Unused), "file-level //declscope:shared"); !found || !fixed {
			t.Errorf("file unused shared: found=%v fixed=%v, want true/true", found, fixed)
		}
		if found, fixed := findDiag(before[0], "user.go", string(rule.Unused), "Helper"); !found || fixed {
			t.Errorf("Helper unused shared: found=%v fixed=%v, want true/false (conflicting private sits on same binding)", found, fixed)
		}
		got := after["user.go"]
		if !strings.Contains(got, "//declscope:shared\n//declscope:private\n//declscope:ignore directive\nfunc Helper()") {
			t.Errorf("Helper's conflicting directives must stay untouched:\n%s", got)
		}
	})

	t.Run("duplicate outer block shared withholds inner surplus narrowing to avoid rewording", func(t *testing.T) {
		files := map[string]string{
			"user.go":  "//declscope:shared\n\npackage p\n\n//declscope:shared\n//declscope:shared\ntype (\n\t//declscope:shared\n\tBox struct {\n\t\tcount int\n\t}\n)\n",
			"order.go": "package p\n",
		}
		before, after := wholeVerifyFixSettles(t, t.TempDir(), "duplicate-outer-block-surplus", files, strictOpts, detTally)
		if found, fixed := findDiag(before[0], "user.go", string(rule.Surplus), "Box.count"); !found || fixed {
			t.Errorf("Box.count surplus: found=%v fixed=%v, want true/false (surviving outer block would be reworded)", found, fixed)
		}
		if strings.Contains(after["user.go"], "//declscope:private\n\t\tcount") {
			t.Errorf("Box.count must not be narrowed:\n%s", after["user.go"])
		}
	})

	dir := t.TempDir()
	pkgGen := wholePackageGen()
	rapid.Check(t, func(rt *rapid.T) {
		p := pkgGen.Draw(rt, "pkg")
		wholeVerifyFixSettles(rt, dir, "rapid", p.render(), p.opts, nil)
	})
}

// wholeCheckRelations verifies the four metamorphic invariants on p using the
// selected rename target, same-namespace use, and unstated declarations.
func wholeCheckRelations(
	t rapid.TB,
	dir string,
	p *wholePackage,
	renameFile *wholeFile,
	sameUse *wholeFileDecl,
	unstated []*wholeDecl,
	tally wholeTally,
) {
	t.Helper()
	run := func() (map[string]string, [][]wholeDiag) {
		files := p.render()
		var out [][]wholeDiag
		for _, variant := range wholeVariants(files) {
			out = append(out, wholeRun(t, dir, files, variant, p.opts))
		}
		return files, out
	}
	files, base := run()
	fail := func(relation string, got, want map[wholeKey]bool) {
		t.Errorf("%s: got %v, want %v\n%s", relation,
			slices.Sorted(wholeKeyList(got)), slices.Sorted(wholeKeyList(want)), wholeDump(files))
	}
	r := wholeRelations{p: p}

	// Adding a test file changes no naming report on a non-test
	// declaration, and one that uses nothing changes no boundary report.
	extra := &wholeFile{name: "zzextra_test.go", ns: wholeExtra, test: true}
	extra.decls = []*wholeDecl{
		{kind: wholeTest, name: "TestZzextra", exported: true, slot: "doc", file: extra},
		{kind: wholeVar, name: "seed", slot: "doc", file: extra},
	}
	p.files = append(p.files, extra)
	_, added := run()
	p.files = p.files[:len(p.files)-1]
	nonTest := func(diags []wholeDiag) map[wholeKey]bool {
		out := map[wholeKey]bool{}
		for k := range wholeKeys(diags, rule.Qualify) {
			if !strings.HasSuffix(k.file, "_test.go") {
				out[k] = true
			}
		}
		return out
	}
	for i := range added {
		was := base[min(i, len(base)-1)]
		if got, want := nonTest(added[i]), nonTest(was); !maps.Equal(got, want) {
			fail("a test file changed a naming report on a non-test declaration", got, want)
		}
		if got, want := wholeKeys(added[i], rule.Boundary), wholeKeys(was, rule.Boundary); !maps.Equal(got, want) {
			fail("a test file that uses nothing changed a boundary report", got, want)
		}
	}
	if tally != nil && r.oneNamespaceWithTests() {
		tally["test files added that take the count past one"]++
	}

	// A file renamed into the same namespace via //declscope:namespace
	// changes no report.
	if renameFile != nil {
		old := renameFile.name
		renameFile.name, renameFile.named = "zz"+old, true
		_, renamed := run()
		renameFile.name, renameFile.named = old, false
		for i := range base {
			want := map[wholeKey]bool{}
			for k := range wholeKeys(base[i]) {
				if k.file == old {
					k.file = "zz" + old
				}
				want[k] = true
			}
			if got := wholeKeys(renamed[i]); !maps.Equal(got, want) {
				fail("renaming "+old+" into its own namespace changed a report", got, want)
			}
		}
		if tally != nil {
			tally["files renamed"]++
		}
	}

	// A use from the declaration's own namespace makes no boundary report.
	if sameUse != nil {
		sameUse.file.tail = append(sameUse.file.tail, sameUse.decl)
		_, used := run()
		sameUse.file.tail = sameUse.file.tail[:len(sameUse.file.tail)-1]
		for i := range base {
			if got, want := wholeKeys(used[i], rule.Boundary), wholeKeys(base[i], rule.Boundary); !maps.Equal(got, want) {
				fail("a use of "+sameUse.decl.name+" from its own namespace changed a boundary report", got, want)
			}
		}
		if tally != nil {
			tally["uses added inside a namespace"]++
		}
	}

	// Stating //declscope:shared never adds a boundary report, and stating
	// //declscope:private never removes one.
	for _, d := range unstated {
		for _, stated := range []string{"shared", "private"} {
			d.slot = stated
			_, changed := run()
			d.slot = "doc"
			for i := range base {
				got, was := wholeKeys(changed[i], rule.Boundary), wholeKeys(base[i], rule.Boundary)
				sub, super, relation := got, was, "stating shared on "+d.name+" added a boundary report"
				if stated == "private" {
					sub, super, relation = was, got, "stating private on "+d.name+" removed a boundary report"
				}
				for k := range sub {
					if !super[k] {
						fail(relation, got, was)
						break
					}
				}
				if tally != nil && !maps.Equal(got, was) {
					tally["directives stated that move a boundary report, "+stated]++
				}
			}
		}
	}
}

func TestWholeRelations(t *testing.T) {
	dir := t.TempDir()
	pkgGen := wholePackageGen()
	rapid.Check(t, func(rt *rapid.T) {
		p := pkgGen.Draw(rt, "pkg")
		r := wholeRelations{p: p}
		var renameFile *wholeFile
		if cands := r.renamables(); len(cands) > 0 {
			renameFile = rapid.SampledFrom(cands).Draw(rt, "renameFile")
		}
		var sameUse *wholeFileDecl
		if cands := r.sameNamespaceUses(); len(cands) > 0 {
			pick := rapid.SampledFrom(cands).Draw(rt, "sameNamespaceUse")
			sameUse = &pick
		}
		var unstated []*wholeDecl
		if cands := r.unstateds(); len(cands) > 0 {
			i := rapid.IntRange(0, len(cands)-1).Draw(rt, "unstated1")
			unstated = []*wholeDecl{cands[i]}
			if len(cands) > 1 && rapid.Bool().Draw(rt, "secondUnstated") {
				j := rapid.IntRange(0, len(cands)-2).Draw(rt, "unstated2")
				if j >= i {
					j++
				}
				unstated = append(unstated, cands[j])
			}
		}
		wholeCheckRelations(rt, dir, p, renameFile, sameUse, unstated, nil)
	})
}

// TestWholeGeneratorCoverage pins the generator's shape, fix, and metamorphic
// relation floors over a deterministic 400-seed corpus so coverage checks run
// identically locally and in CI without random flakiness.
func TestWholeGeneratorCoverage(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 400-package generator coverage under -short")
	}
	const corpus = 400
	dir := t.TempDir()
	pkgGen := wholePackageGen()
	tally := wholeTally{}

	for seed := 1; seed <= corpus; seed++ {
		p := pkgGen.Example(seed)
		files := p.render()
		tally.shapes(p)
		for _, variant := range wholeVariants(files) {
			nonTest, withTests := p.counts(variant)
			if withTests > nonTest {
				tally["variants whose test files add a namespace"]++
			}
			if nonTest <= 1 && withTests > 1 {
				tally["variants with one namespace but for the test files"]++
			}
		}

		wholeVerifyFixSettles(t, dir, fmt.Sprintf("seed %d", seed), files, p.opts, tally)

		r := wholeRelations{p: p}
		var renameFile *wholeFile
		if cands := r.renamables(); len(cands) > 0 {
			renameFile = cands[seed%len(cands)]
		}
		var sameUse *wholeFileDecl
		if cands := r.sameNamespaceUses(); len(cands) > 0 {
			pick := cands[seed%len(cands)]
			sameUse = &pick
		}
		var unstated []*wholeDecl
		if cands := r.unstateds(); len(cands) > 0 {
			i := seed % len(cands)
			unstated = []*wholeDecl{cands[i]}
			if len(cands) > 1 {
				unstated = append(unstated, cands[(i+1)%len(cands)])
			}
		}
		wholeCheckRelations(t, dir, p, renameFile, sameUse, unstated, tally)
	}

	tally.floor(t, map[string]int{
		"packages with a file that declares nothing":           20,
		"packages with a file that holds only an import":       20,
		"packages with a namespace only test files declare":    40,
		"packages with the core and its test file":             20,
		"packages with a generated file":                       40,
		"packages with a file in a stated namespace":           80,
		"packages with a file-level scope directive":           40,
		"packages with a namespace no name can start with":     100,
		"packages with a foreign method":                       40,
		"packages with a shared(test) directive":               80,
		"packages with a file-level shared(test)":              10,
		"packages with an interface conversion in a test file": 10,
		"packages with a test file in a stated namespace":      40,
		"variants whose test files add a namespace":            40,
		"variants with one namespace but for the test files":   10,
		"packages -fix changes":                                150,
		"fixes applied, boundary":                              150,
		"fixes applied, qualify":                               50,
		"fixes applied, surplus":                               10,
		"fixes applied, unused":                                20,
		"test files added that take the count past one":        40,
		"files renamed":                                          100,
		"uses added inside a namespace":                          100,
		"directives stated that move a boundary report, shared":  50,
		"directives stated that move a boundary report, private": 50,
	})
}

type wholeFileDecl struct {
	file *wholeFile
	decl *wholeDecl
}

func (p wholeFileDecl) GoString() string {
	return fmt.Sprintf("%s:%s", p.file.name, p.decl.name)
}

// wholeRelations finds candidates for what TestWholeRelations changes in one
// package.
type wholeRelations struct {
	p *wholePackage
}

// oneNamespaceWithTests reports whether the package with its tests declares
// one namespace, so that the added test file takes it past one.
func (r wholeRelations) oneNamespaceWithTests() bool {
	names := make([]string, 0, len(r.p.files))
	for _, f := range r.p.files {
		names = append(names, f.name)
	}
	_, withTests := r.p.counts(names)
	return withTests == 1
}

// renamables lists non-test files whose namespace comes from their name, and
// that //declscope:namespace can name. Core files are left out: their test
// files join them by name.
func (r wholeRelations) renamables() []*wholeFile {
	var out []*wholeFile
	for _, f := range r.p.files {
		if !f.test && !f.generated && !f.named && !f.ns.core && f.ns != whole2fa {
			out = append(out, f)
		}
	}
	return out
}

// sameNamespaceUses lists (file, decl) pairs where a non-test file can use a
// declaration of its own namespace without naming anything outside it.
func (r wholeRelations) sameNamespaceUses() []wholeFileDecl {
	var out []wholeFileDecl
	for _, f := range r.p.files {
		if f.test || f.generated {
			continue
		}
		for _, g := range r.p.files {
			if g.test || g.generated || g.ns != f.ns {
				continue
			}
			for _, d := range g.decls {
				for _, x := range append([]*wholeDecl{d}, d.fields...) {
					if x.kind == wholeMethod && x.owner.file.ns != f.ns {
						continue
					}
					out = append(out, wholeFileDecl{file: f, decl: x})
				}
			}
		}
	}
	return out
}

// unstateds lists declarations that state no scope.
func (r wholeRelations) unstateds() []*wholeDecl {
	var out []*wholeDecl
	for _, f := range r.p.files {
		if f.generated {
			continue
		}
		for _, d := range f.decls {
			for _, x := range append([]*wholeDecl{d}, d.fields...) {
				if x.slot == "doc" && x.kind != wholeTest {
					out = append(out, x)
				}
			}
		}
	}
	return out
}
