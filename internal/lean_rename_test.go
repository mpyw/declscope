//go:build leanmodel

// The tests here hold rename.go's guards to the Lean models of the rename:
// RenameGuarded, RenameReach, RenameSelections and RenameReserved. Each writes
// a row as Go source, type-checks it as a driver would, builds the collection
// (leanCollection) and asks safeToRename, or renameFix in order, what the
// model says.
//
//declscope:namespace rename

package internal

import (
	"encoding/json"
	"fmt"
	"go/types"
	"slices"
	"strings"
	"testing"
)

// leanRenameSource joins lines into a file of package p.
func leanRenameSource(header string, lines ...string) string {
	return header + "package p\n\n" + strings.Join(lines, "\n") + "\n"
}

// leanRenameVerdicts counts the rows a test offered and withheld, so that a
// test whose rows all agree one way fails.
func leanRenameVerdicts(t *testing.T, offered map[bool]int) {
	t.Helper()
	if offered[true] == 0 || offered[false] == 0 {
		t.Errorf("%d rows offered and %d withheld: want both", offered[true], offered[false])
	}
}

// leanRenameGuardedRow is one row of RenameGuarded.Row.all with its verdict.
type leanRenameGuardedRow struct {
	NewPredeclared bool       `json:"newPredeclared"`
	Decls          []string   `json:"decls"`
	Imports        [][]string `json:"imports"`
	Ref            *struct {
		File   int      `json:"file"`
		Locals []string `json:"locals"`
	} `json:"ref"`
	Offered bool `json:"offered"`
}

const leanRenameGuardedInputs = 850

// TestRenameGuardedAgreesWithLean holds safeToRename's scope checks to
// RenameGuarded.guard. The declaration is var stale in a.go. A predeclared new
// name is true, and any other is fresh. An import binds its name to unsafe, which needs no importer, in
// the file the row says, and a use of it keeps the file compiling. The
// reference is a function that declares its locals first.
func TestRenameGuardedAgreesWithLean(t *testing.T) {
	rows := leanTable[leanRenameGuardedRow](t, "rename-guarded")
	if len(rows) != leanRenameGuardedInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanRenameGuardedInputs)
	}
	seen := make(map[string]bool)
	offered := map[bool]int{}
	dir := t.TempDir()
	for _, r := range rows {
		key, _ := json.Marshal(r)
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		spell := map[string]string{"old": "stale", "new": "fresh", "other": "other"}
		if r.NewPredeclared {
			spell["new"] = "true"
		}
		lines := [][]string{{"var stale = 0"}, nil}
		for _, n := range r.Decls {
			lines[0] = append(lines[0], fmt.Sprintf("var %s = 0", spell[n]))
		}
		for f, imports := range r.Imports {
			for _, n := range imports {
				lines[f] = append([]string{fmt.Sprintf("import %s %q", spell[n], "unsafe")}, lines[f]...)
				lines[f] = append(lines[f], fmt.Sprintf("var _ = %s.Sizeof(0)", spell[n]))
			}
		}
		if r.Ref != nil {
			body := []string{"func useStale() {"}
			for _, n := range r.Ref.Locals {
				body = append(body, fmt.Sprintf("\t%s := 0", spell[n]))
			}
			for _, n := range r.Ref.Locals {
				body = append(body, fmt.Sprintf("\t_ = %s", spell[n]))
			}
			body = append(body, "\t_ = stale", "}")
			lines[r.Ref.File] = append(lines[r.Ref.File], body...)
		}
		files := map[string]string{
			"a.go": leanRenameSource("", lines[0]...),
			"b.go": leanRenameSource("", lines[1]...),
		}
		pass := leanPass(t, dir, files, []string{"a.go", "b.go"})
		c := leanCollection(pass)
		target := c.byObj[pass.Pkg.Scope().Lookup("stale")]
		if target == nil {
			t.Fatalf("row %s: stale is no target", key)
		}
		if got := c.safeToRename(pass, target, spell["new"]); got != r.Offered {
			t.Errorf("row %s: Go offered %v, Lean %v\n%s\n%s", key, got, r.Offered, files["a.go"], files["b.go"])
		}
		offered[r.Offered]++
	}
	leanRenameVerdicts(t, offered)
}

// leanRenameReachFile is one file of a RenameReach.table row.
type leanRenameReachFile struct {
	Kind        string `json:"kind"`
	WritesOld   bool   `json:"writesOld"`
	DeclaresNew bool   `json:"declaresNew"`
	LinksOld    bool   `json:"linksOld"`
}

