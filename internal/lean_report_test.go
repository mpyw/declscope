//go:build leanmodel

// The test here holds the fix a member's boundary finding carries, as the
// report writes it, to the Lean model.
//
//declscope:namespace report

package internal

import (
	"go/types"
	"testing"

	"golang.org/x/tools/go/analysis"

	"github.com/mpyw/declscope/internal/rule"
)

// leanReportMemberRow is one row of Scope.Run.memberTable with its verdict.
type leanReportMemberRow struct {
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

const leanReportMemberInputs = 2 * 2 * 2 * 2 * 3 * 3 * 3 * 2 * 3

func TestMemberFixAgreesWithLean(t *testing.T) {
	rows := leanTable[leanReportMemberRow](t, "member")
	if len(rows) != leanReportMemberInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanReportMemberInputs)
	}
	seen := make(map[leanReportMemberRow]bool)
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
			c, typ, mts := leanCollectType(opts, r.TypeExported, r.TypeOwn, r.Block, r.File, []leanCollectMember{{exported: r.Exported, own: r.Own}}, asInterface)
			leanUnseen(c, r.Pass == "partial")
			widened := map[types.Object]bool{typ.obj: r.Widened}
			m := mts[0]
			got := leanFindingFixOffered(c, opts, m) && !c.subsumedByReport(&analysis.Pass{}, m, finding{rule: rule.Boundary}, widened)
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
