//go:build leanmodel

// The tests here run the whole analyzer, Run as a driver calls it, over the
// packages lean_whole_gen_test.go writes, once per variant of each package.
// The leanmodel tests beside them hold each gate to the Lean model on its own,
// with inputs built by hand. These hold what the gates are given and how
// report combines them:
//
//   - TestWholeAgreesWithLean: the namespace counts collect.go computes,
//     computed a second way, and Naming.Input.Valid on them; the naming and
//     boundary verdict of every declaration, as the Lean tables give it for
//     the inputs the generator wrote.
//   - TestWholeFixSettles: -fix, applied as the driver merges every variant's
//     fixes, leaves the package compiling, the second run nothing to fix, and
//     no rule more to say; and no declaration is told both to add a
//     //declscope:shared and that it needs none.
//   - TestWholeRelations: what the theorems say a change of the package
//     does to the reports.
//
//declscope:core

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
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"

	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// wholePackages is how many packages each test writes. The seeds are fixed,
// so a failure names the package that reproduces it.
const wholePackages = 400

// wholeNamingRow and wholeBoundaryRow are rows of the naming and boundary
// tables of declscopemodel.
type wholeNamingRow struct {
	Mode           string `json:"mode"`
	NamingExported bool   `json:"namingExported"`
	ManyNonTest    bool   `json:"manyNonTest"`
	ManyWithTests  bool   `json:"manyWithTests"`
	InTestFile     bool   `json:"inTestFile"`
	Kind           string `json:"kind"`
	Exported       bool   `json:"exported"`
	CanPrefix      bool   `json:"canPrefix"`
	IsCore         bool   `json:"isCore"`
	InName         string `json:"inName"`
	GuardPasses    bool   `json:"guardPasses"`
	FixOn          bool   `json:"fixOn"`
	Applies        bool   `json:"applies"`
	Fires          bool   `json:"fires"`
	Fixable        bool   `json:"fixable"`
	FixOffered     bool   `json:"fixOffered"`
}

type wholeBoundaryRow struct {
	BoundaryOff     bool   `json:"boundaryOff"`
	SurplusOff      bool   `json:"surplusOff"`
	Scope           string `json:"scope"`
	Ref             string `json:"ref"`
	SharedDirective bool   `json:"sharedDirective"`
	SeesEveryFile   bool   `json:"seesEveryFile"`
	BoundaryFires   bool   `json:"boundaryFires"`
	SurplusFires    bool   `json:"surplusFires"`
}

