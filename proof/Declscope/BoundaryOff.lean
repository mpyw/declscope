/-!
# The switches of the boundary and surplus rules

A port of the two gates that `rules.boundary: off` and `rules.surplus: off` act on:
`boundaryFindingFires` in `internal/finding.go`, and `checkSurplus` in `internal/surplus.go`
with the judgment of `computeSurplus`. It replaces the retired spec `boundary_off`, whose prose
explains why the keys exist.

Each switch silences its own rule and no other. The naming rule reads neither: its
verdict, `Naming.Input.fires`, takes no input for them, so no theorem here restates that.
`TestNamingAgreesWithLean` checks that the Go verdict agrees with it under every value of
both switches.

What the model leaves out:

- Scope resolution. `scope` is the resolved scope. `Scope.lean` is its subject.
- What makes a reference. `ref` says where the declaration is used from, which is
  `collection.crossings` in Go.
- Which uses `computeSurplus` counts beyond a spelled name (`surplusReached`, linknames),
  and what it cannot see. `seesEveryFile` is `surplusSeesEveryFile`.
- The strict half of surplus (`checkSurplusDeclaration`). Its subject is
  the retired spec `surplus_strict`.

`TestBoundaryOffAgreesWithLean` holds `boundaryFindingFires` and `checkSurplus` to the
model on every input the Go structures can hold.
-/

namespace Declscope.BoundaryOff

inductive Scope where
  | shared
  | «private»
  deriving DecidableEq, Repr

/-- Where the declaration is used from. -/
inductive Ref where
  | nowhere
  | sameNamespace
  | otherNamespace
  deriving DecidableEq, Repr

structure Input where
  /-- `rules.boundary: off`. -/
  boundaryOff : Bool
  /-- `rules.surplus: off`. -/
  surplusOff : Bool
  /-- The resolved scope. -/
  scope : Scope
  ref : Ref
  /-- The declaration takes its scope from a //declscope:shared directive. -/
  sharedDirective : Bool
  /-- `surplusSeesEveryFile`. -/
  seesEveryFile : Bool
  deriving DecidableEq, Repr

/-- `boundaryFindingFires`. -/
def Input.boundaryFires (i : Input) : Bool :=
  !i.boundaryOff && i.scope == .«private» && i.ref == .otherNamespace

/-- `computeSurplus`: no use from another namespace is visible, for a directive judged on
a pass that sees every file. It reads no configuration. -/
def Input.surplusJudged (i : Input) : Bool :=
  i.seesEveryFile && i.sharedDirective && i.ref != .otherNamespace

/-- `checkSurplus`. -/
def Input.surplusFires (i : Input) : Bool := !i.surplusOff && i.surplusJudged

/-- `rules.boundary: off` changes no surplus report. A repository that turns boundary off
still has its //declscope:shared directives audited. -/
theorem surplus_ignores_boundaryOff (i : Input) (b : Bool) :
    ({ i with boundaryOff := b }).surplusFires = i.surplusFires := by
  simp [Input.surplusFires, Input.surplusJudged]

/-- `rules.surplus: off` changes no boundary report. -/
theorem boundary_ignores_surplusOff (i : Input) (b : Bool) :
    ({ i with surplusOff := b }).boundaryFires = i.boundaryFires := by
  simp [Input.boundaryFires]

/-- No declaration is told both to add //declscope:shared and to delete it. The boundary
rule's fix inserts the directive on a crossing, and the surplus finding says it is not
needed, so the two never fire on one declaration, whatever the switches say. -/
theorem no_contradictory_advice (i : Input) :
    (i.boundaryFires && i.surplusFires) = false := by
  rcases i with ⟨bo, so, s, r, d, e⟩
  cases r <;> simp [Input.boundaryFires, Input.surplusFires, Input.surplusJudged]

/-! ## Rejected rule

The README tells a repository that turns boundary off to turn surplus off as well. That is
advice to a reader. A rule that made it a coupling, silencing surplus while boundary is
off, reads the switch `surplus_ignores_boundaryOff` says it must not. -/

def Input.surplusFiresCoupled (i : Input) : Bool := i.surplusFires && !i.boundaryOff

/-- An unused //declscope:shared, with boundary off. -/
def unusedSharedBoundaryOff : Input :=
  { boundaryOff := true, surplusOff := false, scope := .shared, ref := .nowhere,
    sharedDirective := true, seesEveryFile := true }

theorem coupled_rule_rejected :
    unusedSharedBoundaryOff.surplusFiresCoupled = false ∧
      unusedSharedBoundaryOff.surplusFires = true := by decide

/-! ## The table the differential test reads -/

def bools : List Bool := [false, true]

/-- Every input, once each: 2 · 2 · 2 · 3 · 2 · 2 = 96 of them. -/
def Input.all : List Input :=
  bools.flatMap fun boundaryOff => bools.flatMap fun surplusOff =>
  [Scope.shared, .«private»].flatMap fun scope =>
  [Ref.nowhere, .sameNamespace, .otherNamespace].flatMap fun ref =>
  bools.flatMap fun sharedDirective => bools.map fun seesEveryFile =>
  { boundaryOff, surplusOff, scope, ref, sharedDirective, seesEveryFile }

end Declscope.BoundaryOff
