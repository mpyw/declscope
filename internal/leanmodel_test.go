//go:build leanmodel

package internal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"slices"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"

	"github.com/mpyw/declscope/internal/directive"
	"github.com/mpyw/declscope/internal/namespace"
	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// The tests here hold the Go gates to the Lean model in proof/, on every input
// the model enumerates. They need DECLSCOPE_LEAN_MODEL set to the built
// declscopemodel binary (cd proof && lake build). A missing binary fails the
// test: a differential test that skips proves nothing.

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

// leanNamingRow is one row of Naming.Input.all with its verdicts.
type leanNamingRow struct {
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
}

// leanNamingInputs is the size of the product the model enumerates: 3 modes, 2
// values of rules.naming.exported, 3 valid pairs of counts, then inTestFile,
// 5 kinds, exported, canPrefix, isCore, 4 places of the namespace, the guard
// and rules.naming.fix.
const leanNamingInputs = 3 * 2 * 3 * 2 * 5 * 2 * 2 * 2 * 4 * 2 * 2

// leanNamingVariant is one way to write a row as Go structures. Each row is
// written every way that can hold it, so that each path through the Go gate
// that the row stands for is taken.
type leanNamingVariant struct {
	c    *collection
	t    *target
	pass *analysis.Pass
	opts Options
	name string
}

var leanQualifyModes = map[string]rule.QualifyMode{
	"never":    rule.QualifyModeNever,
	"ondemand": rule.QualifyModeOnDemand,
	"always":   rule.QualifyModeAlways,
}

// leanNamingNames lists, per namespace, a name for each place the namespace
// can sit in it, unexported and exported. A missing entry is a place that
// namespace cannot take in a name of that exportedness.
var leanNamingNames = map[string]map[string][2]string{
	"user": {
		"absent":  {"load", "Load"},
		"inside":  {"loadUser", "LoadUser"},
		"atStart": {"userLoad", "UserLoad"},
		"equal":   {"user", "User"},
	},
	// The vocabulary lists repo for repository, so repo carries it.
	"repository": {
		"inside": {"loadRepo", "LoadRepo"},
	},
	// 用户 has no capital form, so it can take no prefix, and a name that
	// starts with it is unexported.
	"用户": {
		"absent":  {"load", "Load"},
		"atStart": {"用户Load", ""},
		"equal":   {"用户", ""},
	},
	// No identifier starts with 2fa, so it can take no prefix, and no name
	// starts with it or equals it.
	"2fa": {
		"absent": {"load", "Load"},
		"inside": {"load2fa", "Load2fa"},
	},
}

// leanNamingToolchainNames are the names the toolchain finds, per
// namespace and place of it in the name. main is unexported and found in a
// non-test file. A test is exported and found in a _test.go file.
var leanNamingToolchainNames = map[[2]bool]map[string]map[string]string{
	{false, false}: {
		"user": {"absent": "main"}, "用户": {"absent": "main"}, "2fa": {"absent": "main"},
	},
	{true, true}: {
		"user":       {"absent": "TestLoad", "inside": "TestLoadUser"},
		"repository": {"inside": "TestLoadRepo"},
		"用户":         {"absent": "TestLoad"},
		"2fa":        {"absent": "TestLoad", "inside": "TestLoad2fa"},
	},
}

func leanNamingVariants(r leanNamingRow) []leanNamingVariant {
	var nss []string
	if r.CanPrefix {
		nss = []string{"user", "repository"}
	} else {
		nss = []string{"用户", "2fa"}
	}
	stem := func(ns string) string {
		if r.InTestFile {
			return "/p/" + ns + "_test.go"
		}
		return "/p/" + ns + ".go"
	}
	nonTestCounts := []int{1}
	if r.ManyNonTest {
		nonTestCounts = []int{2}
	} else if r.InTestFile {
		// An external test package counts no non-test file at all.
		nonTestCounts = []int{0, 1}
	}
	withTests := 1
	if r.ManyWithTests {
		withTests = 2
	}
	var out []leanNamingVariant
	for _, ns := range nss {
		for _, nonTest := range nonTestCounts {
			for _, boundary := range []rule.BoundaryMode{rule.BoundaryModeOn, rule.BoundaryModeOff} {
				for _, surplus := range []rule.SurplusMode{rule.SurplusModeOff, rule.SurplusModeLoose, rule.SurplusModeStrict} {
					out = append(out, leanNamingBuild(r, ns, stem(ns), nonTest, withTests, boundary, surplus)...)
				}
			}
		}
	}
	return out
}

