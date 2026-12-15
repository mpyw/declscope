/-!
# `shrink` never unexports what another package uses

The model of the retired spec `shrink`. The Go code is `run.skip`, `run.usedOutside`, `run.withheld`
and `run.judge` in `internal/shrink/shrink.go`.

`shrink` reports an exported declaration of an internal package that nothing outside its
package uses, and fixes the report by unexporting it. Like `surplus`, it concludes from an
absence. The report and the fix are held to different standards:

| | May be wrong? | Reads |
| --- | --- | --- |
| The report | Yes, where a use is possible but not provable | Only the uses the tool sees (`Uses`) |
| The fix | No | The report, the doubts and the blockers inside the package |

What the tool cannot see is `Truth`: a hidden use (an importer in another module, a plugin, a
copy of other source a nested module builds) and an unproven use (through reflection, a
build-excluded file, or a literal through a type parameter whose type set cannot be
computed). No verdict reads it. `possible` says where each can be: a hidden use only outside
the range, where the declaration is exposed, or where the tool sees the nested-build doubt; an
unproven use only where the tool sees a trace of it, a doubt or an escape.

`fix_never_breaks` is the claim the fix exists for. The report's type is the claim that it
reads only uses: `Uses.report` takes no doubt and no blocker, so a doubt withholds the fix and
keeps the report. `a_use_never_creates_a_report` is monotonicity. Each check of the verdict
has a counterexample without it.

The four blockers inside the package (`Blockers`) withhold the fix for the rename's sake, not
for a use from outside. Their soundness is proved elsewhere: the rename guards in
`RenameGuarded`, `RenameReach` and `RenameSelections`, and the type kept by an exported
declaration in `ShrinkSettle`. Here they only withhold.

Convergence (a second run agrees) is `ShrinkSettle.second_run_fixes_nothing` and
`ShrinkClaim.second_run_keeps_losers`. `TestShrinkAgreesWithLean` holds the Go code to
`Input.table`.
-/

namespace Declscope.Shrink

/-- A func, var or const (`value`), a type, a method or a field. -/
inductive Kind where
  | value | type | method | field
  deriving DecidableEq, Repr

def Kind.member : Kind → Bool
  | .method | .field => true
  | _ => false

/-- Where the declaration sits. Only `internal` is in range (`run.skip`, `module.Range`). -/
inductive Placement where
  | internal | notInternal | mainPackage | nonGoFiles | unreadModule | loadError
  deriving DecidableEq, Repr

/-- What the loaded code shows about a use from another package: none, a spelled name (or an
unkeyed literal, a struct pairing, a linkname), only an external test, or a build-excluded
file writing `pkg.Name`. -/
inductive Outside where
  | none | spelled | externalTestOnly | excludedQualified
  deriving DecidableEq, Repr

/-- What the tool sees short of a use: nothing, a build-excluded file of another package that
may use it (`exclusions.mayUse`), a literal through a type parameter whose type set cannot be
computed (`evidence.guessed`), or a nested module's build it cannot read (`module.Doubt`). -/
inductive Doubt where
  | none | excludedName | guessed | nestedBuild
  deriving DecidableEq, Repr

/-- The uses the tool sees. `satisfied` is a static interface satisfaction (`ev.satisfied`),
`exposed` a value an importable package hands out (`ev.exposed`), `escapes` an escape into an
interface (`ev.escaped`). -/
structure Uses where
  kind : Kind
  placement : Placement
  outside : Outside
  exposed : Bool
  satisfied : Bool
  escapes : Bool
  deriving DecidableEq, Repr

/-- What `shrink` says of the declaration without its fix. -/
inductive Report where
  | silent | unused | testOnly
  deriving DecidableEq, Repr

/-- Every reason for silence but the use from outside: out of range, exposed, a static
satisfaction of a method, or an escape. -/
def Uses.silenced (u : Uses) : Bool :=
  u.placement != .internal || u.exposed || (u.kind == .method && u.satisfied) || u.escapes

def Uses.report (u : Uses) : Report :=
  if u.silenced then .silent else
    match u.outside with
    | .none => .unused
    | .externalTestOnly => .testOnly
    | .spelled | .excludedQualified => .silent

/-- What stops the rename inside the package: a build-excluded file of the package that
writes the name, a reference the rename cannot rewrite (a generated file, an example, an
`-ldflags -X`), the rename guard, and an exported declaration that keeps its name and hands
the type out. -/
structure Blockers where
  excludedFile : Bool
  generatedRef : Bool
  renameUnsafe : Bool
  keptByAnExport : Bool
  deriving DecidableEq, Repr

def Blockers.any (b : Blockers) : Bool :=
  b.excludedFile || b.generatedRef || b.renameUnsafe || b.keptByAnExport

