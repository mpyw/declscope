//go:build leanmodel

// The tests here hold finding.go's gates to the Lean model: the naming rule,
// the boundary rule under rules.boundary: off, and the boundary fix on a type.
//
//declscope:namespace finding

package internal

import (
	"encoding/json"
	"go/ast"
	"go/token"
	"go/types"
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

// leanFindingNamingRow is one row of Naming.Input.all with its verdicts.
type leanFindingNamingRow struct {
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

// leanFindingNamingInputs is the size of the product the model enumerates: 3 modes, 2
// values of rules.naming.exported, 3 valid pairs of counts, then inTestFile,
// 5 kinds, exported, canPrefix, isCore, 4 places of the namespace, the guard
// and rules.naming.fix.
const leanFindingNamingInputs = 3 * 2 * 3 * 2 * 5 * 2 * 2 * 2 * 4 * 2 * 2

// leanFindingNamingVariant is one way to write a row as Go structures. Each row is
// written every way that can hold it, so that each path through the Go gate
// that the row stands for is taken.
type leanFindingNamingVariant struct {
	c    *collection
	t    *target
	pass *analysis.Pass
	opts Options
	name string
}

var leanFindingQualifyModes = map[string]rule.QualifyMode{
	"never":    rule.QualifyModeNever,
	"ondemand": rule.QualifyModeOnDemand,
	"always":   rule.QualifyModeAlways,
}

// leanFindingNamingNames lists, per namespace, a name for each place the namespace
// can sit in it, unexported and exported. A missing entry is a place that
// namespace cannot take in a name of that exportedness.
var leanFindingNamingNames = map[string]map[string][2]string{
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

// leanFindingNamingToolchainNames are the names the toolchain finds, per
// namespace and place of it in the name. main is unexported and found in a
// non-test file. A test is exported and found in a _test.go file.
var leanFindingNamingToolchainNames = map[[2]bool]map[string]map[string]string{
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

func leanFindingNamingVariants(r leanFindingNamingRow) []leanFindingNamingVariant {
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
	var out []leanFindingNamingVariant
	for _, ns := range nss {
		for _, nonTest := range nonTestCounts {
			for _, boundary := range []rule.BoundaryMode{rule.BoundaryModeOn, rule.BoundaryModeOff} {
				for _, surplus := range []rule.SurplusMode{rule.SurplusModeOff, rule.SurplusModeLoose, rule.SurplusModeStrict} {
					out = append(out, leanFindingNamingBuild(r, ns, stem(ns), nonTest, withTests, boundary, surplus)...)
				}
			}
		}
	}
	return out
}

func leanFindingNamingBuild(r leanFindingNamingRow, ns, path string, nonTest, withTests int, boundary rule.BoundaryMode, surplus rule.SurplusMode) []leanFindingNamingVariant {
	opts := DefaultOptions()
	opts.Qualify = leanFindingQualifyModes[r.Mode]
	opts.NameExported = r.NamingExported
	opts.NamingFix = r.FixOn
	opts.Boundary = boundary
	opts.Surplus = surplus
	opts.Vocabulary = map[string][]string{"repository": {"repo"}}

	pkgName := "p"
	var name string
	if r.Kind == "toolchainFunc" {
		name = leanFindingNamingToolchainNames[[2]bool{r.InTestFile, r.Exported}][ns][r.InName]
		if name == "main" {
			pkgName = "main"
		}
	} else {
		exp := 0
		if r.Exported {
			exp = 1
		}
		name = leanFindingNamingNames[ns][r.InName][exp]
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
	out := make([]leanFindingNamingVariant, 0, len(targets))
	for _, t := range targets {
		out = append(out, leanFindingNamingVariant{c: c, t: t, pass: pass, opts: opts, name: name})
	}
	return out
}

func TestNamingAgreesWithLean(t *testing.T) {
	rows := leanTable[leanFindingNamingRow](t, "naming")
	if len(rows) != leanFindingNamingInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanFindingNamingInputs)
	}
	seen := make(map[leanFindingNamingRow]bool)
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
		variants := leanFindingNamingVariants(r)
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

// leanFindingBoundaryRow is one row of BoundaryOff.Input.all with its verdicts.
type leanFindingBoundaryRow struct {
	BoundaryOff     bool   `json:"boundaryOff"`
	SurplusOff      bool   `json:"surplusOff"`
	Scope           string `json:"scope"`
	Ref             string `json:"ref"`
	SharedDirective bool   `json:"sharedDirective"`
	SeesEveryFile   bool   `json:"seesEveryFile"`
	BoundaryFires   bool   `json:"boundaryFires"`
	SurplusFires    bool   `json:"surplusFires"`
}

const leanFindingBoundaryInputs = 2 * 2 * 2 * 3 * 2 * 2

func TestBoundaryOffAgreesWithLean(t *testing.T) {
	rows := leanTable[leanFindingBoundaryRow](t, "boundary")
	if len(rows) != leanFindingBoundaryInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanFindingBoundaryInputs)
	}
	seen := make(map[leanFindingBoundaryRow]bool)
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
				c, tg, pass := leanFindingBoundaryBuild(r)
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

func leanFindingBoundaryBuild(r leanFindingBoundaryRow) (*collection, *target, *analysis.Pass) {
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
	leanUnseen(c, !r.SeesEveryFile)
	pass := &analysis.Pass{
		Pkg:       pkg,
		TypesInfo: &types.Info{},
		Fset:      token.NewFileSet(),
		ResultOf:  map[*analysis.Analyzer]any{inspect.Analyzer: inspector.New(nil)},
	}
	return c, tg, pass
}

// leanFindingTypeFixRow is one row of Scope.Run.typeFixTable with its verdict.
type leanFindingTypeFixRow struct {
	TypeExported      bool   `json:"typeExported"`
	UnexportedDefault string `json:"unexportedDefault"`
	TypeOwn           string `json:"typeOwn"`
	Block             string `json:"block"`
	File              string `json:"file"`
	Unused            string `json:"unused"`
	Members           []struct {
		Exported bool   `json:"exported"`
		Own      string `json:"own"`
	} `json:"members"`
	FixOffered bool `json:"fixOffered"`
}

const leanFindingTypeFixInputs = 2 * 2 * 3 * 3 * 3 * 3 * (1 + 6 + 36)

func TestTypeFixAgreesWithLean(t *testing.T) {
	rows := leanTable[leanFindingTypeFixRow](t, "typefix")
	if len(rows) != leanFindingTypeFixInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanFindingTypeFixInputs)
	}
	seen := make(map[string]bool)
	offered := map[bool]int{}
	for _, r := range rows {
		key, _ := json.Marshal(struct {
			leanFindingTypeFixRow
			FixOffered bool `json:"fixOffered,omitempty"`
		}{leanFindingTypeFixRow: r})
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		opts.Unused = leanUnusedModes[r.Unused]
		var members []leanCollectMember
		for _, m := range r.Members {
			members = append(members, leanCollectMember{exported: m.Exported, own: m.Own})
		}
		for _, asInterface := range []bool{false, true} {
			c, typ, _ := leanCollectType(opts, r.TypeExported, r.TypeOwn, r.Block, r.File, members, asInterface)
			if got := c.boundaryFindingFixOffered(opts, typ); got != r.FixOffered {
				t.Errorf("interface %v, row %+v: Go fix offered %v, Lean %v", asInterface, r, got, r.FixOffered)
			}
			offered[r.FixOffered]++
		}
	}
	if offered[true] == 0 || offered[false] == 0 {
		t.Errorf("the fix was offered on %d inputs and withheld on %d: want both", offered[true], offered[false])
	}
}

// leanFindingFixOffered is boundaryFindingFixOffered, for
// TestMemberFixAgreesWithLean in report's namespace: the member's fix is the
// finding's offer less what the report drops.
//
//declscope:shared // lean_report_test.go holds this gate and subsumedByReport together
func leanFindingFixOffered(c *collection, opts Options, t *target) bool {
	return c.boundaryFindingFixOffered(opts, t)
}
