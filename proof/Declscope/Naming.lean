/-!
# The naming rule

A port of the naming rule's verdict: `qualifyFindingFires` and `qualifyFindingApplies`
in `internal/finding.go`, with `QualifyMode.Applies` in `internal/rule/mode.go`. It replaces
the retired spec `naming_rules`, whose prose explains the rule.

A declaration must carry its namespace somewhere in its name. The rule asks it to only
where the mode requires it, and only of what the rule reaches.

What the model leaves out:

- The name is not a string. `InName` says where the namespace sits in it, which is the
  answer of `namespace.Contains` and of the `rules.naming.vocabulary` words together.
  The Go tests in `internal/namespace` check `Contains`.
- The namespace counts are not numbers. `manyNonTest` and `manyWithTests` say whether
  the count is above one, which is all `QualifyMode.Applies` reads. The count with the
  test files reads the same files and more, so it is never the smaller one
  (`Input.Valid`). That is a fact about `internal/collect.go`, stated here and not
  proved.
- The rename guard (`safeToRename` in `internal/rename.go`) is one Boolean,
  `guardPasses`. What it checks is the subject of the `rename_*` specs.

The `leanmodel` test `TestNamingAgreesWithLean` holds `qualifyFindingFires` and
`qualifyFindingApplies` to `Input.fires` and `Input.applies` on every valid input, and
under every value of `rules.boundary` and `rules.surplus`.
-/

namespace Declscope.Naming

/-- `rules.naming.qualify`. -/
inductive Qualify where
  | never
  | onDemand
  | always
  deriving DecidableEq, Repr

/-- What the rule reaches depends on where the declaration is read from.
`packageLevelDecl` is a package-level declaration that is neither a method nor a
`toolchainFunc`. A `toolchainFunc` is a function the toolchain finds by its name: func
main in package main, or a test, benchmark, fuzz target or example in a _test.go file
(`target.namedByToolchain`). A `member` is a struct field or an interface method. A
method is `colocatedMethod` when its receiver's type is in the same namespace, or is a type
the pass did not index, and `foreignMethod` otherwise (`target.foreignMethod`). -/
inductive Kind where
  | packageLevelDecl
  | toolchainFunc
  | member
  | colocatedMethod
  | foreignMethod
  deriving DecidableEq, Repr

/-- Where the namespace sits in the name. Only `absent` can be reported. The other three
are kept apart so that the differential test realizes each with its own name. -/
inductive InName where
  | absent
  | inside
  | atStart
  | equal
  deriving DecidableEq, Repr

/-- Everything the verdict may read, and the switches it must not. -/
structure Input where
  /-- `rules.naming.qualify`. -/
  mode : Qualify
  /-- `rules.naming.exported`. -/
  namingExported : Bool
  /-- Whether the non-test files of the pass declare a second namespace. -/
  manyNonTest : Bool
  /-- Whether all files of the pass, the _test.go files included, declare a second
  namespace. -/
  manyWithTests : Bool
  /-- Whether the declaration is in a _test.go file. -/
  inTestFile : Bool
  kind : Kind
  exported : Bool
  /-- `namespace.CanPrefix`: an identifier can start with the namespace and stay
  exported. -/
  canPrefix : Bool
  /-- The file is marked //declscope:core. -/
  isCore : Bool
  inName : InName
  /-- The rename guard passes. -/
  guardPasses : Bool
  /-- `rules.naming.fix`. -/
  fixOn : Bool
  deriving DecidableEq, Repr

/-- The count with the test files is never the smaller (`internal/collect.go`). -/
def Input.Valid (i : Input) : Prop := i.manyNonTest = true → i.manyWithTests = true

