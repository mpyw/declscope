import Declscope

-- verify.sh reads what these print: each theorem may rest only on Lean's
-- standard axioms. Regenerate the list with ./theorems.sh.

#print axioms Declscope.RenameSelections.asked_new_embedded_rule_rejected
#print axioms Declscope.RenameSelections.asked_new_method_rule_rejected
#print axioms Declscope.RenameSelections.asked_old_embedded_rule_rejected
#print axioms Declscope.RenameSelections.asked_old_method_rule_rejected
#print axioms Declscope.RenameSelections.deeper_new_rule_rejected
#print axioms Declscope.RenameSelections.embedder_rule_rejected
#print axioms Declscope.RenameSelections.guard_sound
#print axioms Declscope.ShrinkClaim.all_standing_loses_rule_rejected
#print axioms Declscope.ShrinkClaim.applied_never_share_a_name
#print axioms Declscope.ShrinkClaim.claims_end
#print axioms Declscope.ShrinkClaim.no_release_rule_rejected
#print axioms Declscope.ShrinkClaim.release_twice_rule_rejected
#print axioms Declscope.ShrinkClaim.row_clash_symm
#print axioms Declscope.ShrinkClaim.second_run_agrees
#print axioms Declscope.ShrinkClaim.second_run_keeps_losers
#print axioms Declscope.ShrinkSettle.count_lt_of_sub
#print axioms Declscope.ShrinkSettle.fixed_root_rule_rejected
#print axioms Declscope.ShrinkSettle.follow_fixed_member_rule_rejected
#print axioms Declscope.ShrinkSettle.getAt_tab
#print axioms Declscope.ShrinkSettle.merged_sets_rule_rejected
#print axioms Declscope.ShrinkSettle.nothing_hands_out_a_fixed_type
#print axioms Declscope.ShrinkSettle.reach_iff_reachable
#print axioms Declscope.ShrinkSettle.reach_mono_roots
#print axioms Declscope.ShrinkSettle.second_run_fixes_nothing
#print axioms Declscope.ShrinkSettle.sets_stay_whole
#print axioms Declscope.ShrinkSettle.settle_closed
#print axioms Declscope.ShrinkSettle.settle_greatest
#print axioms Declscope.ShrinkSettle.settle_tight
#print axioms Declscope.ShrinkSettle.settleL_eq
#print axioms Declscope.ShrinkSettle.settleL_sub
#print axioms Declscope.ShrinkSettle.sibling_hold_rule_rejected
#print axioms Declscope.ShrinkSettle.strict_steps_bound
#print axioms Declscope.ShrinkSettle.strict_steps_eq_settle
#print axioms Declscope.ShrinkSettle.takenOut_anti
#print axioms Declscope.ShrinkSettle.valid_steps_eq_settle
