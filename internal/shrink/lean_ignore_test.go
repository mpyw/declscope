//go:build leanmodel

// The test here holds the core's judgment of //declscope:ignore overexported,
// in every build configuration, to the Lean model.
//
//declscope:core

package shrink_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/shrink"
)

// leanShrinkFile is one constrained file of a ShrinkIgnore.table row.
type leanShrinkFile struct {
	Named   bool `json:"named"`
	Unnamed bool `json:"unnamed"`
	ExtTest bool `json:"extTest"`
	Near    bool `json:"near"`
}

// leanShrinkRun is the verdict of one configuration: which constrained
// files it builds.
type leanShrinkRun struct {
	Builds   [2]bool `json:"builds"`
	Reported bool    `json:"reported"`
	Unused   bool    `json:"unused"`
}

// leanShrinkRow is one row of ShrinkIgnore.table with its verdicts.
type leanShrinkRow struct {
	Kind        string           `json:"kind"`
	NamedFree   bool             `json:"namedFree"`
	UnnamedFree bool             `json:"unnamedFree"`
	Files       []leanShrinkFile `json:"files"`
	Runs        []leanShrinkRun  `json:"runs"`
}

const leanShrinkInputs = 2 * 2 * (25 + 5)

// leanShrinkTags are the tags of the two constrained files, and the names of
// the packages that hold them.
var leanShrinkTags = [2]string{"one", "two"}

// leanShrinkPkg is one row as Go: an internal package declaring the
// declaration under the ignore and a twin without one, which every file uses
// alike. The twin's report is what the run would report without the ignore.
type leanShrinkPkg struct {
	name, path           string
	ignoreLine, twinLine int
	src                  string
	// named and unnamed are the lines a file writes to use the declaration
	// and its twin, by name and without it.
	named, unnamed [2]string
}

// leanShrinkRowPkg writes row i: for a member, the methods M and N of O; for
// any other declaration, the types T and U, which NewT and NewU hand out.
func leanShrinkRowPkg(i int, r leanShrinkRow) *leanShrinkPkg {
	p := &leanShrinkPkg{name: fmt.Sprintf("r%d", i)}
	p.path = "example.com/m/internal/" + p.name
	lines := []string{"package " + p.name, ""}
	if r.Kind == "member" {
		lines = append(lines, "type O struct{}", "", "//declscope:ignore overexported", "func (O) M() {}", "", "func (O) N() {}")
		p.ignoreLine, p.twinLine = 5, 8
		for k, m := range []string{"M", "N"} {
			p.named[k] = fmt.Sprintf("var _ = %s.O.%s", p.name, m)
		}
		p.unnamed = [2]string{fmt.Sprintf("func escape%s() any { return %s.O{} }", p.name, p.name), ""}
	} else {
		lines = append(lines, "//declscope:ignore overexported", "type T struct{}", "", "type U struct{}", "",
			"func NewT() T { return T{} }", "", "func NewU() U { return U{} }")
		p.ignoreLine, p.twinLine = 3, 6
		for k, name := range []string{"T", "U"} {
			p.named[k] = fmt.Sprintf("var _ = %s.%s{}", p.name, name)
			p.unnamed[k] = fmt.Sprintf("var _ = %s.New%s()", p.name, name)
		}
	}
	p.src = strings.Join(lines, "\n") + "\n"
	return p
}