/-- `namespacesForFinding`: a non-test declaration counts the non-test files alone, a
test declaration counts every file of the pass (#443). -/
def Input.many (i : Input) : Bool := if i.inTestFile then i.manyWithTests else i.manyNonTest

/-- `QualifyMode.Applies`. -/
def Qualify.applies : Qualify → Bool → Bool
  | .always, _ => true
  | .onDemand, many => many
  | .never, _ => false

/-- The kinds `qualifyFindingReaches` and `namedByToolchain` leave to the rule. -/
def Kind.reached : Kind → Bool
  | .packageLevelDecl => true
  | .foreignMethod => true
  | _ => false

/-- `qualifyFindingReaches`, `namespace.CanPrefix` and `namedByToolchain`. -/
def Input.reaches (i : Input) : Bool :=
  i.kind.reached && i.canPrefix && !i.isCore && (!i.exported || i.namingExported)

/-- `qualifyFindingApplies`: the rule asks something of the declaration. The survey
divides by it. -/
def Input.applies (i : Input) : Bool := i.reaches && i.mode.applies i.many

/-- `qualifyFindingFires`: the rule reports the declaration. -/
def Input.fires (i : Input) : Bool := i.applies && i.inName == .absent

/-- Whether the guard allows the rename. `names[].fixable` of declscope inspect reports
it. An exported name is never renamed, since its uses outside the package are not seen. -/
def Input.fixable (i : Input) : Bool := !i.exported && i.guardPasses

/-- What -fix applies: the guarded rename, only under `rules.naming.fix`. -/
def Input.fixOffered (i : Input) : Bool := i.fixOn && i.fixable

/-! ## What the verdicts do not read -/

/-- `rules.naming.fix` decides only whether -fix applies the rename. The report and the
guard's answer stand either way. -/
theorem fixSwitch_reads_only_fixOffered (i : Input) (b : Bool) :
    ({ i with fixOn := b }).fires = i.fires ∧ ({ i with fixOn := b }).applies = i.applies ∧
      ({ i with fixOn := b }).fixable = i.fixable := by
  simp [Input.fires, Input.applies, Input.reaches, Input.many, Input.fixable]

/-- A declaration in a non-test file does not read the test files. Adding
helpers_test.go beside user.go never changes what user.go is asked. -/
theorem nonTest_ignores_testFiles (i : Input) (h : i.inTestFile = false) (b : Bool) :
    ({ i with manyWithTests := b }).fires = i.fires ∧
      ({ i with manyWithTests := b }).applies = i.applies := by
  simp [Input.fires, Input.applies, Input.many, Input.reaches, h]

/-- A declaration in a _test.go file does not read the count without the test files. An
external test package, where that count is zero, is asked as any other package is
(#443). -/
theorem test_ignores_nonTestCount (i : Input) (h : i.inTestFile = true) (b : Bool) :
    ({ i with manyNonTest := b }).fires = i.fires ∧
      ({ i with manyNonTest := b }).applies = i.applies := by
  simp [Input.fires, Input.applies, Input.many, Input.reaches, h]

/-- The survey's denominator does not read the name. So the rename the fix makes never
moves it, and the saturation it divides moves only with a report. -/
theorem applies_ignores_name (i : Input) (n : InName) :
    ({ i with inName := n }).applies = i.applies := by
  simp [Input.applies, Input.reaches, Input.many]

/-- Every report is counted in the denominator. -/
theorem fires_applies (i : Input) (h : i.fires = true) : i.applies = true := by
  simp only [Input.fires, Bool.and_eq_true] at h
  exact h.1

/-- The rename puts the namespace at the start, and the rule is then silent: the fix
settles its own report in one pass. -/
theorem rename_settles (i : Input) : ({ i with inName := .atStart }).fires = false := by
  simp [Input.fires]

/-! ## The settings only widen -/

/-- The modes in the order they widen. -/
def Qualify.rank : Qualify → Nat
  | .never => 0
  | .onDemand => 1
  | .always => 2

/-- A stricter mode reports everything a looser one reports. -/
theorem mode_widens (i : Input) (m : Qualify) (hm : i.mode.rank ≤ m.rank)
    (h : i.fires = true) : ({ i with mode := m }).fires = true := by
  rcases i with ⟨mode, ne, mn, mw, t, k, e, cp, c, n, g, f⟩
  cases mode <;> cases m <;>
    simp_all [Input.fires, Input.applies, Input.reaches, Input.many, Qualify.applies, Qualify.rank]

/-- Turning `rules.naming.exported` on adds exported names. It removes no report. -/
theorem exported_widens (i : Input) (h : i.fires = true) :
    ({ i with namingExported := true }).fires = true := by
  rcases i with ⟨mode, ne, mn, mw, t, k, e, cp, c, n, g, f⟩
  cases e <;> simp_all [Input.fires, Input.applies, Input.reaches, Input.many]

/-- Moving a declaration from a non-test file to a _test.go file of the same pass never
silences it: the count it then reads is never the smaller. -/
theorem testFile_widens (i : Input) (hv : i.Valid) (h : i.fires = true) :
    ({ i with inTestFile := true }).fires = true := by
  rcases i with ⟨mode, ne, mn, mw, t, k, e, cp, c, n, g, f⟩
  simp only [Input.Valid] at hv
  cases t <;> cases mode <;> cases mn <;>
    simp_all [Input.fires, Input.applies, Input.reaches, Input.many, Qualify.applies]

/-! ## Silences

Each says the rule is silent for its reason, whatever the other inputs are. -/

theorem silent (i : Input) :
    (i.inName ≠ .absent → i.fires = false) ∧
    (i.mode = .never → i.fires = false) ∧
    (i.mode = .onDemand → i.many = false → i.fires = false) ∧
    (i.isCore = true → i.fires = false) ∧
    (i.canPrefix = false → i.fires = false) ∧
    (i.kind = .member ∨ i.kind = .colocatedMethod ∨ i.kind = .toolchainFunc →
      i.fires = false) ∧
    (i.exported = true → i.namingExported = false → i.fires = false) := by
  rcases i with ⟨mode, ne, mn, mw, t, k, e, cp, c, n, g, f⟩
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_, ?_⟩ <;> intros <;>
    cases n <;> cases k <;>
    simp_all [Input.fires, Input.applies, Input.reaches, Input.many, Qualify.applies,
      Kind.reached]

/-! ## Rejected rules

Each rule below was the rule once, or was proposed. Each fails a theorem above, on a
concrete input. -/

/-- The rule containment replaced: the namespace must lead the name. -/
def Input.firesPrefix (i : Input) : Bool :=
  i.applies && !(i.inName == .atStart || i.inName == .equal)

/-- `statementReducer` in statement_reducer.go, under `always`. The prefix rule asks for
`statementStatementReducer`. -/
def statementReducer : Input :=
  { mode := .always, namingExported := false, manyNonTest := true, manyWithTests := true,
    inTestFile := false, kind := .packageLevelDecl, exported := false, canPrefix := true,
    isCore := false, inName := .inside, guardPasses := true, fixOn := false }

theorem prefix_rule_rejected :
    statementReducer.firesPrefix = true ∧ statementReducer.fires = false := by decide

/-- The rule before #443: every declaration counts the non-test files alone. -/
def Input.firesNonTestCount (i : Input) : Bool :=
  i.reaches && i.mode.applies i.manyNonTest && i.inName == .absent

/-- A helper in an external test package of two namespaces. Its files are all _test.go
files, so the count without them is zero. -/
def externalTestHelper : Input :=
  { mode := .onDemand, namingExported := false, manyNonTest := false, manyWithTests := true,
    inTestFile := true, kind := .packageLevelDecl, exported := false, canPrefix := true,
    isCore := false, inName := .absent, guardPasses := true, fixOn := false }

/-- The rule before #443 was silent in an external test package. It reads the count
`test_ignores_nonTestCount` says a test declaration must not. -/
theorem nonTestCount_rule_rejected :
    externalTestHelper.Valid ∧ externalTestHelper.firesNonTestCount = false ∧
      externalTestHelper.fires = true := by
  refine ⟨fun _ => rfl, ?_, ?_⟩ <;> decide

/-- The rule that counts every file for every declaration. -/
def Input.firesWithTestsCount (i : Input) : Bool :=
  i.reaches && i.mode.applies i.manyWithTests && i.inName == .absent

/-- load in user.go, beside user_test.go and helpers_test.go. -/
def loadBesideTests : Input := { externalTestHelper with inTestFile := false }

/-- Counting every file would let a test file decide what production code is asked: it
reads what `nonTest_ignores_testFiles` says a non-test declaration must not. -/
theorem withTestsCount_rule_rejected :
    loadBesideTests.Valid ∧ loadBesideTests.firesWithTestsCount = true ∧
      loadBesideTests.fires = false := by
  refine ⟨fun _ => rfl, ?_, ?_⟩ <;> decide

/-! ## The table the differential test reads -/

def Qualify.all : List Qualify := [.never, .onDemand, .always]
def Kind.all : List Kind :=
  [.packageLevelDecl, .toolchainFunc, .member, .colocatedMethod, .foreignMethod]
def InName.all : List InName := [.absent, .inside, .atStart, .equal]
def bools : List Bool := [false, true]

/-- Every valid input, once each: 23040 of them. The Go test checks that it reads that many
distinct valid inputs, so none is left out. -/
def Input.all : List Input :=
  Qualify.all.flatMap fun mode => bools.flatMap fun namingExported =>
  bools.flatMap fun manyNonTest => bools.flatMap fun manyWithTests =>
  if manyNonTest && !manyWithTests then [] else
  bools.flatMap fun inTestFile => Kind.all.flatMap fun kind =>
  bools.flatMap fun exported => bools.flatMap fun canPrefix =>
  bools.flatMap fun isCore => InName.all.flatMap fun inName =>
  bools.flatMap fun guardPasses => bools.map fun fixOn =>
  { mode, namingExported, manyNonTest, manyWithTests, inTestFile, kind, exported,
    canPrefix, isCore, inName, guardPasses, fixOn }

end Declscope.Naming