structure Input where
  uses : Uses
  doubt : Doubt
  blockers : Blockers
  deriving DecidableEq, Repr

/-- The fix: offered only on an unused report, with no doubt and no blocker. -/
def Input.fix (i : Input) : Bool :=
  i.uses.report == .unused && i.doubt == .none && !i.blockers.any

/-- The truth no verdict reads. -/
structure Truth where
  hiddenUse : Bool
  unprovenUse : Bool

/-- A use from outside the package, seen or not. -/
def usedOutside (u : Uses) (t : Truth) : Prop :=
  u.outside ≠ .none ∨ t.hiddenUse ∨ t.unprovenUse ∨ (u.kind = .method ∧ u.satisfied)

/-- What the kinds allow, and where a use the tool cannot see can be. -/
def possible (i : Input) (t : Truth) : Prop :=
  (i.uses.exposed → i.uses.kind.member) ∧
  (i.uses.satisfied → i.uses.kind = .method) ∧
  (i.uses.outside = .excludedQualified → !i.uses.kind.member) ∧
  (i.uses.escapes → i.uses.kind ≠ .value) ∧
  (i.doubt = .guessed → i.uses.kind = .field ∨ i.uses.kind = .type) ∧
  (i.blockers.keptByAnExport → i.uses.kind = .type) ∧
  (t.hiddenUse → i.uses.placement ≠ .internal ∨ i.uses.exposed ∨ i.doubt = .nestedBuild) ∧
  (t.unprovenUse → i.doubt ≠ .none ∨ i.uses.escapes)

instance (u : Uses) (t : Truth) : Decidable (usedOutside u t) := by
  unfold usedOutside; infer_instance

instance (i : Input) (t : Truth) : Decidable (possible i t) := by
  unfold possible; infer_instance

/-! ## Claims -/

/-- An unexport happens only where nothing outside the package uses the declaration, seen or
not. No verdict reads the truth, so this is not the guard read back. -/
theorem fix_never_breaks (i : Input) (t : Truth) (hp : possible i t) (hf : i.fix) :
    ¬ usedOutside i.uses t := by
  obtain ⟨⟨k, pl, o, ex, sa, es⟩, d, b⟩ := i
  obtain ⟨hid, unp⟩ := t
  obtain ⟨-, -, -, -, -, -, hh, hu⟩ := hp
  simp only [Input.fix, Uses.report, Uses.silenced, Bool.and_eq_true, beq_iff_eq] at hf
  obtain ⟨⟨hr, rfl⟩, -⟩ := hf
  by_cases hs : (pl != .internal || ex || (k == .method && sa) || es) = true
  · simp [hs] at hr
  · simp only [hs, Bool.false_eq_true, ite_false] at hr
    simp only [Bool.or_eq_true, bne_iff_ne, ne_eq, Bool.and_eq_true, beq_iff_eq, not_or,
      Classical.not_not] at hs
    obtain ⟨⟨⟨rfl, hex⟩, hsa⟩, hes⟩ := hs
    simp only [Bool.not_eq_true] at hex hes
    subst hex hes
    cases o <;> simp at hr
    simp_all [usedOutside]

/-- `fix` adds a use the tool can see to `u`: a use from outside where there was none, or one
that is not a test where only external tests used it; an exposure, a satisfaction, an escape.
The kind and the placement stay. -/
def Outside.adds : Outside → Outside → Bool
  | .none, _ => true
  | .externalTestOnly, o => o != .none
  | a, b => a == b

def Uses.le (u v : Uses) : Prop :=
  u.kind = v.kind ∧ u.placement = v.placement ∧ u.outside.adds v.outside ∧
  (u.exposed → v.exposed) ∧ (u.satisfied → v.satisfied) ∧ (u.escapes → v.escapes)

/-- A use the tool can see never makes a report appear. -/
theorem a_use_never_creates_a_report (u v : Uses) (h : u.le v) (hv : v.report ≠ .silent) :
    u.report ≠ .silent := by
  obtain ⟨k, pl, o, ex, sa, es⟩ := u
  obtain ⟨k', pl', o', ex', sa', es'⟩ := v
  obtain ⟨rfl, rfl, ho, hex, hsa, hes⟩ := h
  simp only at hex hsa hes ho
  simp only [Uses.report, Uses.silenced] at hv ⊢
  cases ex <;> cases sa <;> cases es <;> simp_all <;> cases o <;> cases o' <;> simp_all [Outside.adds]

/-! ## Rejected rules

Each check dropped from the verdict, and an input where the fix then unexports a declaration
another package uses. -/

/-- The verdict with one check dropped. -/
inductive Check where
  | range | exposed | satisfied | escapes | doubt (d : Doubt)
  deriving DecidableEq, Repr

