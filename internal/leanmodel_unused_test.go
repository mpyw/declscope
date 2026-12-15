//go:build leanmodel

package internal

import (
	"encoding/json"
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

	"github.com/mpyw/declscope/internal/directive"
	"github.com/mpyw/declscope/internal/rule"
)

// The tests here write each row of the Unused, Surplus and UnusedIgnore tables
// as Go source in a folder, run the analyzer over it as a driver would, and
// compare its diagnostics with the model's verdicts. The scope directives, the
// chains and the uses are read from the files, not built by hand.

// leanDiagnostics is the analyzer's output for one pass, by category and line.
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
	pkg, err := (&types.Config{}).Check("example.com/p", fset, parsed, info)
	if err != nil {
		t.Fatalf("%v\n%s", err, files)
	}
	out := leanDiagnostics{}
	pass := &analysis.Pass{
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
		Report: func(d analysis.Diagnostic) {
			if out[d.Category] == nil {
				out[d.Category] = map[int]analysis.Diagnostic{}
			}
			out[d.Category][fset.Position(d.Pos).Line] = d
		},
	}
	if _, err := Run(pass, opts); err != nil {
		t.Fatal(err)
	}
	return out
}

// leanSource builds a file line by line and remembers the line of each mark.
type leanSource struct {
	lines []string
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

func (s *leanSource) String() string { return strings.Join(s.lines, "\n") + "\n" }

// leanVerdict is the model's verdict on one directive: reported, and offered
// the fix. Null where no directive is written.
type leanVerdict struct {
	Unused bool `json:"unused"`
	Fix    bool `json:"fix"`
}

// leanUnusedRow is one row of Unused.Layout.all with its verdicts.
type leanUnusedRow struct {
	UnexportedDefault string `json:"unexportedDefault"`
	Unused            string `json:"unused"`
	Surplus           bool   `json:"surplus"`
	File              string `json:"file"`
	Block             string `json:"block"`
	TypeOwn           string `json:"typeOwn"`
	TypeExported      bool   `json:"typeExported"`
	Fields            []struct {
		Exported bool         `json:"exported"`
		Own      string       `json:"own"`
		Verdict  *leanVerdict `json:"verdict"`
	} `json:"fields"`
	FileVerdict  *leanVerdict `json:"fileVerdict"`
	BlockVerdict *leanVerdict `json:"blockVerdict"`
	TypeVerdict  *leanVerdict `json:"typeVerdict"`
}

const leanUnusedInputs = 2 * 4 * 3 * 3 * 3 * 2 * (1 + 6 + 36)

// TestUnusedAgreesWithLean holds the unused rule on scope directives and the
// deletion it offers under strict (judgeAtScopeSite, reportUnusedScopeSites,
// scopesiteRemovals.decide) to Unused.Layout: a file directive, a type block,
// the type's directive and its fields' own directives.
func TestUnusedAgreesWithLean(t *testing.T) {
	rows := leanTable[leanUnusedRow](t, "unused")
	if len(rows) != leanUnusedInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanUnusedInputs)
	}
	dir := t.TempDir()
	seen := map[[2]bool]int{}
	for _, r := range rows {
		var src leanSource
		if r.File != "none" {
			src.directive("file", r.File, "")
			src.add("")
		}
		src.add("package p")
		src.add("")
		src.directive("block", r.Block, "")
		src.add("type (")
		src.directive("type", r.TypeOwn, "\t")
		src.add("\t" + leanName("thing", r.TypeExported) + " struct {")
		for i, f := range r.Fields {
			src.directive(fmt.Sprint("field", i), f.Own, "\t\t")
			src.add("\t\t" + leanName(string(rune('a'+i)), f.Exported) + " int")
		}
		src.add("\t}")
		src.add(")")
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		opts.Unused = leanUnusedModes[r.Unused]
		opts.Surplus = rule.SurplusModeOff
		if r.Surplus {
			opts.Surplus = rule.SurplusModeStrict
		}
		diags := leanAnalyze(t, dir, map[string]string{"user.go": src.String()}, []string{"user.go"}, opts)
		check := func(key string, want *leanVerdict) {
			line, written := src.marks[key]
			if written != (want != nil) {
				t.Fatalf("row %+v: the %s directive is written %v, but the model's verdict is %v", r, key, written, want)
			}
			if !written {
				return
			}
			reported, fixed := diags.at(string(rule.Unused), line)
			if reported != want.Unused || fixed != want.Fix {
				t.Errorf("%s directive, row %+v:\n%sGo reported %v with a fix %v, Lean %+v", key, r, src.String(), reported, fixed, *want)
			}
			seen[[2]bool{want.Unused, want.Fix}]++
		}
		check("file", r.FileVerdict)
		check("block", r.BlockVerdict)
		check("type", r.TypeVerdict)
		for i, f := range r.Fields {
			check(fmt.Sprint("field", i), f.Verdict)
		}
	}
	for _, v := range [][2]bool{{false, false}, {true, false}, {true, true}} {
		if seen[v] == 0 {
			t.Errorf("no directive was reported %v with a fix %v", v[0], v[1])
		}
	}
}