// uses returns the lines a file writes for a row, and whether it
// imports the row's package.
func (p *leanShrinkPkg) uses(named, unnamed, near bool) (lines []string, imports bool) {
	if named {
		lines = append(lines, p.named[:]...)
	}
	if unnamed {
		for _, l := range p.unnamed {
			if l != "" {
				lines = append(lines, l)
			}
		}
	}
	return lines, len(lines) > 0 || near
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

// TestShrinkIgnoreAgreesWithLean holds declscope shrink's report of
// //declscope:ignore overexported (judge, usedOutside,
// neededWithoutConstrained, carrierRoots, unusedIgnores) to
// ShrinkIgnore.unused and ShrinkIgnore.reported, in every configuration of
// the two constrained files. One module holds every row: an internal package
// each, user/user.go under no constraint, one/one.go and two/two.go behind
// the tags one and two beside a file under none, and the external tests of a
// row's package behind the same tags. A member is a method of O, and any
// other declaration a type a function hands out.
func TestShrinkIgnoreAgreesWithLean(t *testing.T) {
	rows := leanTable[leanShrinkRow](t, "shrink-ignore")
	if len(rows) != leanShrinkInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanShrinkInputs)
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
	seen := map[string]bool{}
	pkgs := make([]*leanShrinkPkg, len(rows))
	userImports, userBody := map[string]bool{}, []string(nil)
	var tagImports [2]map[string]bool
	var tagBody [2][]string
	for i, r := range rows {
		key, _ := json.Marshal(r)
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		if len(r.Files) != 2 || len(r.Runs) != 4 {
			t.Fatalf("row %s: want two constrained files and four runs", key)
		}
		p := leanShrinkRowPkg(i, r)
		pkgs[i] = p
		write(filepath.Join("internal", p.name, p.name+".go"), p.src)
		if lines, imports := p.uses(r.NamedFree, r.UnnamedFree, false); imports {
			userImports[p.path] = true
			userBody = append(userBody, lines...)
		}
		for k, f := range r.Files {
			tag := leanShrinkTags[k]
			if tagImports[k] == nil {
				tagImports[k] = map[string]bool{}
			}
			if lines, imports := p.uses(f.Named, f.Unnamed, f.Near); imports {
				tagImports[k][p.path] = len(lines) > 0
				tagBody[k] = append(tagBody[k], lines...)
			}
			if f.ExtTest {
				lines, _ := p.uses(true, false, false)
				write(filepath.Join("internal", p.name, "ext_"+tag+"_test.go"),
					leanShrinkGoFile("//go:build "+tag+"\n\n", p.name+"_test", map[string]bool{p.path: true}, lines))
			}
		}
	}
	write("user/user.go", leanShrinkGoFile("", "user", userImports, userBody))
	for k, tag := range leanShrinkTags {
		write(filepath.Join(tag, "free.go"), "package "+tag+"\n")
		write(filepath.Join(tag, tag+".go"), leanShrinkGoFile("//go:build "+tag+"\n\n", tag, tagImports[k], tagBody[k]))
	}
	got := map[string]map[int]rule.Rule{}
	unused := map[bool]int{}
	for run := range 4 {
		builds := rows[0].Runs[run].Builds
		var tags []string
		for k, b := range builds {
			if b {
				tags = append(tags, leanShrinkTags[k])
			}
		}
		flags := ""
		if len(tags) > 0 {
			flags = "-tags=" + strings.Join(tags, ",")
		}
		t.Setenv("GOFLAGS", flags)
		res, err := shrink.Run(dir, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		clear(got)
		for _, f := range res.Findings {
			if got[f.Pos.Filename] == nil {
				got[f.Pos.Filename] = map[int]rule.Rule{}
			}
			got[f.Pos.Filename][f.Pos.Line] = f.Rule
		}
		for i, r := range rows {
			p := pkgs[i]
			want := r.Runs[run]
			if want.Builds != builds {
				t.Fatalf("row %d lists its runs in another order", i)
			}
			at := got[filepath.Join(dir, "internal", p.name, p.name+".go")]
			key, _ := json.Marshal(r)
			if g := at[p.ignoreLine] == rule.Unused; g != want.Unused {
				t.Errorf("row %s, building %v: Go reported the ignore unused %v, Lean %v", key, builds, g, want.Unused)
			}
			if g := at[p.twinLine] == rule.Overexported; g != want.Reported {
				t.Errorf("row %s, building %v: Go reported the twin %v, Lean %v", key, builds, g, want.Reported)
			}
			if r, ok := at[p.ignoreLine+1]; ok {
				t.Errorf("row %s, building %v: the ignore did not silence the %s report", key, builds, r)
			}
			unused[want.Unused]++
		}
	}
	if unused[true] == 0 || unused[false] == 0 {
		t.Errorf("%d runs reported the ignore unused and %d not: want both", unused[true], unused[false])
	}
}