def Uses.silencedWithout (c : Check) (u : Uses) : Bool :=
  (c != .range && u.placement != .internal) || (c != .exposed && u.exposed) ||
    (c != .satisfied && u.kind == .method && u.satisfied) || (c != .escapes && u.escapes)

def Input.fixWithout (c : Check) (i : Input) : Bool :=
  !i.uses.silencedWithout c && i.uses.outside == .none &&
    (i.doubt == .none || c == .doubt i.doubt) && !i.blockers.any

def Blockers.clear : Blockers := ⟨false, false, false, false⟩

/-- A declaration of a package outside internal/, which another module imports. -/
theorem range_rule_rejected :
    let i : Input := ⟨⟨.value, .notInternal, .none, false, false, false⟩, .none, .clear⟩
    let t : Truth := ⟨true, false⟩
    possible i t ∧ i.fixWithout .range ∧ usedOutside i.uses t := by
  dsimp only; decide

/-- A method of a type an importable package hands out, which another module calls. -/
theorem exposed_rule_rejected :
    let i : Input := ⟨⟨.method, .internal, .none, true, false, false⟩, .none, .clear⟩
    let t : Truth := ⟨true, false⟩
    possible i t ∧ i.fixWithout .exposed ∧ usedOutside i.uses t := by
  dsimp only; decide

/-- A method a static interface satisfaction needs. -/
theorem satisfaction_rule_rejected :
    let i : Input := ⟨⟨.method, .internal, .none, false, true, false⟩, .none, .clear⟩
    let t : Truth := ⟨false, false⟩
    possible i t ∧ i.fixWithout .satisfied ∧ usedOutside i.uses t := by
  dsimp only; decide

/-- A field of a type that escapes into an interface, which `encoding/json` reads. -/
theorem escape_rule_rejected :
    let i : Input := ⟨⟨.field, .internal, .none, false, false, true⟩, .none, .clear⟩
    let t : Truth := ⟨false, true⟩
    possible i t ∧ i.fixWithout .escapes ∧ usedOutside i.uses t := by
  dsimp only; decide

/-- Each doubt, dropped alone: a build-excluded file of another package that uses a method, a
literal through a type parameter that writes a field, and a nested module's build that uses a
function through a copy of other source. -/
theorem each_doubt_needed :
    (let i : Input := ⟨⟨.method, .internal, .none, false, false, false⟩, .excludedName, .clear⟩
     let t : Truth := ⟨false, true⟩
     possible i t ∧ i.fixWithout (.doubt .excludedName) ∧ usedOutside i.uses t) ∧
    (let i : Input := ⟨⟨.field, .internal, .none, false, false, false⟩, .guessed, .clear⟩
     let t : Truth := ⟨false, true⟩
     possible i t ∧ i.fixWithout (.doubt .guessed) ∧ usedOutside i.uses t) ∧
    (let i : Input := ⟨⟨.value, .internal, .none, false, false, false⟩, .nestedBuild, .clear⟩
     let t : Truth := ⟨true, false⟩
     possible i t ∧ i.fixWithout (.doubt .nestedBuild) ∧ usedOutside i.uses t) := by
  dsimp only; decide

/-! ## The table the differential test reads

The inputs real source can show in one module: every placement but an unreadable module and a
load error (each stops the whole range or the run), and every doubt but `guessed` (only a
constraint go/types never checked has a type set it cannot compute) and `nestedBuild` (it
withholds every fix of its range). The uses and blockers in range are crossed in full, with at
most one blocker; out of range, a declaration of each kind with no use. -/

def Kind.all : List Kind := [.value, .type, .method, .field]
def bools : List Bool := [false, true]

def Blockers.table (k : Kind) : List Blockers :=
  [.clear, ⟨true, false, false, false⟩, ⟨false, true, false, false⟩, ⟨false, false, true, false⟩] ++
    (if k == .type then [⟨false, false, false, true⟩] else [])

def Input.inRange : List Input :=
  Kind.all.flatMap fun k =>
  ([.none, .spelled, .externalTestOnly, .excludedQualified] : List Outside).flatMap fun o =>
  bools.flatMap fun ex => bools.flatMap fun sa => bools.flatMap fun es =>
  ([.none, .excludedName] : List Doubt).flatMap fun d =>
  (Blockers.table k).filterMap fun b =>
    let i : Input := ⟨⟨k, .internal, o, ex, sa, es⟩, d, b⟩
    if possible i ⟨false, false⟩ then some i else none

def Input.outOfRange : List Input :=
  ([.notInternal, .mainPackage, .nonGoFiles] : List Placement).flatMap fun pl =>
  Kind.all.map fun k => ⟨⟨k, pl, .none, false, false, false⟩, .none, .clear⟩

def Input.table : List Input := Input.inRange ++ Input.outOfRange

end Declscope.Shrink
