//go:build leanmodel

// The test here holds ignore.go's report of an unused ignore, beside files
// the pass cannot read, to the Lean model.
//
//declscope:namespace ignore

package internal

import (
	"encoding/json"
	"testing"

	"github.com/mpyw/declscope/internal/rule"
)

// leanIgnoreUnseenFile is one constrained file of an UnusedIgnoreUnseen.table row.
type leanIgnoreUnseenFile struct {
	Name      string `json:"name"`
	TypeName  string `json:"typeName"`
	Container string `json:"container"`
}

// leanIgnoreUnseenRun is the verdict of one configuration: which constrained
// files it reads.
type leanIgnoreUnseenRun struct {
	Reads  [2]bool `json:"reads"`
	Unused bool    `json:"unused"`
}

// leanIgnoreUnseenRow is one row of UnusedIgnoreUnseen.table with its verdicts.
type leanIgnoreUnseenRow struct {
	Rule         string                 `json:"rule"`
	IsField      bool                   `json:"isField"`
	SeenCrossing bool                   `json:"seenCrossing"`
	OtherFires   bool                   `json:"otherFires"`
	Files        []leanIgnoreUnseenFile `json:"files"`
	Runs         []leanIgnoreUnseenRun  `json:"runs"`
}

const leanIgnoreUnseenInputs = 2*49 + 2*9 + 2*9 + 2*9

// leanIgnoreUnseenConstrained names the two constrained files and their tags.
var leanIgnoreUnseenConstrained = [2]string{"one", "two"}

// leanIgnoreUnseenDecl writes decl.go: the declaration and its ignore, with the
// ignore's line marked. A field is x of item, beside y, and item has an
// alias and a slice type. The other declaration is the function helper, or
// declHelper where the qualify finding must not fire.
func leanIgnoreUnseenDecl(r leanIgnoreUnseenRow, helper string) *leanSource {
	var s leanSource
	s.add("package p")
	s.add("")
	switch {
	case r.IsField:
		s.add("type item struct {")
		s.mark("ignore", "\t//declscope:ignore boundary")
		s.add("\tx int")
		s.add("\ty int")
		s.add("}")
		s.add("")
		s.add("type alias = item")
		s.add("")
		s.add("type items []item")
		s.add("")
		s.add("func mk() item { return item{} }")
		return &s
	case r.Rule == "surplus":
		s.add("//declscope:shared")
		s.mark("ignore", "//declscope:ignore surplus")
	case r.Rule == "other":
		s.mark("ignore", "//declscope:ignore qualify")
	default:
		s.mark("ignore", "//declscope:ignore boundary")
	}
	s.add("func " + helper + "() int { return 1 }")
	return &s
}

// leanIgnoreUnseenUses writes the body of a function that does with the
// declaration what the file does. A name written without crossing is a local
// of that name, or a type named where no literal fills the field. The type
// name is item in one file and alias in the other, so that both readings of
// a type name are asked.
func leanIgnoreUnseenUses(r leanIgnoreUnseenRow, f leanIgnoreUnseenFile, helper, typeName string) []string {
	var body []string
	name, crossing := helper, helper+"()"
	if r.IsField {
		name, crossing = "x", "mk().x"
	}
	switch f.Name {
	case "written":
		body = append(body, name+" := 0", "_ = "+name)
	case "crosses":
		body = append(body, "_ = "+crossing)
	}
	switch f.TypeName {
	case "written":
		body = append(body, "var _ "+typeName)
	case "crosses":
		body = append(body, "_ = "+typeName+"{1, 2}")
	}
	switch f.Container {
	case "written":
		body = append(body, "var _ items")
	case "crosses":
		body = append(body, "_ = items{{1, 2}}")
	}
	return body
}

// leanIgnoreUnseenFunc wraps a body in a function of its own file.
func leanIgnoreUnseenFunc(header, fn string, body []string) string {
	src := header + "package p\n"
	if len(body) == 0 {
		return src
	}
	src += "\nfunc " + fn + "() {\n"
	for _, line := range body {
		src += "\t" + line + "\n"
	}
	return src + "}\n"
}

// TestIgnoreUnseenAgreesWithLean holds the unused-ignore report
// (reportUnusedIgnores, with ignoreMayCrossUnseen and
// surplusBlindOnlyToExcluded) to UnusedIgnoreUnseen.unused, in every
// configuration of each row. decl.go declares the declaration, user.go is
// read by every configuration and crosses into it or not, and one.go and
// two.go are behind the tags one and two. A configuration reads the ones it
// builds, and leaves the others in the folder, where unseen reads them for
// their names.
func TestIgnoreUnseenAgreesWithLean(t *testing.T) {
	rows := leanTable[leanIgnoreUnseenRow](t, "ignore-unseen")
	if len(rows) != leanIgnoreUnseenInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanIgnoreUnseenInputs)
	}
	seen := make(map[string]bool)
	unused := map[bool]int{}
	dir := t.TempDir()
	for _, r := range rows {
		key, _ := json.Marshal(r)
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		if len(r.Files) != 2 || len(r.Runs) != 4 {
			t.Fatalf("row %s: want two constrained files and four runs", key)
		}
		helper := "helper"
		if r.Rule == "other" && !r.OtherFires {
			helper = "declHelper"
		}
		decl := leanIgnoreUnseenDecl(r, helper)
		var userBody []string
		if r.SeenCrossing {
			userBody = leanIgnoreUnseenUses(r, leanIgnoreUnseenFile{Name: "crosses", TypeName: "none", Container: "none"}, helper, "item")
		}
		files := map[string]string{
			"decl.go": decl.text(),
			"user.go": leanIgnoreUnseenFunc("", "userUse", userBody),
		}
		for i, f := range r.Files {
			tag := leanIgnoreUnseenConstrained[i]
			typeName := []string{"item", "alias"}[i]
			files[tag+".go"] = leanIgnoreUnseenFunc("//go:build "+tag+"\n\n", tag+"Use", leanIgnoreUnseenUses(r, f, helper, typeName))
		}
		opts := DefaultOptions()
		opts.Qualify = rule.QualifyModeAlways
		for _, run := range r.Runs {
			variant := []string{"decl.go", "user.go"}
			for i, reads := range run.Reads {
				if reads {
					variant = append(variant, leanIgnoreUnseenConstrained[i]+".go")
				}
			}
			diags := leanAnalyze(t, dir, files, variant, opts)
			if got, _ := diags.at(string(rule.Unused), decl.marks["ignore"]); got != run.Unused {
				t.Errorf("row %s, reading %v: Go reported the ignore unused %v, Lean %v\n%s\n%s\n%s", key, run.Reads, got, run.Unused,
					files["decl.go"], files["one.go"], files["two.go"])
			}
			unused[run.Unused]++
		}
	}
	if unused[true] == 0 || unused[false] == 0 {
		t.Errorf("%d runs reported the ignore unused and %d not: want both", unused[true], unused[false])
	}
}