func leanNamingBuild(r leanNamingRow, ns, path string, nonTest, withTests int, boundary rule.BoundaryMode, surplus rule.SurplusMode) []leanNamingVariant {
	opts := DefaultOptions()
	opts.Qualify = leanQualifyModes[r.Mode]
	opts.NameExported = r.NamingExported
	opts.NamingFix = r.FixOn
	opts.Boundary = boundary
	opts.Surplus = surplus
	opts.Vocabulary = map[string][]string{"repository": {"repo"}}

	pkgName := "p"
	var name string
	if r.Kind == "toolchainFunc" {
		name = leanNamingToolchainNames[[2]bool{r.InTestFile, r.Exported}][ns][r.InName]
		if name == "main" {
			pkgName = "main"
		}
	} else {
		exp := 0
		if r.Exported {
			exp = 1
		}
		name = leanNamingNames[ns][r.InName][exp]
	}
	if name == "" {
		return nil
	}
	pkg := types.NewPackage("example.com/p", pkgName)
	file := &fileInfo{path: path, ns: ns, core: r.IsCore}
	other := &fileInfo{path: "/p/order.go", ns: "order"}
	c := &collection{files: []*fileInfo{file, other}, namespaces: nonTest, namespacesWithTests: withTests}
	pass := &analysis.Pass{Pkg: pkg}

	var targets []*target
	obj := types.NewVar(token.NoPos, pkg, name, types.Typ[types.Int])
	switch r.Kind {
	case "packageLevelDecl":
		for _, k := range []kind{kindFunc, kindType, kindVar, kindConst} {
			targets = append(targets, &target{obj: obj, kind: k, file: file})
		}
	case "toolchainFunc":
		targets = append(targets, &target{obj: obj, kind: kindFunc, file: file})
	case "member":
		for _, k := range []kind{kindField, kindMethod} {
			targets = append(targets, &target{obj: obj, kind: k, file: file, contained: true, owner: "T"})
		}
	case "colocatedMethod":
		// A receiver of a type in the same file, or of one the pass did not
		// index.
		targets = append(targets,
			&target{obj: obj, kind: kindMethod, file: file, owner: "T", ownerFile: file},
			&target{obj: obj, kind: kindMethod, file: file, owner: "T"})
	case "foreignMethod":
		targets = append(targets, &target{obj: obj, kind: kindMethod, file: file, owner: "T", ownerFile: other})
	}
	out := make([]leanNamingVariant, 0, len(targets))
	for _, t := range targets {
		out = append(out, leanNamingVariant{c: c, t: t, pass: pass, opts: opts, name: name})
	}
	return out
}

func TestNamingAgreesWithLean(t *testing.T) {
	rows := leanTable[leanNamingRow](t, "naming")
	if len(rows) != leanNamingInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanNamingInputs)
	}
	seen := make(map[leanNamingRow]bool)
	realized := make(map[string]int)
	unrealized := 0
	for _, r := range rows {
		key := r
		key.Applies, key.Fires = false, false
		if seen[key] {
			t.Fatalf("the Lean model gave %+v twice", key)
		}
		seen[key] = true
		if r.ManyNonTest && !r.ManyWithTests {
			t.Fatalf("the Lean model gave an input whose count without the test files is the larger: %+v", r)
		}
		variants := leanNamingVariants(r)
		if len(variants) == 0 {
			unrealized++
			continue
		}
		realized["kind "+r.Kind]++
		realized["inName "+r.InName]++
		for _, v := range variants {
			// The row says what the structures hold. A variant that holds
			// something else would test another row.
			carries := namespace.Contains(v.name, v.t.file.ns) || slices.ContainsFunc(v.opts.Vocabulary[v.t.file.ns], func(w string) bool { return namespace.Contains(v.name, w) })
			if carries != (r.InName != "absent") {
				t.Fatalf("%s in %s: carries %v, but the row says the namespace is %s", v.name, v.t.file.path, carries, r.InName)
			}
			if isExported(v.name) != r.Exported || namespace.CanPrefix(v.t.file.ns) != r.CanPrefix || v.t.file.isTest() != r.InTestFile {
				t.Fatalf("%s in %s does not hold the row %+v", v.name, v.t.file.path, r)
			}
			applies := v.c.qualifyFindingApplies(v.pass, v.opts, v.t)
			fires := v.c.qualifyFindingFires(v.pass, v.opts, v.t)
			if applies != r.Applies || fires != r.Fires {
				t.Errorf("%s %s in %s, %d/%d namespaces, boundary %v, surplus %v, row %+v: Go applies %v fires %v, Lean applies %v fires %v",
					v.t.kind, v.name, v.t.file.path, v.c.namespaces, v.c.namespacesWithTests, v.opts.Boundary, v.opts.Surplus, r,
					applies, fires, r.Applies, r.Fires)
			}
		}
	}
	// A floor for each kind and each place of the namespace: a realization
	// that stopped writing one would otherwise pass by not trying.
	for _, k := range []string{"packageLevelDecl", "toolchainFunc", "member", "colocatedMethod", "foreignMethod"} {
		if realized["kind "+k] == 0 {
			t.Errorf("no input of kind %s was written as Go", k)
		}
	}
	for _, n := range []string{"absent", "inside", "atStart", "equal"} {
		if realized["inName "+n] == 0 {
			t.Errorf("no input with the namespace %s was written as Go", n)
		}
	}
	t.Logf("%d inputs, %d written as Go, %d that no Go declaration holds", len(rows), len(rows)-unrealized, unrealized)
}