var wholeQualifyNames = map[rule.QualifyMode]string{
	rule.QualifyModeNever: "never", rule.QualifyModeOnDemand: "ondemand", rule.QualifyModeAlways: "always",
}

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
func wholeRun(t *testing.T, dir string, files map[string]string, variant []string, opts Options) []wholeDiag {
	t.Helper()
	pass := leanPass(t, dir, files, variant)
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

// wholeIn reports whether the file of d is in the variant. Nothing the
// generated file declares is a declaration the analyzer checks.
func wholeIn(d *wholeDecl, variant []string) bool {
	return !d.file.generated && slices.Contains(variant, d.file.name)
}

// wholeDecls lists every declaration the analyzer checks in the variant.
func (p *wholePackage) wholeDecls(variant []string) []*wholeDecl {
	var out []*wholeDecl
	for _, f := range p.files {
		for _, d := range f.decls {
			if wholeIn(d, variant) {
				out = append(out, d)
				out = append(out, d.fields...)
			}
		}
	}
	return out
}

// counts is the second computation of collect.go's namespace counts: the
// namespaces that the files of the variant declaring something are in,
// without and with the test files. The generator chose each file's namespace,
// and no resolution is redone here.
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

// scopeOf is the scope the generator stated for d: its own directive, then
// its type's for a field, then exportedness and the default.
func (p *wholePackage) scopeOf(d *wholeDecl) scope.Scope {
	stated := map[string]scope.Scope{"shared": scope.Shared, "private": scope.Private}
	if s, ok := stated[d.slot]; ok {
		return s
	}
	if d.kind == wholeField {
		if s, ok := stated[d.owner.slot]; ok {
			return s
		}
	}
	if d.exported {
		return scope.Shared
	}
	return p.opts.Unexported
}

// refOf says where d is used from in the variant, as BoundaryOff.Ref spells
// it. A file that names a field or a method names its type too, and a method's
// receiver names its type. The generated file is not read.
func (p *wholePackage) refOf(d *wholeDecl, variant []string) string {
	ref := "nowhere"
	use := func(from *wholeFile, x *wholeDecl) {
		if x != d {
			return
		}
		if from.ns != d.file.ns {
			ref = "otherNamespace"
		} else if ref == "nowhere" {
			ref = "sameNamespace"
		}
	}
	for _, f := range p.files {
		if f.generated || !slices.Contains(variant, f.name) {
			continue
		}
		var uses []*wholeDecl
		for _, x := range f.decls {
			uses = append(uses, x.uses...)
			if x.kind == wholeMethod {
				use(f, x.owner)
			}
		}
		for _, u := range append(uses, f.tail...) {
			for _, x := range u.used() {
				use(f, x)
			}
		}
	}
	return ref
}

// leanKind is d's kind as Naming.Kind spells it.
func (d *wholeDecl) leanKind() string {
	switch d.kind {
	case wholeTest:
		return "toolchainFunc"
	case wholeField:
		return "member"
	case wholeMethod:
		if d.owner.file.ns == d.file.ns {
			return "colocatedMethod"
		}
		return "foreignMethod"
	default:
		return "packageLevelDecl"
	}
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

func TestWholeAgreesWithLean(t *testing.T) {
	naming := map[wholeNamingRow]bool{}
	for _, r := range leanTable[wholeNamingRow](t, "naming") {
		fires := r.Fires
		r.Applies, r.Fires, r.Fixable, r.FixOffered = false, false, false, false
		naming[r] = fires
	}
	boundary := map[wholeBoundaryRow]bool{}
	for _, r := range leanTable[wholeBoundaryRow](t, "boundary") {
		fires := r.BoundaryFires
		r.BoundaryFires, r.SurplusFires = false, false
		boundary[r] = fires
	}
	tally := wholeTally{}
	for seed := range uint64(wholePackages) {
		p := wholeGenerate(seed)
		files := p.render()
		dir := t.TempDir()
		tally.shapes(p)
		for _, variant := range wholeVariants(files) {
			nonTest, withTests := p.counts(variant)
			c := build(leanPass(t, dir, files, variant), p.opts)
			if c.namespaces != nonTest || c.namespacesWithTests != withTests {
				t.Errorf("package %d, variant %v: collect counts %d and %d namespaces, the generator %d and %d",
					seed, variant, c.namespaces, c.namespacesWithTests, nonTest, withTests)
			}
			// Naming.Input.Valid, which testFile_widens assumes.
			if c.namespacesWithTests < c.namespaces {
				t.Errorf("package %d, variant %v: %d namespaces with the test files, fewer than %d without",
					seed, variant, c.namespacesWithTests, c.namespaces)
			}
			if withTests > nonTest {
				tally["variants whose test files add a namespace"]++
			}
			if nonTest <= 1 && withTests > 1 {
				tally["variants with one namespace but for the test files"]++
			}

			diags := wholeRun(t, dir, files, variant, p.opts)
			gotQualify, gotBoundary := wholeKeys(diags, rule.Qualify), wholeKeys(diags, rule.Boundary)
			wantQualify, wantBoundary := map[wholeKey]bool{}, map[wholeKey]bool{}
			for _, d := range p.wholeDecls(variant) {
				key := wholeNamingRow{
					Mode: wholeQualifyNames[p.opts.Qualify], NamingExported: p.opts.NameExported,
					ManyNonTest: nonTest > 1, ManyWithTests: withTests > 1, InTestFile: d.file.test,
					Kind: d.leanKind(), Exported: d.exported, CanPrefix: d.file.ns.canPrefix, IsCore: d.file.ns.core,
					InName: d.inName, GuardPasses: true, FixOn: p.opts.NamingFix,
				}
				fires, ok := naming[key]
				if !ok {
					t.Fatalf("package %d: the Lean naming table has no row %+v", seed, key)
				}
				if fires {
					wantQualify[wholeKey{d.file.name, d.line, string(rule.Qualify)}] = true
					tally["naming reports, "+key.Kind]++
				}
				bkey := wholeBoundaryRow{
					BoundaryOff: p.opts.Boundary == rule.BoundaryModeOff, Scope: p.scopeOf(d).String(),
					Ref: p.refOf(d, variant), SeesEveryFile: true,
				}
				fires, ok = boundary[bkey]
				if !ok {
					t.Fatalf("package %d: the Lean boundary table has no row %+v", seed, bkey)
				}
				if fires {
					wantBoundary[wholeKey{d.file.name, d.line, string(rule.Boundary)}] = true
					tally["boundary reports, "+d.leanKind()]++
				}
			}
			for _, cmp := range []struct {
				rule      rule.Rule
				got, want map[wholeKey]bool
			}{{rule.Qualify, gotQualify, wantQualify}, {rule.Boundary, gotBoundary, wantBoundary}} {
				if !maps.Equal(cmp.got, cmp.want) {
					t.Errorf("package %d, variant %v: %s reports %v, Lean %v\n%s", seed, variant, cmp.rule,
						slices.Sorted(wholeKeyList(cmp.got)), slices.Sorted(wholeKeyList(cmp.want)), wholeDump(files))
				}
			}
		}
	}
	tally.floor(t, map[string]int{
		"packages with a file that declares nothing":         20,
		"packages with a file that holds only an import":     20,
		"packages with a namespace only test files declare":  40,
		"packages with the core and its test file":           20,
		"packages with a generated file":                     40,
		"packages with a file in a stated namespace":         80,
		"packages with a namespace no name can start with":   100,
		"packages with a foreign method":                     40,
		"variants whose test files add a namespace":          40,
		"variants with one namespace but for the test files": 10,
		"naming reports, packageLevelDecl":                   200,
		"naming reports, foreignMethod":                      10,
		"boundary reports, packageLevelDecl":                 200,
		"boundary reports, member":                           20,
		"boundary reports, foreignMethod":                    5,
	})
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
	has("a file that holds only an import", func(f *wholeFile) bool { return f.imports && len(f.decls)+len(f.tail) == 0 })
	has("a namespace only test files declare", func(f *wholeFile) bool {
		return f.test && f.declares() && !slices.ContainsFunc(p.files, func(g *wholeFile) bool {
			return !g.test && !g.generated && g.ns == f.ns && g.declares()
		})
	})
	has("the core and its test file", func(f *wholeFile) bool { return f.ns.core && f.test })
	has("a generated file", func(f *wholeFile) bool { return f.generated })
	has("a file in a stated namespace", func(f *wholeFile) bool { return f.named })
	has("a namespace no name can start with", func(f *wholeFile) bool { return f.ns == whole2fa })
	has("a foreign method", func(f *wholeFile) bool {
		return slices.ContainsFunc(f.decls, func(d *wholeDecl) bool { return d.leanKind() == "foreignMethod" })
	})
}

// wholeApply applies the first fix of every diagnostic of every variant, as
// the driver does: an edit identical to one already taken is taken once, and
// a fix with an edit that overlaps another is dropped whole. It returns the
// files fixed, how many fixes of each rule it applied, and the fixes it
// dropped.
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

// wholeKnownSecondPass reports whether the second run offers the deletion of
// an exported field's //declscope:shared that the first run withheld because
// a boundary fix widened the field's type (#456). The deletion keeps the
// field's scope, but Unused.Removal.offered withholds it under any widened
// type, though owner_widened_rule_rejected needs the guard for private only.
func wholeKnownSecondPass(d wholeDiag) bool {
	return d.category == string(rule.Unused) && len(d.edits) > 0 &&
		strings.HasPrefix(d.message, "unused //declscope:shared on ") &&
		strings.HasSuffix(d.message, ": it already has shared scope")
}

// wholeKnownSecondPassCeiling is how many second-run deletions #456 accounts
// for in the generated packages. More means another bug of the same shape.
const wholeKnownSecondPassCeiling = 1

func TestWholeFixSettles(t *testing.T) {
	tally := wholeTally{}
	known := 0
	for seed := range uint64(wholePackages) {
		p := wholeGenerate(seed)
		files := p.render()
		dir := t.TempDir()
		var before []wholeDiag
		for _, variant := range wholeVariants(files) {
			diags := wholeRun(t, dir, files, variant, p.opts)
			// BoundaryOff.no_contradictory_advice: the boundary fix and a
			// surplus report never meet on one declaration.
			fixed := map[wholeKey]bool{}
			for _, d := range diags {
				if d.category == string(rule.Boundary) && len(d.edits) > 0 {
					fixed[wholeKey{d.file, d.line, string(rule.Surplus)}] = true
				}
			}
			for _, d := range diags {
				if fixed[d.wholeKey] {
					t.Errorf("package %d, variant %v: %s:%d gets the boundary fix and a surplus report: %s\n%s",
						seed, variant, d.file, d.line, d.message, wholeDump(files))
				}
			}
			before = append(before, diags...)
		}
		after, applied, dropped, err := wholeApply(files, before)
		if err != nil {
			t.Errorf("package %d: %v", seed, err)
			continue
		}
		for _, d := range dropped {
			t.Errorf("package %d: the fix of %s overlaps another fix\n%s", seed, d, wholeDump(files))
		}
		for category, n := range applied {
			tally["fixes applied, "+category] += n
		}
		if len(applied) > 0 {
			tally["packages -fix changes"]++
		}
		var rerun []wholeDiag
		broken := false
		for _, variant := range wholeVariants(after) {
			if err := wholeCheck(after, variant); err != nil {
				t.Errorf("package %d, variant %v: does not compile after -fix: %v\n%s\nafter:\n%s",
					seed, variant, err, wholeDump(files), wholeDump(after))
				broken = true
				break
			}
			rerun = append(rerun, wholeRun(t, dir, after, variant, p.opts)...)
		}
		if broken {
			continue
		}
		// The fixes settle their reports: Scope.fix_settles_and_binds and
		// members_settle for the boundary fix, Surplus.narrowing_binds_and_settles
		// for the narrowing, Unused.fix_keeps_every_scope for the deletion and
		// Naming.rename_settles for the rename.
		for _, d := range rerun {
			if wholeKnownSecondPass(d) {
				known++
				continue
			}
			if len(d.edits) > 0 {
				t.Errorf("package %d: the second run still offers a fix at %s:%d %s: %s\nbefore:\n%s\nafter:\n%s",
					seed, d.file, d.line, d.category, d.message, wholeDump(files), wholeDump(after))
			}
		}
		// A crossing whose scope only the default made private is settled,
		// unless it is a type a member's own directive keeps unwidened:
		// Scope.fix_settles_and_binds for a declaration, members_settle for a
		// member, whichever fix settles it, and unbound_guard_rejected for
		// the type. The report names the level that decided, and "private to"
		// is the default's wording.
		for _, d := range rerun {
			if d.category == string(rule.Boundary) && strings.Contains(d.message, " is private to ") && !strings.HasPrefix(d.message, "type ") {
				t.Errorf("package %d: -fix left %s:%d unsettled: %s\nbefore:\n%s\nafter:\n%s",
					seed, d.file, d.line, d.message, wholeDump(files), wholeDump(after))
			}
		}
		// And make no new report: Scope.inserted_directives_bind,
		// no_new_boundary and no_new_strict_surplus, Unused.fix_moves_no_boundary_report
		// and Surplus.fix_never_fires_loose. A fix moves lines, so each rule's
		// reports are counted, not placed.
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
				t.Errorf("package %d: -fix took %s from %d reports to %d\nbefore:\n%s\nafter:\n%s",
					seed, category, was[category], n, wholeDump(files), wholeDump(after))
			}
		}
	}
	if known > wholeKnownSecondPassCeiling {
		t.Errorf("the second run offers %d deletions #456 would explain, above the ceiling of %d", known, wholeKnownSecondPassCeiling)
	}
	t.Logf("second-run deletions #456 explains: %d", known)
	tally.floor(t, map[string]int{
		"packages -fix changes":   150,
		"fixes applied, boundary": 150,
		"fixes applied, qualify":  50,
		"fixes applied, surplus":  3,
		"fixes applied, unused":   20,
	})
}

