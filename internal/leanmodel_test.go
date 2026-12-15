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
	"strings"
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

// leanScopes and leanDirectives decode the model's spelling of a scope and of a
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

// leanScopeRow is one row of Scope.Input.all with its verdicts.
type leanScopeRow struct {
	Kind              string `json:"kind"`
	Exported          bool   `json:"exported"`
	UnexportedDefault string `json:"unexportedDefault"`
	Decl              string `json:"decl"`
	Block             string `json:"block"`
	Type              string `json:"type"`
	File              string `json:"file"`
	Scope             string `json:"scope"`
	BoundAt           string `json:"boundAt"`
	Decided           bool   `json:"decided"`
}

const leanScopeInputs = 3 * 2 * 2 * 3 * 3 * 3 * 3

// leanScopeKinds are the Go kinds a row's kind stands for. A function is never
// in a block, so it stands only for rows without one.
func leanScopeKinds(r leanScopeRow) []kind {
	switch r.Kind {
	case "packageLevel":
		if r.Block == "none" {
			return []kind{kindVar, kindConst, kindType, kindFunc}
		}
		return []kind{kindVar, kindConst, kindType}
	case "member":
		return []kind{kindField, kindMethod}
	}
	return []kind{kindMethod}
}

// leanBoundLevels is how Go names the level the model names. A block is
// merged into the directive of the spec it holds, and into the container of a
// member.
func leanBoundLevel(kindName, level string) boundLevel {
	switch level {
	case "decl":
		return boundAtDecl
	case "block":
		if kindName == "member" {
			return boundAtContainer
		}
		return boundAtDecl
	case "type":
		return boundAtContainer
	case "file":
		return boundAtFile
	}
	return boundAtDefault
}

func TestScopeAgreesWithLean(t *testing.T) {
	rows := leanTable[leanScopeRow](t, "scope")
	if len(rows) != leanScopeInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanScopeInputs)
	}
	seen := make(map[leanScopeRow]bool)
	realized, unrealized := map[string]int{}, 0
	for _, r := range rows {
		key := r
		key.Scope, key.BoundAt, key.Decided = "", "", false
		if seen[key] {
			t.Fatalf("the Lean model gave %+v twice", key)
		}
		seen[key] = true
		// A level that does not reach the kind has nowhere to be written in
		// Go: no type holds a package-level declaration or a method, and no
		// block holds a method. Scope.unreached_level_unread says the model
		// does not read it either.
		if r.Kind != "member" && r.Type != "none" || r.Kind == "method" && r.Block != "none" {
			unrealized++
			continue
		}
		own, block, typ, file := leanDirective(r.Decl, 1), leanDirective(r.Block, 2), leanDirective(r.Type, 3), leanDirective(r.File, 4)
		dir, container := own, directive.Decl{}
		switch r.Kind {
		case "packageLevel":
			dir = block.Merge(own)
		case "member":
			container = block.Merge(typ)
		}
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		name := leanName("load", r.Exported)
		for _, k := range leanScopeKinds(r) {
			c := &collection{}
			sc, _, at, decided := c.bindAtScopeSite(opts, name, dir, container, file)
			if sc != leanScopes[r.Scope] || at != leanBoundLevel(r.Kind, r.BoundAt) || decided != r.Decided {
				t.Errorf("%s %s, row %+v: Go scope %v bound at %v decided %v", k, name, r, sc, at, decided)
			}
			realized["kind "+r.Kind]++
			realized["boundAt "+r.BoundAt]++
			if decided {
				realized["decided"]++
			}
		}
	}
	for _, k := range []string{"kind packageLevel", "kind member", "kind method", "boundAt decl", "boundAt block", "boundAt type", "boundAt file", "boundAt default", "decided"} {
		if realized[k] == 0 {
			t.Errorf("no input with %s was written as Go", k)
		}
	}
	t.Logf("%d inputs, %d that no Go declaration holds", len(rows), unrealized)
}

// leanTypeBuild writes a type t in user.go and its members as Go structures,
// each resolved as the collector resolves it. A member is a struct field, or
// with asInterface the method name of an interface.
type leanTypeMember struct {
	exported bool
	own      string
}

