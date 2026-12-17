//go:build leanmodel

// The test here holds the core's judgment of a package, settling and the
// claims of the renames, over two runs, to the Lean model in proof/. It needs
// DECLSCOPE_LEAN_MODEL set to the built declscopemodel binary
// (cd proof && lake build). A missing binary fails the test: a differential
// test that skips proves nothing.
//
//declscope:core

package shrink_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mpyw/declscope/internal/namespace"
	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/shrink"
)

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
	if err := sc.Err(); err != nil {
		t.Fatalf("declscopemodel %s: %v", table, err)
	}
	return rows
}

// leanShrinkGoFile writes a file of package pkg that imports the paths given,
// each under a blank name when it writes nothing of it.
func leanShrinkGoFile(header, pkg string, imports map[string]bool, body []string) string {
	src := header + "package " + pkg + "\n"
	if len(imports) > 0 {
		src += "\nimport (\n"
		for _, path := range slices.Sorted(maps.Keys(imports)) {
			if imports[path] {
				src += "\t\"" + path + "\"\n"
			} else {
				src += "\t_ \"" + path + "\"\n"
			}
		}
		src += ")\n"
	}
	if len(body) > 0 {
		src += "\n" + strings.Join(body, "\n") + "\n"
	}
	return src
}

// leanJudgeSet is the const block identity of a value declaration.
type leanJudgeSet struct {
	ID   int `json:"id"`
	Type int `json:"type"`
}

// leanJudgeNode is one declaration of a ShrinkClaim.table row.
type leanJudgeNode struct {
	Kind       string        `json:"kind"`
	Outside    bool          `json:"outside"`
	Judged     bool          `json:"judged"`
	Edges      []int         `json:"edges"`
	Set        *leanJudgeSet `json:"set"`
	Name       *int          `json:"name"`
	MemberName *int          `json:"memberName"`
	Holds      []int         `json:"holds"`
}

// leanJudgeRow is one row of ShrinkClaim.table, with what each run says of
// each declaration.
type leanJudgeRow struct {
	Nodes  []leanJudgeNode `json:"nodes"`
	First  []string        `json:"first"`
	Second []string        `json:"second"`
}

const leanJudgeRows = 600

// leanJudgeRowsPerPkg is how many rows share a package. The rows of one
// package share no name and no type, so each settles and claims as it would
// alone, and fewer packages load faster.
const leanJudgeRowsPerPkg = 30

// leanJudgeClasses are the spellings of each class of names: the three of a
// class lower to one name.
var leanJudgeClasses = [6][3]string{
	{"Ids", "IDs", "IDS"},
	{"Urls", "URLs", "URLS"},
	{"Ips", "IPs", "IPS"},
	{"Uids", "UIDs", "UIDS"},
	{"Cpus", "CPUs", "CPUS"},
	{"Apis", "APIs", "APIS"},
}

// leanJudgePkg is one row as Go: declarations in an internal package, with
// what another package writes to use them, and the example functions of the
// package's own tests.
type leanJudgePkg struct {
	name, path string
	// names is each declaration's name, in the row's order.
	names    []string
	ownerOf  map[int]int
	src      string
	uses     []string
	examples []string
}

func (p *leanJudgePkg) declKey(t *testing.T, r leanJudgeRow, k int, secondRun bool) string {
	t.Helper()
	if r.Nodes[k].Kind != "method" {
		return p.names[k]
	}
	ownerIdx := p.ownerOf[k]
	ownerName := p.names[ownerIdx]
	if secondRun && r.First[ownerIdx] == "fix" {
		low, ok := namespace.Unexported(ownerName)
		if !ok {
			t.Fatalf("owner %s has no unexported spelling", ownerName)
		}
		ownerName = low
	}
	return ownerName + "." + p.names[k]
}

// leanJudgePkgOf names the package that holds row i.
func leanJudgePkgOf(i int) string { return fmt.Sprintf("p%d", i/leanJudgeRowsPerPkg) }

