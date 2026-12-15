import Declscope

-- verify.sh reads what these print: each theorem may rest only on Lean's
-- standard axioms. Regenerate the list with ./theorems.sh.

#print axioms Declscope.BoundaryOff.boundary_ignores_surplusOff
#print axioms Declscope.BoundaryOff.coupled_rule_rejected
#print axioms Declscope.BoundaryOff.no_contradictory_advice
#print axioms Declscope.BoundaryOff.surplus_ignores_boundaryOff
#print axioms Declscope.Config.empty_clears_rule_rejected
#print axioms Declscope.Config.nearest_file_rule_rejected
#print axioms Declscope.Config.nearest_stating_file_wins
#print axioms Declscope.Config.replaced_map_rule_rejected
#print axioms Declscope.Config.unstated_file_transparent
#print axioms Declscope.Config.vocabulary_per_namespace
#print axioms Declscope.Filter.another_omit_never_admits
#print axioms Declscope.Filter.another_only_never_rejects
#print axioms Declscope.Filter.cancelled_blames_an_only_above
#print axioms Declscope.Filter.chain_is_each_level
#print axioms Declscope.Filter.empty_only_rule_rejected
#print axioms Declscope.Filter.replacing_only_rule_rejected
#print axioms Declscope.Naming.applies_ignores_name
#print axioms Declscope.Naming.exported_widens
#print axioms Declscope.Naming.fires_applies
#print axioms Declscope.Naming.fixSwitch_reads_only_fixOffered
#print axioms Declscope.Naming.mode_widens
#print axioms Declscope.Naming.nonTest_ignores_testFiles
#print axioms Declscope.Naming.nonTestCount_rule_rejected
#print axioms Declscope.Naming.prefix_rule_rejected
#print axioms Declscope.Naming.rename_settles
#print axioms Declscope.Naming.silent
#print axioms Declscope.Naming.test_ignores_nonTestCount
#print axioms Declscope.Naming.testFile_widens
#print axioms Declscope.Naming.withTestsCount_rule_rejected
#print axioms Declscope.Scope.authored_directives_stay_bound
#print axioms Declscope.Scope.boundAt_names_the_decider
#print axioms Declscope.Scope.each_level_is_read
#print axioms Declscope.Scope.exported_ignores_default
#print axioms Declscope.Scope.fix_settles_and_binds
#print axioms Declscope.Scope.inserted_directives_bind
#print axioms Declscope.Scope.member_fix_never_beside_type_fix
#print axioms Declscope.Scope.members_settle
#print axioms Declscope.Scope.nearest_decides_alone
#print axioms Declscope.Scope.no_new_boundary
#print axioms Declscope.Scope.no_new_strict_surplus
#print axioms Declscope.Scope.private_never_removes_report
#print axioms Declscope.Scope.stated_level_fix_rejected
#print axioms Declscope.Scope.unbound_guard_rejected
#print axioms Declscope.Scope.undeferred_partial_rule_rejected
#print axioms Declscope.Scope.unreached_level_unread
#print axioms Declscope.Scope.unstated_takes_default
#print axioms Declscope.Scope.unsubsumed_rule_rejected