// leanBoundaryRow is one row of BoundaryOff.Input.all with its verdicts.
type leanBoundaryRow struct {
	BoundaryOff     bool   `json:"boundaryOff"`
	SurplusOff      bool   `json:"surplusOff"`
	Scope           string `json:"scope"`
	Ref             string `json:"ref"`
	SharedDirective bool   `json:"sharedDirective"`
	SeesEveryFile   bool   `json:"seesEveryFile"`
	BoundaryFires   bool   `json:"boundaryFires"`
	SurplusFires    bool   `json:"surplusFires"`
}

const leanBoundaryInputs = 2 * 2 * 2 * 3 * 2 * 2

func TestBoundaryOffAgreesWithLean(t *testing.T) {
	rows := leanTable[leanBoundaryRow](t, "boundary")
	if len(rows) != leanBoundaryInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanBoundaryInputs)
	}
	seen := make(map[leanBoundaryRow]bool)
	realized, unrealized := map[string]int{}, 0
	for _, r := range rows {
		key := r
		key.BoundaryFires, key.SurplusFires = false, false
		if seen[key] {
			t.Fatalf("the Lean model gave %+v twice", key)
		}
		seen[key] = true
		// A declaration takes its scope from a //declscope:shared directive
		// only when its scope is shared.
		if r.SharedDirective && r.Scope != "shared" {
			unrealized++
			continue
		}
		boundaries := []rule.BoundaryMode{rule.BoundaryModeOn}
		if r.BoundaryOff {
			boundaries = []rule.BoundaryMode{rule.BoundaryModeOff}
		}
		surpluses := []rule.SurplusMode{rule.SurplusModeLoose, rule.SurplusModeStrict}
		if r.SurplusOff {
			surpluses = []rule.SurplusMode{rule.SurplusModeOff}
		}
		for _, b := range boundaries {
			for _, s := range surpluses {
				c, tg, pass := leanBoundaryBuild(r)
				opts := DefaultOptions()
				opts.Boundary, opts.Surplus = b, s
				boundary := c.boundaryFindingFires(opts, tg)
				_, _, surplus := c.checkSurplus(pass, opts, tg)
				if boundary != r.BoundaryFires || surplus != r.SurplusFires {
					t.Errorf("boundary %v, surplus %v, row %+v: Go boundary %v surplus %v, Lean boundary %v surplus %v",
						b, s, r, boundary, surplus, r.BoundaryFires, r.SurplusFires)
				}
				if boundary {
					realized["boundary"]++
				}
				if surplus {
					realized["surplus"]++
				}
			}
		}
	}
	for _, k := range []string{"boundary", "surplus"} {
		if realized[k] == 0 {
			t.Errorf("no input made the %s rule fire", k)
		}
	}
	t.Logf("%d inputs, %d that no Go declaration holds", len(rows), unrealized)
}

func leanBoundaryBuild(r leanBoundaryRow) (*collection, *target, *analysis.Pass) {
	pkg := types.NewPackage("example.com/p", "p")
	user := &fileInfo{path: "/p/user.go", ns: "user"}
	userToo := &fileInfo{path: "/p/user_too.go", ns: "user"}
	order := &fileInfo{path: "/p/order.go", ns: "order"}
	obj := types.NewVar(token.NoPos, pkg, "load", types.Typ[types.Int])
	tg := &target{obj: obj, kind: kindFunc, file: user, scope: scope.Private}
	if r.Scope == "shared" {
		tg.scope = scope.Shared
	}
	if r.SharedDirective {
		tg.boundBy = directive.Decl{Scope: scope.Shared, HasScope: true, ScopePos: 1}
		tg.boundAt = boundAtDecl
	}
	// No file is collected, so the judgment reads no syntax: the uses it
	// counts are the refs below.
	c := &collection{
		byFile:  map[*ast.File]*fileInfo{},
		targets: []*target{tg},
		refs:    map[types.Object][]ref{},
	}
	switch r.Ref {
	case "sameNamespace":
		c.refs[obj] = []ref{{node: ast.NewIdent("load"), file: userToo}}
	case "otherNamespace":
		c.refs[obj] = []ref{{node: ast.NewIdent("load"), file: order}}
	}
	// What the pass cannot read. all stands for every reason
	// surplusSeesEveryFile can fail.
	c.unseenScan = &unseenFiles{names: map[string]bool{}, linknamed: map[string]bool{}, all: !r.SeesEveryFile}
	pass := &analysis.Pass{
		Pkg:       pkg,
		TypesInfo: &types.Info{},
		Fset:      token.NewFileSet(),
		ResultOf:  map[*analysis.Analyzer]any{inspect.Analyzer: inspector.New(nil)},
	}
	return c, tg, pass
}
