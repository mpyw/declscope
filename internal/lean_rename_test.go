//go:build leanmodel

// The test here holds rename.go's selection and method-set guard
// (selectionsFree, through safeToRename) to the Lean model RenameSelections.
// It needs DECLSCOPE_LEAN_MODEL set to the built declscopemodel binary
// (cd proof && lake build). A missing binary fails the test: a differential
// test that skips proves nothing.
//
//declscope:namespace rename

package internal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"go/types"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// leanRenameTable runs declscopemodel and decodes one row per line.
func leanRenameTable[R any](t *testing.T, table string) []R {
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

// leanRenameSource joins lines into a file of package p.
func leanRenameSource(lines ...string) string {
	return "package p\n\n" + strings.Join(lines, "\n") + "\n"
}

// leanRenameVerdicts counts the rows a test offered and withheld, so that a
// test whose rows all agree one way fails.
func leanRenameVerdicts(t *testing.T, offered map[bool]int) {
	t.Helper()
	if offered[true] == 0 || offered[false] == 0 {
		t.Errorf("%d rows offered and %d withheld: want both", offered[true], offered[false])
	}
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
	rows := leanRenameTable[leanRenameSelectionsRow](t, "rename-selections")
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
		files := map[string]string{"a.go": leanRenameSource(lines...)}
		pass := fixturePass(t, dir, files, []string{"a.go"})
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
