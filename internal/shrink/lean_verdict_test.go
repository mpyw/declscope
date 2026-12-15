//go:build leanmodel

// The test here holds the core's verdict on one declaration, the report and
// whether its fix is offered, to the Lean model.
//
//declscope:core

package shrink_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpyw/declscope/internal/shrink"
)

// leanVerdictRow is one row of Shrink.Input.table with its verdict.
type leanVerdictRow struct {
	Kind           string `json:"kind"`
	Placement      string `json:"placement"`
	Outside        string `json:"outside"`
	Exposed        bool   `json:"exposed"`
	Satisfied      bool   `json:"satisfied"`
	Escapes        bool   `json:"escapes"`
	Doubt          string `json:"doubt"`
	ExcludedFile   bool   `json:"excludedFile"`
	GeneratedRef   bool   `json:"generatedRef"`
	RenameUnsafe   bool   `json:"renameUnsafe"`
	KeptByAnExport bool   `json:"keptByAnExport"`
	Report         string `json:"report"`
	Fix            bool   `json:"fix"`
}

const leanVerdictInputs = 412

func (r leanVerdictRow) member() bool { return r.Kind == "method" || r.Kind == "field" }

// leanVerdictPkg is a package of the module, and the files beside it, as
// lines.
type leanVerdictPkg struct {
	name, dir, path string
	// header opens the package's file: package main needs a main.
	header                                  string
	src, examples, extTest, generated, excl []string
	// asm marks a package that holds an assembly file.
	asm bool
}

// leanVerdictPkgOf returns the package that holds a row. Rows share a
// package only where nothing a row writes reaches the others: a build-excluded
// file of the package, or one of another importing it, withholds every
// member's fix, so the members are split by both.
func leanVerdictPkgOf(r leanVerdictRow) (name, dir string) {
	switch r.Placement {
	case "notInternal":
		return "outer", "outer"
	case "mainPackage":
		return "main", "internal/cmd"
	case "nonGoFiles":
		return "asm", "internal/asm"
	}
	if !r.member() {
		return "values", "internal/values"
	}
	name = "members"
	if r.ExcludedFile {
		name += "excl"
	}
	if r.Doubt == "excludedName" {
		name += "doubt"
	}
	return name, "internal/" + name
}

// spell returns how a file of the subject's package, and one of another
// package that imports it as q, write row i's subject.
func (r leanVerdictRow) spell(i int, q string) string {
	subj := fmt.Sprintf("Subj%d", i)
	if q != "" {
		q += "."
	}
	switch r.Kind {
	case "type":
		return fmt.Sprintf("var _ %s%s", q, subj)
	case "method":
		return fmt.Sprintf("var _ = %sO%d.%s", q, i, subj)
	case "field":
		return fmt.Sprintf("var _ = %sO%d{}.%s", q, i, subj)
	}
	return fmt.Sprintf("var _ = %s%s", q, subj)
}