// leanRenameReachRow is one row of RenameReach.table with its verdict.
type leanRenameReachRow struct {
	Files   []leanRenameReachFile `json:"files"`
	Offered bool                  `json:"offered"`
}

const leanRenameReachInputs = 80

// leanRenameReachLines writes what a file writes of the two names.
func leanRenameReachLines(f leanRenameReachFile) []string {
	var lines []string
	if f.WritesOld {
		lines = append(lines, "var _ = stale")
	}
	if f.DeclaresNew {
		lines = append(lines, "var fresh = 0")
	}
	if f.LinksOld {
		lines = append(lines, "//go:linkname stale example.com/q.stale")
	}
	return lines
}

// TestRenameReachAgreesWithLean holds safeToRename's file checks to
// RenameReach.guard. The declaration is func stale in a.go, which refers to
// it. The other file is b.go in the pass, b.go marked generated, b_test.go
// left out of the pass, b_other.go behind //go:build ignore and left out, or
// b.s.
func TestRenameReachAgreesWithLean(t *testing.T) {
	rows := leanTable[leanRenameReachRow](t, "rename-reach")
	if len(rows) != leanRenameReachInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanRenameReachInputs)
	}
	offered := map[bool]int{}
	dir := t.TempDir()
	for _, r := range rows {
		key, _ := json.Marshal(r)
		if len(r.Files) != 2 || r.Files[0].Kind != "rewritten" {
			t.Fatalf("row %s: want the declaration's file and one other", key)
		}
		decl, other := r.Files[0], r.Files[1]
		files := map[string]string{
			"a.go": leanRenameSource("", append([]string{"func stale() {}"}, leanRenameReachLines(decl)...)...),
		}
		variant := []string{"a.go"}
		body := leanRenameReachLines(other)
		switch other.Kind {
		case "rewritten":
			files["b.go"] = leanRenameSource("", body...)
			variant = append(variant, "b.go")
		case "uncollected":
			files["b.go"] = leanRenameSource("// Code generated by lean. DO NOT EDIT.\n\n", body...)
			variant = append(variant, "b.go")
		case "unseenTest":
			files["b_test.go"] = leanRenameSource("", body...)
		case "buildExcluded":
			files["b_other.go"] = leanRenameSource("//go:build ignore\n\n", body...)
		case "nonGo":
			files["b.s"] = "TEXT ·stale(SB),0,$0-0\n\tRET\n"
		default:
			t.Fatalf("row %s: no file of kind %s", key, other.Kind)
		}
		pass := leanPass(t, dir, files, variant)
		c := leanCollection(pass)
		target := c.byObj[pass.Pkg.Scope().Lookup("stale")]
		if target == nil {
			t.Fatalf("row %s: stale is no target", key)
		}
		if got := c.safeToRename(pass, target, "fresh"); got != r.Offered {
			t.Errorf("row %s: Go offered %v, Lean %v", key, got, r.Offered)
		}
		offered[r.Offered]++
	}
	leanRenameVerdicts(t, offered)
}

// leanRenameMember is a member a RenameSelections row declares on a type.
type leanRenameMember struct {
	Place    string `json:"place"`
	IsMethod bool   `json:"isMethod"`
}

// leanRenameSelectionsRow is one row of RenameSelections.Row.all with its
// verdict.
type leanRenameSelectionsRow struct {
	Kind      string            `json:"kind"`
	Place     string            `json:"place"`
	NewMember *leanRenameMember `json:"newMember"`
	OldMember *leanRenameMember `json:"oldMember"`
	AsksOld   bool              `json:"asksOld"`
	AsksNew   bool              `json:"asksNew"`
	Offered   bool              `json:"offered"`
}

const leanRenameSelectionsInputs = 1008