func TestWholeRelations(t *testing.T) {
	tally := wholeTally{}
	for seed := range uint64(wholePackages) {
		p := wholeGenerate(seed)
		dir := t.TempDir()
		// run renders the package as it is now, and returns the reports of
		// each variant, the variant with the tests last.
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
			t.Errorf("package %d: %s: got %v, want %v\n%s", seed, relation,
				slices.Sorted(wholeKeyList(got)), slices.Sorted(wholeKeyList(want)), wholeDump(files))
		}
		r := wholeRelations{p: p, seed: seed}

		// Naming.nonTest_ignores_testFiles: a test file changes no naming
		// report on a non-test declaration. The file uses nothing, so it
		// makes no crossing either, and BoundaryOff.boundaryFires reads
		// nothing else a file can change.
		extra := &wholeFile{name: "zzextra_test.go", ns: wholeExtra, test: true}
		extra.decls = []*wholeDecl{
			{kind: wholeTest, name: "TestZzextra", exported: true, inName: "absent", slot: "doc", file: extra},
			{kind: wholeVar, name: "seed", inName: "absent", slot: "doc", file: extra},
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
		if r.oneNamespaceWithTests() {
			tally["test files added that take the count past one"]++
		}

		// A file renamed into the same namespace, by //declscope:namespace,
		// changes no report: every model reads the namespace, and none a path.
		if f := r.renamable(); f != nil {
			old := f.name
			f.name, f.named = "zz"+old, true
			_, renamed := run()
			f.name, f.named = old, false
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
			tally["files renamed"]++
		}

		// A use from the declaration's own namespace makes no boundary report:
		// BoundaryOff.boundaryFires fires on a use from another namespace only.
		if f, d := r.sameNamespaceUse(); f != nil {
			f.tail = append(f.tail, d)
			_, used := run()
			f.tail = f.tail[:len(f.tail)-1]
			for i := range base {
				if got, want := wholeKeys(used[i], rule.Boundary), wholeKeys(base[i], rule.Boundary); !maps.Equal(got, want) {
					fail("a use of "+d.name+" from its own namespace changed a boundary report", got, want)
				}
			}
			tally["uses added inside a namespace"]++
		}

		// A stated //declscope:shared never adds a boundary report
		// (Scope.nearest_decides_alone: the declaration's own directive
		// decides, and BoundaryOff.boundaryFires fires on private alone), and a
		// stated //declscope:private never removes one
		// (Scope.private_never_removes_report).
		for _, d := range r.unstated() {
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
					if !maps.Equal(got, was) {
						tally["directives stated that move a boundary report, "+stated]++
					}
				}
			}
		}
	}
	tally.floor(t, map[string]int{
		"test files added that take the count past one": 40,
		"files renamed":                                          100,
		"uses added inside a namespace":                          100,
		"directives stated that move a boundary report, shared":  50,
		"directives stated that move a boundary report, private": 50,
	})
}

