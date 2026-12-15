package internal

import (
	"fmt"
	"testing"

	"github.com/mpyw/declscope/internal/rule"
)

// TestFindingRuleIndependence pins that rules.boundary and rules.surplus are
// independent of each other and of rules.naming.qualify, and that turning
// rules.boundary off allows strict unused to delete a redundant private
// directive on a crossing declaration because no boundary report exists to
// move.
func TestFindingRuleIndependence(t *testing.T) {
	var user fixtureSource
	user.add("package p")
	user.add("")
	user.mark("crossing", "func crossUser() int { return 1 }")
	user.add("")
	user.mark("surplus", "//declscope:shared")
	user.add("func sharedUser() int { return 2 }")
	user.add("")
	user.mark("redundantPrivate", "//declscope:private")
	user.add("func lockedUser() int { return 3 }")
	user.add("")
	user.mark("unqualified", "func helper() int { return 4 }")

	files := map[string]string{
		"user.go":  user.text(),
		"order.go": "package p\n\nvar _ = crossUser() + lockedUser()\n",
	}
	variant := []string{"order.go", "user.go"}
	dir := t.TempDir()

	for _, bMode := range []rule.BoundaryMode{rule.BoundaryModeOn, rule.BoundaryModeOff} {
		for _, sMode := range []rule.SurplusMode{rule.SurplusModeOff, rule.SurplusModeLoose, rule.SurplusModeStrict} {
			name := fmt.Sprintf("boundary=%s/surplus=%s", bMode, sMode)
			t.Run(name, func(t *testing.T) {
				opts := DefaultOptions()
				opts.Boundary = bMode
				opts.Surplus = sMode
				opts.Unused = rule.UnusedModeStrict
				opts.Qualify = rule.QualifyModeAlways

				diags := fixtureAnalyze(t, dir, files, variant, opts)

				wantBoundary := bMode == rule.BoundaryModeOn
				if got, _ := diags.at(string(rule.Boundary), user.marks["crossing"]); got != wantBoundary {
					t.Errorf("boundary on crossUser = %v, want %v", got, wantBoundary)
				}

				wantSurplus := sMode != rule.SurplusModeOff
				if got, _ := diags.at(string(rule.Surplus), user.marks["surplus"]); got != wantSurplus {
					t.Errorf("surplus on sharedUser = %v, want %v", got, wantSurplus)
				}

				// The redundant //declscope:private on lockedUser is reported
				// either way; its deletion is withheld only while boundary
				// reports the crossing.
				gotUnused, gotFix := diags.at(string(rule.Unused), user.marks["redundantPrivate"])
				wantFix := bMode == rule.BoundaryModeOff
				if !gotUnused || gotFix != wantFix {
					t.Errorf("unused on lockedUser = (reported=%v, fix=%v), want (true, %v)", gotUnused, gotFix, wantFix)
				}

				// Qualify reads neither boundary nor surplus.
				if got, _ := diags.at(string(rule.Qualify), user.marks["unqualified"]); !got {
					t.Errorf("qualify on helper = false, want true")
				}
			})
		}
	}
}