// TestRenameSelectionsAgreesWithLean holds selectionsFree, through
// safeToRename, to RenameSelections.guard. The types are h, which embeds e1
// and f1, and e1, which embeds e2. A method stale is declared on its type, or
// the type stale is embedded in it. Each member of the new name or the old
// one is a field of type int or a method. No value is converted to an
// interface and no name is exported, so no other check withholds the rename.
func TestRenameSelectionsAgreesWithLean(t *testing.T) {
	rows := leanTable[leanRenameSelectionsRow](t, "rename-selections")
	if len(rows) != leanRenameSelectionsInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanRenameSelectionsInputs)
	}
	seen := make(map[string]bool)
	offered := map[bool]int{}
	dir := t.TempDir()
	for _, r := range rows {
		key, _ := json.Marshal(r)
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		fields := map[string][]string{"h": {"e1", "f1"}, "e1": {"e2"}, "f1": nil, "e2": nil}
		var lines []string
		declare := func(place, name string, isMethod bool) {
			if isMethod {
				lines = append(lines, fmt.Sprintf("func (%s) %s() {}", place, name))
			} else {
				fields[place] = append(fields[place], name+" int")
			}
		}
		if r.Kind == "method" {
			declare(r.Place, "stale", true)
		} else {
			fields[r.Place] = append(fields[r.Place], "stale")
			lines = append(lines, "type stale struct{}")
		}
		if m := r.NewMember; m != nil {
			declare(m.Place, "fresh", m.IsMethod)
		}
		if m := r.OldMember; m != nil {
			declare(m.Place, "stale", m.IsMethod)
		}
		if r.AsksOld {
			lines = append(lines, "type iStale interface{ stale() }")
		}
		if r.AsksNew {
			lines = append(lines, "type iFresh interface{ fresh() }")
		}
		for _, place := range []string{"h", "e1", "f1", "e2"} {
			lines = append(lines, fmt.Sprintf("type %s struct {", place))
			for _, f := range fields[place] {
				lines = append(lines, "\t"+f)
			}
			lines = append(lines, "}")
		}
		files := map[string]string{"a.go": leanRenameSource("", lines...)}
		pass := leanPass(t, dir, files, []string{"a.go"})
		c := leanCollection(pass)
		var member *target
		for _, tg := range c.targets {
			switch obj := tg.obj.(type) {
			case *types.Func:
				recv := obj.Signature().Recv()
				if r.Kind == "method" && obj.Name() == "stale" && recv != nil && namedOriginForRename(recv.Type()).Obj().Name() == r.Place {
					member = tg
				}
			case *types.TypeName:
				if r.Kind == "embedded" && obj.Name() == "stale" {
					member = tg
				}
			}
		}
		if member == nil {
			t.Fatalf("row %s: the renamed member is no target\n%s", key, files["a.go"])
		}
		if got := c.safeToRename(pass, member, "fresh"); got != r.Offered {
			t.Errorf("row %s: Go offered %v, Lean %v\n%s", key, got, r.Offered, files["a.go"])
		}
		offered[r.Offered]++
	}
	leanRenameVerdicts(t, offered)
}

// leanRenameReservedRow is one row of RenameReserved.Row.all with the names
// the model ends with.
type leanRenameReservedRow struct {
	First  [2]string  `json:"first"`
	Second [2]*string `json:"second"`
	Names  [3]string  `json:"names"`
}

const leanRenameReservedInputs = 900

// TestRenameReservedAgreesWithLean holds renameFix's reservation to
// RenameReserved.run. The package declares a, b and c. a and then b ask
// renameFix for their first name, and for the second only when the first is
// withheld, as qualifyFinding does. Each row starts from no reservation.
func TestRenameReservedAgreesWithLean(t *testing.T) {
	rows := leanTable[leanRenameReservedRow](t, "rename-reserved")
	if len(rows) != leanRenameReservedInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanRenameReservedInputs)
	}
	files := map[string]string{"a.go": leanRenameSource("", "var a = 0", "var b = 0", "var c = 0", "var _ = a + b + c")}
	pass := leanPass(t, t.TempDir(), files, []string{"a.go"})
	c := leanCollection(pass)
	decls := []string{"a", "b", "c"}
	targets := make([]*target, len(decls))
	for i, name := range decls {
		targets[i] = c.byObj[pass.Pkg.Scope().Lookup(name)]
	}
	renamed := map[bool]int{}
	for _, r := range rows {
		key, _ := json.Marshal(r)
		c.rename = nil
		got := slices.Clone(decls)
		for i := range 2 {
			_, ok := c.renameFix(pass, targets[i], r.First[i], "")
			if ok {
				got[i] = r.First[i]
			} else if s := r.Second[i]; s != nil && *s != r.First[i] {
				if _, ok := c.renameFix(pass, targets[i], *s, ""); ok {
					got[i] = *s
				}
			}
		}
		if !slices.Equal(got, r.Names[:]) {
			t.Errorf("row %s: Go named the declarations %v, Lean %v", key, got, r.Names)
		}
		renamed[got[0] != "a" && got[1] != "b"]++
	}
	leanRenameVerdicts(t, renamed)
}
