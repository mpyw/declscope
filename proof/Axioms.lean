import Declscope

-- verify.sh reads what these print: each theorem may rest only on Lean's
-- standard axioms. Regenerate the list with ./theorems.sh.

#print axioms Declscope.BoundaryOff.boundary_ignores_surplusOff
#print axioms Declscope.BoundaryOff.coupled_rule_rejected
#print axioms Declscope.BoundaryOff.no_contradictory_advice
#print axioms Declscope.BoundaryOff.surplus_ignores_boundaryOff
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