// leanJudgeRowPkg writes row i, each name ending in i. A type is a struct, or an int when a const
// set has it. A func returns the types it hands out, and a method too, on its
// type's receiver. Each const block is its own block of iota values, and each
// holder is an unexported struct embedding its types. Another package uses a
// declaration by writing it, an example function names one withheld at package
// scope, and a keyword-named method (Func) withholds a method.
func leanJudgeRowPkg(t *testing.T, i int, r leanJudgeRow) *leanJudgePkg {
	t.Helper()
	p := &leanJudgePkg{name: leanJudgePkgOf(i)}
	// The class of each name lowers to one name, and no other.
	lowered := map[string]int{}
	defer func() {
		checkClass := func(name string, cls int) {
			low, ok := namespace.Unexported(name)
			if !ok {
				t.Fatalf("row %d: %s has no unexported spelling", i, name)
			}
			if c, seen := lowered[low]; seen && c != cls {
				t.Fatalf("row %d: %s lowers to %s, as a name of class %d does", i, name, low, c)
			}
			lowered[low] = cls
		}
		for k, n := range r.Nodes {
			if n.Name != nil {
				checkClass(p.names[k], *n.Name)
			}
			if n.MemberName != nil {
				checkClass(p.names[k], *n.MemberName)
			}
		}
		classes := map[int]string{}
		for low, c := range lowered {
			if other, seen := classes[c]; seen {
				t.Fatalf("row %d: class %d lowers to %s and %s", i, c, other, low)
			}
			classes[c] = low
		}
	}()
	p.path = "example.com/m/internal/" + p.name
	spelled := map[int]int{}
	owner := map[int]int{}
	for k, n := range r.Nodes {
		switch {
		case n.Kind == "method":
			if n.MemberName != nil {
				p.names = append(p.names, fmt.Sprintf("%s%d", leanJudgeClasses[*n.MemberName][0], i))
			} else {
				p.names = append(p.names, "Func")
			}
		case n.Name == nil:
			t.Fatalf("row %d: declaration %d at package scope has no name class", i, k)
		default:
			c := *n.Name
			if spelled[c] == 3 {
				t.Fatalf("row %d: more than three names of class %d", i, c)
			}
			p.names = append(p.names, fmt.Sprintf("%s%d", leanJudgeClasses[c][spelled[c]], i))
			spelled[c]++
		}
		if n.Kind == "type" {
			for _, m := range n.Edges {
				owner[m] = k
			}
		}
	}
	p.ownerOf = owner
	setType := map[int]bool{}
	setBlocks := map[int][]int{}
	holders := map[int][]int{}
	for k, n := range r.Nodes {
		if n.Set != nil {
			setType[n.Set.Type] = true
			setBlocks[n.Set.ID] = append(setBlocks[n.Set.ID], k)
		}
		if n.Kind == "type" {
			for _, hid := range n.Holds {
				holders[hid] = append(holders[hid], k)
			}
		}
	}
	results := func(edges []int) string {
		var ts []string
		for _, e := range edges {
			ts = append(ts, p.names[e])
		}
		switch len(ts) {
		case 0:
			return "{}"
		case 1:
			return ts[0] + " { panic(0) }"
		}
		return "(" + strings.Join(ts, ", ") + ") { panic(0) }"
	}
	var lines []string
	for k, n := range r.Nodes {
		name := p.names[k]
		switch n.Kind {
		case "type":
			if setType[k] {
				lines = append(lines, "type "+name+" int", "")
			} else {
				lines = append(lines, "type "+name+" struct{}", "")
			}
		case "func":
			lines = append(lines, "func "+name+"() "+results(n.Edges), "")
		case "method":
			o, ok := owner[k]
			if !ok {
				t.Fatalf("row %d: method %d has no type", i, k)
			}
			lines = append(lines, "func ("+p.names[o]+") "+name+"() "+results(n.Edges), "")
		case "value":
			// Emitted below in one const block per set ID.
		default:
			t.Fatalf("row %d: unknown kind %q", i, n.Kind)
		}
		if n.Outside {
			if n.Kind == "type" {
				p.uses = append(p.uses, fmt.Sprintf("var _ %s.%s", p.name, name))
			} else {
				p.uses = append(p.uses, fmt.Sprintf("var _ = %s.%s", p.name, name))
			}
		}
		if !n.Judged && !n.Outside && n.Kind != "method" {
			p.examples = append(p.examples, "func Example"+name+"() {}")
		}
	}
	for _, sid := range slices.Sorted(maps.Keys(setBlocks)) {
		values := setBlocks[sid]
		lines = append(lines, "const (")
		for j, k := range values {
			if j == 0 {
				lines = append(lines, "\t"+p.names[k]+" "+p.names[r.Nodes[k].Set.Type]+" = iota")
			} else {
				lines = append(lines, "\t"+p.names[k])
			}
		}
		lines = append(lines, ")", "")
	}
	for _, hid := range slices.Sorted(maps.Keys(holders)) {
		lines = append(lines, fmt.Sprintf("type h%dx%d struct {", i, hid))
		for _, tk := range holders[hid] {
			lines = append(lines, "\t"+p.names[tk])
		}
		lines = append(lines, "}", "")
	}
	p.src = strings.Join(lines, "\n") + "\n"
	return p
}