// leanRemovalRow is one row of Unused.Guarded.all with the passes' verdicts.
type leanRemovalRow struct {
	Stated            string `json:"stated"`
	UnexportedDefault string `json:"unexportedDefault"`
	FieldExported     bool   `json:"fieldExported"`
	FieldReach        string `json:"fieldReach"`
	TypeReach         string `json:"typeReach"`
	TestFiles         bool   `json:"testFiles"`
	Boundary          bool   `json:"boundary"`
	Surplus           bool   `json:"surplus"`
	SurplusIgnored    bool   `json:"surplusIgnored"`
	Full              bool   `json:"full"`
	Partial           bool   `json:"partial"`
}

const leanRemovalInputs = 832

// TestRemovalAgreesWithLean holds the guards of the strict deletion that read
// uses (scopesiteRemovals.decide and crosses) to Unused.Removal: a field that
// states its own scope, spelled from another namespace or not, in a file
// every pass reads, in a test file only one pass reads, or in a file the build
// excludes, under a type a boundary fix may widen.
func TestRemovalAgreesWithLean(t *testing.T) {
	rows := leanTable[leanRemovalRow](t, "removal")
	if len(rows) != leanRemovalInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanRemovalInputs)
	}
	dir := t.TempDir()
	offered := map[bool]int{}
	for _, r := range rows {
		field := leanName("a", r.FieldExported)
		var user leanSource
		user.add("package p")
		user.add("")
		user.add("type thing struct {")
		user.mark("field", "\t//declscope:"+r.Stated)
		if r.SurplusIgnored {
			user.add("\t//declscope:ignore surplus")
		}
		user.add("\t" + field + " int")
		user.add("}")
		user.add("")
		user.add("func get() thing { return thing{} }")
		// A name written in a file the build excludes counts as a crossing in
		// every pass, as one in a file every pass reads does. Both are spelled.
		ways := []string{"order.go"}
		if r.FieldReach == "spelled" {
			ways = append(ways, "gen.go")
		}
		for _, way := range ways {
			uses := map[string][]string{}
			put := func(reach, use string) {
				switch reach {
				case "spelled":
					uses[way] = append(uses[way], use)
				case "spelledInTest":
					uses["order_test.go"] = append(uses["order_test.go"], use)
				}
			}
			put(r.FieldReach, "var _ = get()."+field)
			// The type is spelled from a file every pass reads, never from an
			// excluded one: the boundary rule reports what it reads.
			typeReach := r.TypeReach
			if typeReach == "spelled" {
				uses["order.go"] = append(uses["order.go"], "var _ thing")
				typeReach = ""
			}
			put(typeReach, "var _ thing")
			files := map[string]string{"user.go": user.String()}
			variant := []string{"user.go"}
			for name, lines := range uses {
				head := "package p\n\n"
				if name == "gen.go" {
					head = "//go:build ignore\n\n" + head
				}
				files[name] = head + strings.Join(lines, "\n") + "\n"
			}
			if r.TestFiles {
				if _, ok := files["order_test.go"]; !ok {
					files["order_test.go"] = "package p\n"
				}
			}
			for name := range files {
				if name != "user.go" && name != "gen.go" && !strings.HasSuffix(name, "_test.go") {
					variant = append(variant, name)
				}
			}
			slices.Sort(variant)
			opts := DefaultOptions()
			opts.Unexported = leanScopes[r.UnexportedDefault]
			opts.Unused = rule.UnusedModeStrict
			opts.Boundary = rule.BoundaryModeOff
			if r.Boundary {
				opts.Boundary = rule.BoundaryModeOn
			}
			opts.Surplus = rule.SurplusModeOff
			if r.Surplus {
				opts.Surplus = rule.SurplusModeStrict
			}
			// The full pass is the test variant when there are test files.
			full := variant
			if r.TestFiles {
				full = append(slices.Clone(variant), "order_test.go")
			}
			passes := []struct {
				name    string
				variant []string
				want    bool
			}{{"full", full, r.Full}}
			if r.TestFiles {
				passes = append(passes, struct {
					name    string
					variant []string
					want    bool
				}{"partial", variant, r.Partial})
			}
			for _, p := range passes {
				diags := leanAnalyze(t, dir, files, p.variant, opts)
				_, fixed := diags.at(string(rule.Unused), user.marks["field"])
				if fixed != p.want {
					t.Errorf("%s pass, spelled in %s, row %+v: Go offers the deletion %v, Lean %v\n%v", p.name, way, r, fixed, p.want, files)
				}
				offered[p.want]++
			}
		}
	}
	if offered[true] == 0 || offered[false] == 0 {
		t.Errorf("the deletion was offered %d times and withheld %d times: want both", offered[true], offered[false])
	}
}