// TestShrinkAgreesWithLean holds declscope shrink's verdict on a declaration
// (skip, usedOutside, withheld, renamePlan, settle, Finding.TestOnly) to
// Shrink.Input.report and Shrink.Input.fix, on every row of
// Shrink.Input.table. Row i declares Subj<i>: a func, a type, or a method or
// field of O<i>. Its uses and blockers are real source in one module:
//
//   - spelled: user/user.go writes it; externalTestOnly: the package's
//     external test does; excludedQualified: a build-excluded file of
//     package x writes pkg.Subj<i>.
//   - exposed: outer/expose.go, outside internal/, hands out O<i>.
//   - satisfied: an interface of the package is assigned an O<i>.
//   - escapes: a func of the package returns a Subj<i> or O<i> as any.
//   - excludedName: a build-excluded file of package x holds an O<i>, or for
//     a declaration at package scope imports the package into its scope and
//     writes it.
//   - excludedFile: a build-excluded file of the package writes it;
//     generatedRef: a generated file does; renameUnsafe: subj<i> is declared
//     where the fix would put it; keptByAnExport: Keep<i>, which an example
//     function keeps, returns it.
func TestShrinkAgreesWithLean(t *testing.T) {
	rows := leanTable[leanVerdictRow](t, "shrink")
	if len(rows) != leanVerdictInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanVerdictInputs)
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
	const mod = "example.com/m/"
	pkgs := map[string]*leanVerdictPkg{}
	rowPkg := make([]*leanVerdictPkg, len(rows))
	userImports, userBody := map[string]bool{}, []string(nil)
	exposeImports, exposeBody := map[string]bool{}, []string(nil)
	seen := map[string]bool{}
	for i, r := range rows {
		key, _ := json.Marshal(r)
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		name, pdir := leanVerdictPkgOf(r)
		p := pkgs[pdir]
		if p == nil {
			p = &leanVerdictPkg{name: name, dir: pdir, path: mod + pdir}
			switch r.Placement {
			case "mainPackage":
				p.header = "func main() {}\n\n"
			case "nonGoFiles":
				p.asm = true
			}
			pkgs[pdir] = p
		}
		rowPkg[i] = p
		subj := fmt.Sprintf("Subj%d", i)
		low := fmt.Sprintf("subj%d", i)
		switch r.Kind {
		case "value":
			p.src = append(p.src, "func "+subj+"() {}")
		case "type":
			p.src = append(p.src, "type "+subj+" struct{}")
		case "method":
			p.src = append(p.src, fmt.Sprintf("type O%d struct{}", i), fmt.Sprintf("func (O%d) %s() {}", i, subj))
		case "field":
			fields := "\t" + subj + " int\n"
			if r.RenameUnsafe {
				fields += "\t" + low + " int\n"
			}
			p.src = append(p.src, fmt.Sprintf("type O%d struct {\n%s}", i, fields))
		default:
			t.Fatalf("row %s: unknown kind", key)
		}
		owner := fmt.Sprintf("O%d", i)
		if !r.member() {
			owner = subj
		}
		switch r.Outside {
		case "spelled":
			userImports[p.path] = true
			userBody = append(userBody, r.spell(i, p.name))
		case "externalTestOnly":
			p.extTest = append(p.extTest, r.spell(i, p.name))
		case "excludedQualified":
			write(fmt.Sprintf("x/qualified%d.go", i), fmt.Sprintf("//go:build never\n\npackage x\n\nimport %q\n\n%s\n", p.path, r.spell(i, p.name)))
		}
		if r.Exposed {
			exposeImports[p.path] = true
			exposeBody = append(exposeBody, fmt.Sprintf("func Expose%d() %s.O%d { panic(0) }", i, p.name, i))
		}
		if r.Satisfied {
			p.src = append(p.src, fmt.Sprintf("type need%d interface{ %s() }", i, subj), fmt.Sprintf("var _ need%d = O%d{}", i, i))
		}
		if r.Escapes {
			p.src = append(p.src, fmt.Sprintf("func escape%d() any { return %s{} }", i, owner))
		}
		if r.Doubt == "excludedName" {
			if r.member() {
				write(fmt.Sprintf("x/reaches%d.go", i), fmt.Sprintf("//go:build never\n\npackage x\n\nimport %q\n\nvar _ %s.O%d\n", p.path, p.name, i))
			} else {
				write(fmt.Sprintf("x/dot%d.go", i), fmt.Sprintf("//go:build never\n\npackage x\n\nimport . %q\n\n%s\n", p.path, r.spell(i, "")))
			}
		} else if r.Doubt != "none" {
			t.Fatalf("row %s: no source for the doubt", key)
		}
		if r.ExcludedFile {
			p.excl = append(p.excl, r.spell(i, ""))
		}
		if r.GeneratedRef {
			p.generated = append(p.generated, r.spell(i, ""))
		}
		if r.RenameUnsafe {
			switch r.Kind {
			case "method":
				p.src = append(p.src, fmt.Sprintf("func (O%d) %s() {}", i, low))
			case "field":
			default:
				p.src = append(p.src, "var "+low+" int")
			}
		}
		if r.KeptByAnExport {
			p.src = append(p.src, fmt.Sprintf("func Keep%d() %s { panic(0) }", i, subj))
			p.examples = append(p.examples, fmt.Sprintf("func ExampleKeep%d() {}", i))
		}
	}
	for _, p := range pkgs {
		write(filepath.Join(p.dir, p.name+".go"), "package "+p.name+"\n\n"+p.header+strings.Join(p.src, "\n\n")+"\n")
		if p.asm {
			write(filepath.Join(p.dir, "asm.s"), "")
		}
		if len(p.examples) > 0 {
			write(filepath.Join(p.dir, "example_test.go"), "package "+p.name+"\n\n"+strings.Join(p.examples, "\n\n")+"\n")
		}
		if len(p.extTest) > 0 {
			write(filepath.Join(p.dir, "ext_test.go"), leanShrinkGoFile("", p.name+"_test", map[string]bool{p.path: true}, p.extTest))
		}
		if len(p.generated) > 0 {
			write(filepath.Join(p.dir, "generated.go"), "// Code generated by hand. DO NOT EDIT.\n\npackage "+p.name+"\n\n"+strings.Join(p.generated, "\n")+"\n")
		}
		if len(p.excl) > 0 {
			write(filepath.Join(p.dir, "excluded.go"), "//go:build never\n\npackage "+p.name+"\n\n"+strings.Join(p.excl, "\n")+"\n")
		}
	}
	write("user/user.go", leanShrinkGoFile("", "user", userImports, userBody))
	write("outer/expose.go", leanShrinkGoFile("", "outer", exposeImports, exposeBody))

	res, err := shrink.Run(dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]map[string]shrink.Finding{}
	for _, f := range res.Findings {
		if byName[f.Package] == nil {
			byName[f.Package] = map[string]shrink.Finding{}
		}
		byName[f.Package][f.Name] = f
	}
	verdicts := map[string]int{}
	for i, r := range rows {
		p := rowPkg[i]
		f, reported := byName[p.path][fmt.Sprintf("Subj%d", i)]
		report := "silent"
		switch {
		case reported && f.TestOnly:
			report = "testOnly"
		case reported:
			report = "unused"
		}
		fix := reported && len(f.Fix) > 0
		if report != r.Report || fix != r.Fix {
			key, _ := json.Marshal(r)
			t.Errorf("row %d %s: Go reported %s with fix %v (withheld: %q), Lean %s with fix %v", i, key, report, fix, f.Withheld, r.Report, r.Fix)
		}
		verdicts[fmt.Sprintf("%s/%v", r.Report, r.Fix)]++
	}
	for _, v := range []string{"silent/false", "unused/true", "unused/false", "testOnly/false"} {
		if verdicts[v] == 0 {
			t.Errorf("no row was %s: the table misses a verdict", v)
		}
	}
}