func leanTypeBuild(opts Options, typeExported bool, typeOwn, block, file string, members []leanTypeMember, asInterface bool) (*collection, *target, []*target) {
	pkg := types.NewPackage("example.com/p", "p")
	user := &fileInfo{path: "/p/user.go", ns: "user", scope: leanDirective(file, 4)}
	typeName := leanName("thing", typeExported)
	typeObj := types.NewTypeName(token.NoPos, pkg, typeName, nil)
	c := &collection{byObj: map[types.Object]*target{}, byFile: map[*ast.File]*fileInfo{}, refs: map[types.Object][]ref{}}
	typ := &target{obj: typeObj, ident: ast.NewIdent(typeName), kind: kindType, file: user, dir: leanDirective(block, 2).Merge(leanDirective(typeOwn, 3)), anchor: 50}
	c.addToCollection(opts, typ, directive.Decl{})
	var out []*target
	for i, m := range members {
		name := leanName(string(rune('a'+i)), m.exported)
		k, obj := kindField, types.Object(types.NewField(token.NoPos, pkg, name, types.Typ[types.Int], false))
		if asInterface {
			k, obj = kindMethod, types.NewFunc(token.NoPos, pkg, name, types.NewSignatureType(nil, nil, nil, nil, nil, false))
		}
		mt := &target{
			obj: obj, ident: ast.NewIdent(name), kind: k, file: user, contained: true,
			owner: typeName, ownerObj: typeObj, dir: leanDirective(m.own, token.Pos(10+i)), anchor: token.Pos(100 + i),
		}
		c.addToCollection(opts, mt, typ.dir)
		out = append(out, mt)
	}
	return c, typ, out
}

// leanTypeFixRow is one row of Scope.Run.typeFixTable with its verdict.
type leanTypeFixRow struct {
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

const leanTypeFixInputs = 2 * 2 * 3 * 3 * 3 * 3 * (1 + 6 + 36)

func TestTypeFixAgreesWithLean(t *testing.T) {
	rows := leanTable[leanTypeFixRow](t, "typefix")
	if len(rows) != leanTypeFixInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanTypeFixInputs)
	}
	seen := make(map[string]bool)
	offered := map[bool]int{}
	for _, r := range rows {
		key, _ := json.Marshal(struct {
			leanTypeFixRow
			FixOffered bool `json:"fixOffered,omitempty"`
		}{leanTypeFixRow: r})
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		opts.Unused = leanUnusedModes[r.Unused]
		var members []leanTypeMember
		for _, m := range r.Members {
			members = append(members, leanTypeMember{exported: m.Exported, own: m.Own})
		}
		for _, asInterface := range []bool{false, true} {
			c, typ, _ := leanTypeBuild(opts, r.TypeExported, r.TypeOwn, r.Block, r.File, members, asInterface)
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

// leanNarrowRow is one row of Scope.Run.narrowTable with its verdicts.
type leanNarrowRow struct {
	Pass              string             `json:"pass"`
	Surplus           string             `json:"surplus"`
	UnexportedDefault string             `json:"unexportedDefault"`
	Blind             bool               `json:"blind"`
	Members           []leanNarrowMember `json:"members"`
}

type leanNarrowMember struct {
	Exported bool   `json:"exported"`
	Own      string `json:"own"`
	Reach    string `json:"reach"`
	Excused  bool   `json:"excused"`
	Narrowed bool   `json:"narrowed"`
}

const leanNarrowInputs = 2 * 3 * 2 * 2 * (1 + 48 + 48*48)

func TestNarrowAgreesWithLean(t *testing.T) {
	rows := leanTable[leanNarrowRow](t, "narrow")
	if len(rows) != leanNarrowInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanNarrowInputs)
	}
	seen := make(map[string]bool)
	narrowed := map[bool]int{}
	for _, r := range rows {
		key := r
		key.Members = slices.Clone(r.Members)
		for i := range key.Members {
			key.Members[i].Narrowed = false
		}
		k, _ := json.Marshal(key)
		if seen[string(k)] {
			t.Fatalf("the Lean model gave %s twice", k)
		}
		seen[string(k)] = true
		excused := slices.ContainsFunc(r.Members, func(m leanNarrowMember) bool { return m.Excused })
		// An excuse is an ignore of the surplus rule on the member, or an
		// exported name declared on its line. A pass that cannot read every
		// file is the partial pass (unseenFiles.all), or one where an
		// excluded file writes a name, or where a file is not Go.
		excuses := []bool{false}
		if excused {
			excuses = []bool{false, true}
		}
		blinds := []string{""}
		if r.Blind {
			blinds = []string{"names", "nonGo"}
		}
		for _, bySibling := range excuses {
			for _, blind := range blinds {
				opts := DefaultOptions()
				opts.Unexported = leanScopes[r.UnexportedDefault]
				opts.Surplus = leanSurplusModes[r.Surplus]
				var members []leanTypeMember
				for _, m := range r.Members {
					members = append(members, leanTypeMember{exported: m.Exported, own: m.Own})
				}
				c, typ, mts := leanNarrowBuild(opts, members, r.Pass == "partial", blind)
				order := &fileInfo{path: "/p/order.go", ns: "order"}
				orderTest := &fileInfo{path: "/p/order_test.go", ns: "order"}
				var unspelled []*target
				for i, m := range r.Members {
					mt := mts[i]
					switch m.Reach {
					case "spelled":
						c.refs[mt.obj] = []ref{{node: ast.NewIdent(mt.obj.Name()), file: order}}
					case "spelledInTest":
						c.refs[mt.obj] = []ref{{node: ast.NewIdent(mt.obj.Name()), file: orderTest}}
					case "unspelled":
						unspelled = append(unspelled, mt)
					}
					if m.Excused && bySibling {
						sibling := &target{
							obj: types.NewField(token.NoPos, typ.obj.Pkg(), "Z"+mt.obj.Name(), types.Typ[types.Int], false), kind: kindField,
							file: mt.file, contained: true, owner: mt.owner, ownerObj: mt.ownerObj, anchor: mt.anchor,
						}
						sibling.ident = ast.NewIdent(sibling.obj.Name())
						c.addToCollection(opts, sibling, typ.dir)
					} else if m.Excused {
						mt.dir.Ignores = []directive.Ignore{{Pos: token.Pos(200 + i), Rules: []rule.Rule{rule.Surplus}}}
					}
				}
				pass := leanPass(typ.obj.Pkg())
				if s := c.surplusJudged(pass); !s.blind {
					if !s.gathered {
						s.gathered, s.reached = true, c.surplusReached(pass)
					}
					for _, mt := range unspelled {
						s.reached[mt.obj] = true
					}
				}
				got := c.surplusNarrowedByTypeFix(pass, opts, typ)
				for i, m := range r.Members {
					if slices.Contains(got, mts[i]) != m.Narrowed {
						t.Errorf("excused by a sibling %v, blind by %q, member %d of row %+v: Go narrowed %v, Lean %v", bySibling, blind, i, r, !m.Narrowed, m.Narrowed)
					}
					narrowed[m.Narrowed]++
				}
			}
		}
	}
	if narrowed[true] == 0 || narrowed[false] == 0 {
		t.Errorf("%d members narrowed and %d not: want both", narrowed[true], narrowed[false])
	}
}