// leanIgnore is one ignore of UnusedIgnore.File with its verdict.
type leanIgnore struct {
	Names    string `json:"names"`
	Silenced bool   `json:"silenced"`
	Reported bool   `json:"reported"`
}

// leanIgnoreRow is one row of UnusedIgnore.File.all with its verdicts.
type leanIgnoreRow struct {
	FileLevel []leanIgnore   `json:"fileLevel"`
	Groups    [][]leanIgnore `json:"groups"`
}

const leanIgnoreInputs = 43 * 43 * 7

// leanIgnoreRules is a rule list for each way an ignore can speak of the
// unused rule. The two lists of other rules differ, so that two such ignores
// in one group are not a duplicate.
func leanIgnoreRules(names string, nth int) []rule.Rule {
	switch names {
	case "unused":
		return []rule.Rule{rule.Unused}
	case "bare":
		return nil
	}
	return [][]rule.Rule{{rule.Boundary}, {rule.Directive}}[nth%2]
}

// TestUnusedIgnoreAgreesWithLean holds the unused-ignore report
// (reportUnusedIgnores, then problemsLeftByIgnores, as report runs them) to
// UnusedIgnore.reported, under every mode and in both orders of the ignores.
// An ignore that silenced something is one already marked used.
func TestUnusedIgnoreAgreesWithLean(t *testing.T) {
	rows := leanTable[leanIgnoreRow](t, "ignore")
	if len(rows) != leanIgnoreInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanIgnoreInputs)
	}
	seen := make(map[string]bool)
	reported := map[bool]int{}
	for _, r := range rows {
		key, _ := json.Marshal(r)
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		type placed struct {
			want     leanIgnore
			fileWide bool
			group    int
		}
		var all []placed
		for _, ig := range r.FileLevel {
			all = append(all, placed{want: ig, fileWide: true})
		}
		for g, group := range r.Groups {
			for _, ig := range group {
				all = append(all, placed{want: ig, group: g})
			}
		}
		for _, reversed := range []bool{false, true} {
			for _, mode := range []string{"off", "loose", "strict"} {
				fset := token.NewFileSet()
				tf := fset.AddFile("/p/user.go", -1, 1000)
				fi := &fileInfo{path: "/p/user.go", ns: "user"}
				c := &collection{files: []*fileInfo{fi}}
				c.unseenScan = &unseenFiles{names: map[string]bool{}, linknamed: map[string]bool{}}
				groups := make([][]directive.Ignore, len(r.Groups))
				var igs []directive.Ignore
				for i, p := range all {
					off := 10 + 10*i
					if reversed {
						off = 10 + 10*(len(all)-1-i)
					}
					ig := directive.Ignore{Pos: tf.Pos(off), Rules: leanIgnoreRules(p.want.Names, i)}
					igs = append(igs, ig)
					if p.fileWide {
						fi.ignores = append(fi.ignores, ig)
					} else {
						groups[p.group] = append(groups[p.group], ig)
					}
				}
				for i, p := range all {
					s := c.siteOfIgnore(igs[i])
					s.fileLevel = p.fileWide
					s.used = p.want.Silenced
					if !p.fileWide {
						s.siblings = groups[p.group]
						s.decls = []string{"load"}
					}
				}
				opts := DefaultOptions()
				opts.Unused = leanUnusedModes[mode]
				pass := &analysis.Pass{Fset: fset}
				c.reportUnusedIgnores(pass, opts)
				c.problems = c.problemsLeftByIgnores(pass)
				for i, p := range all {
					got := slices.ContainsFunc(c.problems, func(pr directive.Problem) bool {
						return pr.Pos == igs[i].Pos && pr.Rule == rule.Unused
					})
					want := p.want.Reported && mode != "off"
					if got != want {
						t.Errorf("mode %s, reversed %v, ignore %d of row %s: Go reported %v, Lean %v", mode, reversed, i, key, got, want)
					}
					reported[want]++
				}
			}
		}
	}
	if reported[true] == 0 || reported[false] == 0 {
		t.Errorf("%d ignores reported and %d not: want both", reported[true], reported[false])
	}
}