// wholeRelations picks what TestWholeRelations changes in one package.
type wholeRelations struct {
	p    *wholePackage
	seed uint64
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

// shuffled returns the files in an order drawn from the package's seed, so
// that each relation picks from every file, not the first.
func (r wholeRelations) shuffled() []*wholeFile {
	out := slices.Clone(r.p.files)
	rng := rand.New(rand.NewPCG(r.seed, 0x7e1a))
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// renamable is a non-test file whose namespace comes from its name, and that
// //declscope:namespace can name. A core file is left out: its test file joins
// it by name.
func (r wholeRelations) renamable() *wholeFile {
	for _, f := range r.shuffled() {
		if !f.test && !f.generated && !f.named && !f.ns.core && f.ns != whole2fa {
			return f
		}
	}
	return nil
}

// sameNamespaceUse is a non-test file and a declaration of its namespace it
// can use without naming anything outside it.
func (r wholeRelations) sameNamespaceUse() (*wholeFile, *wholeDecl) {
	for _, f := range r.shuffled() {
		if f.test || f.generated {
			continue
		}
		for _, g := range r.shuffled() {
			if g.test || g.generated || g.ns != f.ns {
				continue
			}
			for _, d := range g.decls {
				candidates := append([]*wholeDecl{d}, d.fields...)
				for _, x := range candidates {
					if x.kind == wholeMethod && x.owner.file.ns != f.ns {
						continue
					}
					return f, x
				}
			}
		}
	}
	return nil, nil
}

// unstated lists up to two declarations that state no scope.
func (r wholeRelations) unstated() []*wholeDecl {
	var out []*wholeDecl
	for _, f := range r.shuffled() {
		if f.generated {
			continue
		}
		for _, d := range f.decls {
			for _, x := range append([]*wholeDecl{d}, d.fields...) {
				if x.slot == "doc" && x.kind != wholeTest && len(out) < 2 {
					out = append(out, x)
				}
			}
		}
	}
	return out
}