// leanNarrowBuild writes a type that states nothing, with its members, for a
// pass that is partial or blind for the reason named.
func leanNarrowBuild(opts Options, members []leanTypeMember, partial bool, blind string) (*collection, *target, []*target) {
	c, typ, mts := leanTypeBuild(opts, false, "none", "none", "none", members, false)
	c.unseenScan = &unseenFiles{names: map[string]bool{}, linknamed: map[string]bool{}, all: partial}
	switch blind {
	case "names":
		c.unseenScan.names["gen"] = true
	case "nonGo":
		c.unseenScan.nonGo = true
	}
	return c, typ, mts
}

func leanPass(pkg *types.Package) *analysis.Pass {
	return &analysis.Pass{
		Pkg:       pkg,
		TypesInfo: &types.Info{},
		Fset:      token.NewFileSet(),
		ResultOf:  map[*analysis.Analyzer]any{inspect.Analyzer: inspector.New(nil)},
	}
}

// leanMemberRow is one row of Scope.Run.memberTable with its verdict.
type leanMemberRow struct {
	Pass              string `json:"pass"`
	Widened           bool   `json:"widened"`
	TypeExported      bool   `json:"typeExported"`
	UnexportedDefault string `json:"unexportedDefault"`
	TypeOwn           string `json:"typeOwn"`
	Block             string `json:"block"`
	File              string `json:"file"`
	Exported          bool   `json:"exported"`
	Own               string `json:"own"`
	Gate              bool   `json:"gate"`
}

const leanMemberInputs = 2 * 2 * 2 * 2 * 3 * 3 * 3 * 2 * 3

func TestMemberFixAgreesWithLean(t *testing.T) {
	rows := leanTable[leanMemberRow](t, "member")
	if len(rows) != leanMemberInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanMemberInputs)
	}
	seen := make(map[leanMemberRow]bool)
	gates := map[bool]int{}
	for _, r := range rows {
		key := r
		key.Gate = false
		if seen[key] {
			t.Fatalf("the Lean model gave %+v twice", key)
		}
		seen[key] = true
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		for _, asInterface := range []bool{false, true} {
			c, typ, mts := leanTypeBuild(opts, r.TypeExported, r.TypeOwn, r.Block, r.File, []leanTypeMember{{exported: r.Exported, own: r.Own}}, asInterface)
			c.unseenScan = &unseenFiles{names: map[string]bool{}, linknamed: map[string]bool{}, all: r.Pass == "partial"}
			widened := map[types.Object]bool{typ.obj: r.Widened}
			m := mts[0]
			got := c.boundaryFindingFixOffered(opts, m) && !c.subsumedByReport(&analysis.Pass{}, m, finding{rule: rule.Boundary}, widened)
			if got != r.Gate {
				t.Errorf("interface %v, row %+v: Go writes the member's fix %v, Lean %v", asInterface, r, got, r.Gate)
			}
			gates[r.Gate]++
		}
	}
	if gates[true] == 0 || gates[false] == 0 {
		t.Errorf("the member's fix was written on %d inputs and dropped on %d: want both", gates[true], gates[false])
	}
}