// leanSurplusRow is one row of Surplus.Layout.all with its verdicts.
type leanSurplusRow struct {
	UnexportedDefault string `json:"unexportedDefault"`
	Surplus           string `json:"surplus"`
	Unused            string `json:"unused"`
	SeesAll           bool   `json:"seesAll"`
	File              string `json:"file"`
	Block             string `json:"block"`
	Specs             []struct {
		Exported bool   `json:"exported"`
		Own      string `json:"own"`
		Reached  bool   `json:"reached"`
		OwnLoose bool   `json:"ownLoose"`
		Strict   bool   `json:"strict"`
		Fix      bool   `json:"fix"`
	} `json:"specs"`
	FileLoose  bool `json:"fileLoose"`
	BlockLoose bool `json:"blockLoose"`
}

const leanSurplusInputs = 2 * 4 * 2 * 3 * 3 * (1 + 12 + 144)

// TestSurplusAgreesWithLean holds both surplus findings and the strict fix
// (computeSurplus, computeSurplusDeclarations) to Surplus.Layout: a file
// directive, and a var block with its directive and its specs, each spelled
// from another namespace or not. A pass that does not read every file has a
// file the build excludes beside it.
func TestSurplusAgreesWithLean(t *testing.T) {
	rows := leanTable[leanSurplusRow](t, "surplus")
	if len(rows) != leanSurplusInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanSurplusInputs)
	}
	dir := t.TempDir()
	seen := map[string]int{}
	for _, r := range rows {
		var user leanSource
		if r.File != "none" {
			user.directive("file", r.File, "")
			user.add("")
		}
		user.add("package p")
		user.add("")
		user.directive("block", r.Block, "")
		user.add("var (")
		var uses []string
		for i, x := range r.Specs {
			name := leanName([]string{"load", "seed"}[i], x.Exported)
			user.directive(fmt.Sprint("own", i), x.Own, "\t")
			user.mark(fmt.Sprint("spec", i), "\t"+name+" = 1")
			if x.Reached {
				uses = append(uses, "var _ = "+name)
			}
		}
		user.add(")")
		files := map[string]string{"user.go": user.String()}
		variant := []string{"user.go"}
		if len(uses) > 0 {
			files["order.go"] = "package p\n\n" + strings.Join(uses, "\n") + "\n"
			variant = append(variant, "order.go")
		}
		if !r.SeesAll {
			files["gen.go"] = "//go:build ignore\n\npackage p\n\nvar generated = 1\n"
		}
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		opts.Surplus = leanSurplusModes[r.Surplus]
		opts.Unused = leanUnusedModes[r.Unused]
		diags := leanAnalyze(t, dir, files, variant, opts)
		category := string(rule.Surplus)
		loose := func(key string, want bool) {
			line, written := user.marks[key]
			got := false
			if written {
				got, _ = diags.at(category, line)
			}
			if got != want {
				t.Errorf("loose finding on the %s directive, row %+v:\n%sGo %v, Lean %v", key, r, user.String(), got, want)
			}
			if want {
				seen["loose"]++
			}
		}
		loose("file", r.FileLoose)
		loose("block", r.BlockLoose)
		for i, x := range r.Specs {
			loose(fmt.Sprint("own", i), x.OwnLoose)
			reported, fixed := diags.at(category, user.marks[fmt.Sprint("spec", i)])
			if reported != x.Strict || fixed != x.Fix {
				t.Errorf("strict finding on spec %d, row %+v:\n%sGo reported %v with a fix %v, Lean %v with %v", i, r, user.String(), reported, fixed, x.Strict, x.Fix)
			}
			seen[fmt.Sprint("strict ", x.Strict, " fix ", x.Fix)]++
		}
	}
	for _, k := range []string{"loose", "strict true fix true", "strict true fix false", "strict false fix false"} {
		if seen[k] == 0 {
			t.Errorf("no row gave %s", k)
		}
	}
}