// leanJudgeClash reports whether two nodes of a row share a package-scope name
// class or a member name class on a shared holder.
func leanJudgeClash(nodes []leanJudgeNode, i, j int) bool {
	if i == j {
		return false
	}
	a, b := nodes[i], nodes[j]
	if a.Name != nil && b.Name != nil && *a.Name == *b.Name {
		return true
	}
	if a.MemberName != nil && b.MemberName != nil && *a.MemberName == *b.MemberName {
		return slices.ContainsFunc(a.Holds, func(h int) bool { return slices.Contains(b.Holds, h) })
	}
	return false
}

// leanJudgeStatus reads what one run says of a declaration from its
// finding: a fix, a withheld fix by why, or no report.
func leanJudgeStatus(f *shrink.Finding) string {
	switch {
	case f == nil:
		return "silent"
	case len(f.Fix) > 0:
		return "fix"
	case f.Withheld == "an exported declaration that keeps its name hands it out":
		return "kept"
	case f.Withheld == "another value of its const block keeps its name":
		return "sibling"
	case f.Withheld == "the unexported name is taken or would be captured",
		f.Withheld == "the unexported name is taken on its type":
		return "taken"
	}
	return "base"
}

// TestShrinkJudgeAgreesWithLean holds declscope shrink's judgment of a
// package (judge, settle, carrierRoots, typesCarried, judgeSets, renamePlan
// and the claims) to ShrinkClaim.Row.judge, on every row of
// ShrinkClaim.table: the first run, and the second, after shrink.Apply
// writes the first run's fixes. One module holds every row, thirty to an
// internal package, and user/user.go, which uses what the rows mark used by
// another package.
func TestShrinkJudgeAgreesWithLean(t *testing.T) {
	rows := leanTable[leanJudgeRow](t, "shrink-judge")
	if len(rows) != leanJudgeRows {
		t.Fatalf("the Lean model gave %d rows, want %d", len(rows), leanJudgeRows)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(rel, src string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.25\n")
	pkgs := make([]*leanJudgePkg, len(rows))
	userImports, userBody := map[string]bool{}, []string(nil)
	srcs, examples := map[string][]string{}, map[string][]string{}
	for i, r := range rows {
		if len(r.First) != len(r.Nodes) || len(r.Second) != len(r.Nodes) {
			t.Fatalf("row %d: want a status of each declaration in each run", i)
		}
		// The two runs agree: the second reads as the first, with each fix gone.
		for k, first := range r.First {
			if want := map[bool]string{true: "gone", false: first}[first == "fix"]; r.Second[k] != want {
				t.Fatalf("row %d: the model's second run says %s of declaration %d, its first %s", i, r.Second[k], k, first)
			}
		}
		p := leanJudgeRowPkg(t, i, r)
		pkgs[i] = p
		srcs[p.name] = append(srcs[p.name], p.src)
		examples[p.name] = append(examples[p.name], p.examples...)
		if len(p.uses) > 0 {
			userImports[p.path] = true
			userBody = append(userBody, p.uses...)
		}
	}
	for name, src := range srcs {
		write(filepath.Join("internal", name, name+".go"), "package "+name+"\n\n"+strings.Join(src, ""))
		if len(examples[name]) > 0 {
			write(filepath.Join("internal", name, "example_test.go"),
				"package "+name+"\n\n"+strings.Join(examples[name], "\n\n")+"\n")
		}
	}
	write("user/user.go", leanShrinkGoFile("", "user", userImports, userBody))

	// findings returns each row's finding by declaration name.
	findings := func() (shrink.Result, map[string]map[string]*shrink.Finding) {
		res, err := shrink.Run(dir, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Skipped) > 0 {
			t.Fatalf("shrink skipped %+v", res.Skipped)
		}
		byPkg := map[string]map[string]*shrink.Finding{}
		for k := range res.Findings {
			f := &res.Findings[k]
			if f.Rule != rule.Overexported {
				t.Fatalf("unexpected finding %+v", f)
			}
			if byPkg[f.Package] == nil {
				byPkg[f.Package] = map[string]*shrink.Finding{}
			}
			declKey := f.Key().Decl
			if byPkg[f.Package][declKey] != nil {
				t.Fatalf("two findings of %s.%s", f.Package, declKey)
			}
			byPkg[f.Package][declKey] = f
		}
		return res, byPkg
	}
	seen := map[string]int{}
	methodTaken := 0
	splitBlocks := 0
	greedyChains := 0
	compare := func(run string, secondRun bool, byPkg map[string]map[string]*shrink.Finding, want func(leanJudgeRow) []string) {
		for i, r := range rows {
			p := pkgs[i]
			for k, w := range want(r) {
				key := p.declKey(t, r, k, secondRun)
				f := byPkg[p.path][key]
				delete(byPkg[p.path], key)
				got := leanJudgeStatus(f)
				if w == "gone" {
					if f != nil {
						t.Errorf("%s run, row %d (%s), %s: Go reported %s, which the first run unexported", run, i, p.path, key, got)
					}
					continue
				}
				seen[w]++
				if !secondRun && r.Nodes[k].Kind == "method" && w == "taken" {
					methodTaken++
				}
				if got != w {
					raw, _ := json.Marshal(r.Nodes)
					t.Errorf("%s run, row %d (%s) %s, %s: Go said %s, Lean %s", run, i, p.path, raw, key, got, w)
				}
			}
			if !secondRun {
				fixedByType := map[int]bool{}
				keptByType := map[int]bool{}
				for k, n := range r.Nodes {
					if n.Set == nil {
						continue
					}
					if r.First[k] == "fix" {
						fixedByType[n.Set.Type] = true
					} else {
						keptByType[n.Set.Type] = true
					}
				}
				for typ := range fixedByType {
					if keptByType[typ] {
						splitBlocks++
						break
					}
				}
				for a := range r.Nodes {
					if r.First[a] != "fix" {
						continue
					}
					for b := range r.Nodes {
						if r.First[b] != "taken" || !leanJudgeClash(r.Nodes, a, b) {
							continue
						}
						for c := a + 1; c < len(r.Nodes); c++ {
							if r.First[c] == "fix" && leanJudgeClash(r.Nodes, b, c) && !leanJudgeClash(r.Nodes, a, c) {
								greedyChains++
							}
						}
					}
				}
			}
		}
		for _, pkgPath := range slices.Sorted(maps.Keys(byPkg)) {
			for _, declKey := range slices.Sorted(maps.Keys(byPkg[pkgPath])) {
				t.Errorf("%s run: unexpected finding %s.%s (%s)", run, pkgPath, declKey, leanJudgeStatus(byPkg[pkgPath][declKey]))
			}
		}
	}
	res, byPkg := findings()
	compare("first", false, byPkg, func(r leanJudgeRow) []string { return r.First })
	if t.Failed() {
		return
	}
	if err := shrink.Apply(res.Findings); err != nil {
		t.Fatal(err)
	}
	_, byPkg = findings()
	compare("second", true, byPkg, func(r leanJudgeRow) []string { return r.Second })
	for _, s := range []string{"silent", "fix", "base", "kept", "sibling", "taken"} {
		if seen[s] == 0 {
			t.Errorf("no declaration was %s: the table misses a case", s)
		}
	}
	if methodTaken == 0 {
		t.Error("no method was taken: the table misses member claims")
	}
	if splitBlocks == 0 {
		t.Error("no row fixed one const block while withholding another on the same type")
	}
	if greedyChains == 0 {
		t.Error("no row exercised a non-transitive greedy clash chain (fix-taken-fix)")
	}
}
