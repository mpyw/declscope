/-!
# Scope resolution, and the boundary fix on a type and its members

One model for what `spec/knobs.fsl`, `spec/boundary_fix.fsl`, `spec/fix_members.fsl` and
`spec/type_fix_members.fsl` each copied by hand.

**Resolution** is `bindAtScopeSite` in `internal/scopesite.go`. A declaration reads a chain
of levels, nearest first. The nearest level that states a scope decides it. With none,
exportedness decides, then `defaults.unexported`. `resolve` takes a chain of any length,
and `Kind.reach` says which levels reach each kind of declaration:

| Kind | Chain |
| --- | --- |
| package-level | its own directive, its var/const/type block, the file |
| member (a struct field, an interface's method name) | its own, its type, the type's block, the file |
| method with a receiver | its own, the file |

**Binding** is the test of `rules.unused`. A directive binds a declaration when deleting it
changes the scope under some value of `defaults.unexported` (loose). Strict also reports
a directive that restates the scope in force. `Input.decided` is the `decided` result of
`bindAtScopeSite`.

**The run** is one `-fix` over a type and any number of its members. Every fix in a run is
made from the same source, so no fix sees what another is about to write. The boundary
fix writes //declscope:shared on a declaration that crosses and whose scope no level
stated (`boundaryFindingFixOffered`). On a type, that directive reaches every member, so three
guards keep the run from making a report it did not start with:

- A member's own fix is dropped where the type is about to be widened, by this pass, or by
  the test variant that this pass cannot see (`subsumedByReport`).
- The type's fix is withheld where a member's own //declscope:shared would bind nothing
  under the widened type (`unboundAtScopeSite`).
- Under strict surplus, the type's fix narrows each member nothing else reaches
  (`surplusNarrowedByTypeFix`).

What the model leaves out:

- Which uses cross, and from which file. `Reach` says it for the run, and
  `collection.crossings` computes it in Go.
- Why strict surplus would excuse a member: a name on its line that is reached or
  exported, or an ignore of the surplus rule. `Member.excused` folds both.
- Why surplus cannot read every file: `Run.blind`, and the non-test variant of a package
  with in-package tests, which is always blind.
- What an ignore or the baseline answers: `Run.typeAnswer` and `Member.answered`.
- The judgment of a level's directive over every declaration it reaches, which is
  `unused_modes.fsl` (step 5 of #445). Here a directive is judged on one declaration, at
  the level that decides it.

`TestScopeAgreesWithLean`, `TestTypeFixAgreesWithLean`, `TestNarrowAgreesWithLean` and
`TestMemberFixAgreesWithLean` hold the Go gates to the model on every input of its tables.
How `report` composes the gates (a type's fix counts as widening once it is reported) is
not tested by them.
-/

namespace Declscope.Scope

inductive Scope where
  | shared
  | «private»
  deriving DecidableEq, Repr

/-- A level's scope directive: //declscope:shared, //declscope:private, or none. -/
abbrev Dir := Option Scope

inductive Level where
  | decl
  | block
  | type
  | file
  deriving DecidableEq, Repr

inductive Kind where
  | packageLevel
  | member
  | method
  deriving DecidableEq, Repr

/-- The levels that reach a declaration, nearest first. A block reaches the specs it holds,
and through a type the type's members. A type reaches its members. A method with a
receiver is an ordinary top-level declaration: its type reaches it no more than a block
does. -/
def Kind.reach : Kind → List Level
  | .packageLevel => [.decl, .block, .file]
  | .member => [.decl, .type, .block, .file]
  | .method => [.decl, .file]

/-- The nearest stated directive decides. With none, the default does. -/
def resolve : List Dir → Scope → Scope
  | [], d => d
  | some s :: _, _ => s
  | none :: rest, d => resolve rest d

structure Input where
  kind : Kind
  exported : Bool
  /-- `defaults.unexported`. -/
  unexportedDefault : Scope
  decl : Dir
  block : Dir
  type : Dir
  file : Dir
  deriving DecidableEq, Repr

def Input.at (i : Input) : Level → Dir
  | .decl => i.decl
  | .block => i.block
  | .type => i.type
  | .file => i.file

def Input.set (i : Input) : Level → Dir → Input
  | .decl, d => { i with decl := d }
  | .block, d => { i with block := d }
  | .type, d => { i with type := d }
  | .file, d => { i with file := d }

/-- Exportedness decides the default and nothing else (`outerScopeOfScopeSite`). -/
def Input.dflt (i : Input) : Scope := if i.exported then .shared else i.unexportedDefault

def Input.chain (i : Input) : List Dir := i.kind.reach.map i.at

/-- The scope `bindAtScopeSite` resolves. -/
def Input.scope (i : Input) : Scope := resolve i.chain i.dflt

/-- The level that decided, none when the default did. Go's `boundAt` names it more
coarsely: a block is `boundAtDecl` for a spec and `boundAtContainer` for a member. -/
def Input.boundAt (i : Input) : Option Level := i.kind.reach.find? fun l => (i.at l).isSome

def Input.withDefault (i : Input) (d : Scope) : Input := { i with unexportedDefault := d }

/-- Deleting the directive at `l` changes the scope under some value of
`defaults.unexported`: the loose binding test. -/
def Input.bindsAt (i : Input) (l : Level) : Bool :=
  [Scope.shared, .«private»].any fun d =>
    (i.withDefault d).scope != ((i.set l none).withDefault d).scope

/-- The `decided` result of `bindAtScopeSite`: the deciding directive binds. -/
def Input.decided (i : Input) : Bool :=
  match i.boundAt with
  | some l => i.bindsAt l
  | none => false

/-- `rules.unused`. -/
inductive Mode where
  | off
  | loose
  | strict
  deriving DecidableEq, Repr

/-- The unused rule reports the directive at `l`. Loose reports one that binds nothing.
Strict also reports one whose deletion leaves the scope where it is today. Only the
level that decides is judged so here. -/
def Input.unusedAt (i : Input) (m : Mode) (l : Level) : Bool :=
  (i.at l).isSome &&
    match m with
    | .off => false
    | .loose => !i.bindsAt l
    | .strict => i.scope == (i.set l none).scope

/-! ## Resolution, for a chain of any length -/

/-- The nearest stated level decides alone: the farther levels and the default go
unread. -/
theorem nearest_decides_alone (pre post : List Dir) (s d : Scope)
    (h : ∀ x ∈ pre, x = none) : resolve (pre ++ some s :: post) d = s := by
  induction pre with
  | nil => rfl
  | cons x rest ih =>
    have hx : x = none := h x (by simp)
    subst hx
    exact ih fun y hy => h y (by simp [hy])

/-- With no level stated, the default decides. -/
theorem unstated_takes_default (c : List Dir) (d : Scope) (h : ∀ x ∈ c, x = none) :
    resolve c d = d := by
  induction c with
  | nil => rfl
  | cons x rest ih =>
    have hx : x = none := h x (by simp)
    subst hx
    exact ih fun y hy => h y (by simp [hy])

/-- A scope stays where it is when some levels are set to state it. -/
private theorem resolve_restated (ls : List Level) (f g : Level → Dir) (s d : Scope)
    (hfg : ∀ l, g l = f l ∨ g l = some s) (h : resolve (ls.map f) d = s) :
    resolve (ls.map g) d = s := by
  induction ls with
  | nil => exact h
  | cons l rest ih =>
    rcases hfg l with hg | hg
    · cases hf : f l with
      | none =>
        simp only [List.map_cons, hg, hf, resolve] at h ⊢
        exact ih h
      | some t =>
        simp only [List.map_cons, hg, hf, resolve] at h ⊢
        exact h
    · simp [List.map_cons, hg, resolve]

/-- A scope stays where it is when the default is set to it. -/
private theorem resolve_default (c : List Dir) (d s : Scope) (h : resolve c d = s) :
    resolve c s = s := by
  induction c with
  | nil => exact h ▸ rfl
  | cons x rest ih =>
    cases x with
    | none => exact ih h
    | some t => exact h

/-! ## What a declaration reads -/

/-- A level that does not reach the declaration is not read: a type's directive reaches
only its members, and a block never reaches a method. -/
theorem unreached_level_unread (i : Input) (l : Level) (d : Dir) (h : l ∉ i.kind.reach) :
    (i.set l d).scope = i.scope ∧ (i.set l d).boundAt = i.boundAt := by
  rcases i with ⟨k, e, u, dc, b, t, f⟩
  cases k <;> cases l <;>
    simp_all [Input.set, Input.scope, Input.chain, Input.boundAt, Input.at, Input.dflt,
      Kind.reach, List.find?] <;> rfl

/-- An exported declaration never reads `defaults.unexported`, with or without a
directive. -/
theorem exported_ignores_default (i : Input) (h : i.exported = true) (d : Scope) :
    (i.withDefault d).scope = i.scope := by
  simp only [Input.scope, Input.chain, Input.dflt, Input.withDefault, h]
  rfl

/-- Each level that reaches a declaration is read: stated alone, it decides, whatever the
default. With nothing stated, an unexported declaration takes `defaults.unexported`. -/
theorem each_level_is_read (i : Input) :
    (∀ l ∈ i.kind.reach, ∀ s, (∀ l', l' ≠ l → i.at l' = none) → i.at l = some s →
      i.scope = s) ∧
    ((∀ l, i.at l = none) → i.exported = false → i.scope = i.unexportedDefault) := by
  rcases i with ⟨k, e, u, dc, b, t, f⟩
  constructor
  · intro l hl s hothers hl'
    have hd := hothers .decl
    have hb := hothers .block
    have ht := hothers .type
    have hf := hothers .file
    cases k <;> cases l <;>
      simp_all [Input.scope, Input.chain, Input.at, Kind.reach, resolve]
  · intro hnone he
    have hd := hnone .decl
    have hb := hnone .block
    have ht := hnone .type
    have hf := hnone .file
    cases k <;> simp_all [Input.scope, Input.chain, Input.at, Kind.reach, resolve, Input.dflt]

/-- `boundAt` names the level whose directive the scope is, and is none exactly where the
default decided. The fix and the report's wording read it. -/
theorem boundAt_names_the_decider (i : Input) :
    (∀ l, i.boundAt = some l → i.at l = some i.scope) ∧
    (i.boundAt = none → i.scope = i.dflt ∧ ∀ l ∈ i.kind.reach, i.at l = none) := by
  rcases i with ⟨k, e, u, dc, b, t, f⟩
  constructor
  · intro l h
    cases k <;> rcases dc with _ | s₁ <;> rcases b with _ | s₂ <;> rcases t with _ | s₃ <;>
      rcases f with _ | s₄ <;>
      simp_all [Input.boundAt, Input.scope, Input.chain, Input.at, Kind.reach, resolve,
        List.find?] <;> subst h <;> rfl
  · intro h
    cases k <;> rcases dc with _ | s₁ <;> rcases b with _ | s₂ <;> rcases t with _ | s₃ <;>
      rcases f with _ | s₄ <;>
      simp_all [Input.boundAt, Input.scope, Input.chain, Input.at, Kind.reach, resolve,
        List.find?]

/-- Setting a level changes that level and no other. -/
private theorem set_at (i : Input) (l : Level) (v : Dir) (l' : Level) :
    (i.set l v).at l' = i.at l' ∨ (i.set l v).at l' = v := by
  cases l <;> cases l' <;> simp [Input.set, Input.at]

/-- Setting any level, or the default, to private never removes a boundary report: a
private stated anywhere can only narrow. -/
theorem private_never_removes_report (i : Input) (h : i.scope = .«private») :
    (∀ l, (i.set l (some .«private»)).scope = .«private») ∧
      (i.withDefault .«private»).scope = .«private» := by
  constructor
  · intro l
    have hk : (i.set l (some .«private»)).kind = i.kind := by cases l <;> rfl
    have hd : (i.set l (some .«private»)).dflt = i.dflt := by cases l <;> rfl
    simp only [Input.scope, Input.chain, hk, hd] at h ⊢
    exact resolve_restated _ _ _ _ _ (set_at i l _) h
  · simp only [Input.scope, Input.chain, Input.withDefault, Input.dflt] at h ⊢
    have hat : ({ i with unexportedDefault := Scope.«private» } : Input).at = i.at := by
      funext l; cases l <;> rfl
    rw [hat]
    by_cases he : i.exported = true
    · simp_all
    · simp only [he, ite_false, Bool.false_eq_true] at h ⊢
      exact resolve_default _ _ _ h

/-! ## The boundary fix on one declaration -/

/-- The fix inserts //declscope:shared on the declaration. It is offered on a crossing whose
scope no level stated. The insertion settles the crossing, and the unused rule does not
report it under any mode. -/
theorem fix_settles_and_binds (i : Input) (hp : i.scope = .«private») (hb : i.boundAt = none)
    (m : Mode) :
    (i.set .decl (some .shared)).scope = .shared ∧
      (i.set .decl (some .shared)).unusedAt m .decl = false := by
  have ⟨hs, hn⟩ := (boundAt_names_the_decider i).2 hb
  rcases i with ⟨k, e, u, dc, b, t, f⟩
  have hd := hn .decl
  cases k <;> cases e <;> cases u <;> cases m <;>
    simp_all [Kind.reach, Input.set, Input.unusedAt, Input.bindsAt, Input.withDefault,
      Input.scope, Input.chain, Input.at, Input.dflt, resolve]

/-! A rejected rule: the fix where a level stated the scope. A directive inserted on the
declaration outranks the level, but the level then binds one declaration fewer, and may
bind nothing. -/

/-- load in a file marked //declscope:private, used from another namespace. -/
def loadUnderPrivateFile : Input :=
  { kind := .packageLevel, exported := false, unexportedDefault := .shared, decl := none,
    block := none, type := none, file := some .«private» }

theorem stated_level_fix_rejected :
    loadUnderPrivateFile.scope = .«private» ∧ loadUnderPrivateFile.bindsAt .file = true ∧
      (loadUnderPrivateFile.set .decl (some .shared)).bindsAt .file = false := by decide

/-! ## A type and its members, through one run of -fix -/

/-- How another namespace reaches a declaration. -/
inductive Reach where
  /-- Nothing outside its namespace reaches it. -/
  | unreached
  /-- Something reaches it without spelling it: a conversion, an unkeyed literal, an
  interface it satisfies. The boundary rule does not read it. Surplus does. -/
  | unspelled
  /-- Another namespace spells it, only in an in-package test file. -/
  | spelledInTest
  /-- Another namespace spells it in a file every variant sees. -/
  | spelled
  deriving DecidableEq, Repr

/-- An ignore or the baseline answers the type's boundary report. -/
inductive Answer where
  | none
  | baseline
  /-- The type's ignore also silences its members' reports (`silencedByIgnore`). -/
  | ignore
  deriving DecidableEq, Repr

/-- A run of `-fix` applies what every variant of the package offers. The full pass sees
every file. A package with in-package test files has a partial pass too, which does not
see them (`unseenFiles.all`). -/
inductive Pass where
  | full
  | «partial»
  deriving DecidableEq, Repr

def Pass.sees : Pass → Reach → Bool
  | .full, .spelled => true
  | .full, .spelledInTest => true
  | .«partial», .spelled => true
  | _, _ => false

structure Member where
  exported : Bool
  /-- Its own directive, as the author wrote it. -/
  own : Dir
  reach : Reach
  /-- An ignore or the baseline answers its own boundary report. -/
  answered : Bool
  /-- Strict surplus would not judge it, for a reason apart from its scope. -/
  excused : Bool
  deriving DecidableEq, Repr

structure Run where
  unexportedDefault : Scope
  file : Dir
  /-- The block the type is declared in. -/
  block : Dir
  /-- The type's own directive. -/
  typeOwn : Dir
  typeExported : Bool
  typeReach : Reach
  /-- The package has in-package test files, so a partial pass runs too. -/
  testFiles : Bool
  typeAnswer : Answer
  unused : Mode
  /-- `rules.surplus`; `.strict` is the mode that judges each declaration. -/
  surplus : Mode
  /-- Surplus cannot read every file in any pass. -/
  blind : Bool
  members : List Member
  deriving DecidableEq, Repr

def Run.passes (r : Run) : List Pass := if r.testFiles then [.full, .«partial»] else [.full]

def Run.typeInput (r : Run) : Input :=
  { kind := .packageLevel, exported := r.typeExported, unexportedDefault := r.unexportedDefault,
    decl := r.typeOwn, block := r.block, type := none, file := r.file }

def Run.memberInput (r : Run) (m : Member) : Input :=
  { kind := .member, exported := m.exported, unexportedDefault := r.unexportedDefault,
    decl := m.own, block := r.block, type := r.typeOwn, file := r.file }

/-- `unboundAtScopeSite opts typ scope.Shared`: some member's own directive decides shared
for it, and the widened type would leave it binding nothing. -/
def Run.unbinds (r : Run) : Bool :=
  r.unused != .off && r.members.any fun m =>
    (r.memberInput m).boundAt == some .decl && (r.memberInput m).decided &&
      (r.memberInput m).scope == .shared

/-- `boundaryFindingFixOffered` on the type. -/
def Run.typeFixOffered (r : Run) : Bool := (r.typeInput).boundAt.isNone && !r.unbinds

/-- `boundaryFindingFixOffered` on a member, and not `subsumedByReport`. `widened` says the type's
fix is reported in this pass. A partial pass also defers to the full pass on a type the
default left private: only the full pass sees every crossing of it. -/
def Run.memberGate (r : Run) (p : Pass) (widened : Bool) (m : Member) : Bool :=
  (r.memberInput m).boundAt.isNone &&
    !(widened || p == .«partial» && r.typeInput.scope == .«private» &&
      r.typeInput.boundAt.isNone)

/-- `surplusNarrowedByTypeFix`: the members a type's fix narrows with //declscope:private,
in a pass where surplus reads every file. -/
def Run.narrowable (r : Run) (p : Pass) (m : Member) : Bool :=
  r.surplus == .strict && r.unexportedDefault == .«private» && p == .full && !r.blind &&
    !m.exported && (r.memberInput m).boundAt.isNone && m.reach == .unreached && !m.excused

/-- The pass reports the type's boundary finding with its fix. -/
def Run.typeWidens (r : Run) (p : Pass) : Bool :=
  r.typeInput.scope == .«private» && p.sees r.typeReach && r.typeFixOffered &&
    r.typeAnswer == .none

/-- The pass reports a member's boundary finding with the member's own fix. -/
def Run.memberFixWritten (r : Run) (p : Pass) (m : Member) : Bool :=
  (r.memberInput m).scope == .«private» && p.sees m.reach && !m.answered &&
    r.typeAnswer != .ignore && r.memberGate p (r.typeWidens p) m

/-! What the run writes: the union of what its passes offer. -/

def Run.typeFixed (r : Run) : Bool := r.passes.any r.typeWidens

def Run.memberFixed (r : Run) (m : Member) : Bool := r.passes.any fun p => r.memberFixWritten p m

def Run.narrowed (r : Run) (m : Member) : Bool :=
  r.passes.any fun p => r.typeWidens p && r.narrowable p m

def Run.typeOwnAfter (r : Run) : Dir := if r.typeFixed then some .shared else r.typeOwn

def Run.ownAfter (r : Run) (m : Member) : Dir :=
  if r.narrowed m then some .«private» else if r.memberFixed m then some .shared else m.own

def Run.typeAfter (r : Run) : Input := { r.typeInput with decl := r.typeOwnAfter }

def Run.memberAfter (r : Run) (m : Member) : Input :=
  { r.memberInput m with decl := r.ownAfter m, type := r.typeOwnAfter }

/-! ### Lemmas -/

private theorem full_mem_passes (r : Run) : Pass.full ∈ r.passes := by
  unfold Run.passes; split <;> simp

/-- What the partial pass widens, the full pass widens too. -/
private theorem typeWidens_full (r : Run) (p : Pass) (h : r.typeWidens p = true) :
    r.typeWidens .full = true := by
  cases p
  · exact h
  · cases hr : r.typeReach <;> simp_all [Run.typeWidens, Pass.sees]

private theorem typeFixed_full (r : Run) : r.typeFixed = r.typeWidens .full := by
  cases h : r.typeWidens .full
  · cases hf : r.typeFixed
    · rfl
    · obtain ⟨p, -, hp⟩ := List.any_eq_true.mp hf
      rw [typeWidens_full r p hp] at h
      exact absurd h (by decide)
  · exact List.any_eq_true.mpr ⟨.full, full_mem_passes r, h⟩

private theorem memberInput_unstated (r : Run) (m : Member)
    (h : (r.memberInput m).boundAt = none) :
    m.own = none ∧ r.typeOwn = none ∧ r.block = none ∧ r.file = none := by
  have hn := ((boundAt_names_the_decider _).2 h).2
  exact ⟨hn .decl (by simp [Run.memberInput, Kind.reach]),
    hn .type (by simp [Run.memberInput, Kind.reach]),
    hn .block (by simp [Run.memberInput, Kind.reach]),
    hn .file (by simp [Run.memberInput, Kind.reach])⟩

private theorem typeInput_unstated (r : Run) (h : r.typeInput.boundAt = none) :
    r.typeOwn = none ∧ r.block = none ∧ r.file = none := by
  have hn := ((boundAt_names_the_decider _).2 h).2
  exact ⟨hn .decl (by simp [Run.typeInput, Kind.reach]),
    hn .block (by simp [Run.typeInput, Kind.reach]),
    hn .file (by simp [Run.typeInput, Kind.reach])⟩

/-- Where the run widens the type, the type stated nothing, the default left it private,
and no member's directive would be left binding nothing. -/
private theorem typeFixed_facts (r : Run) (h : r.typeFixed = true) :
    r.typeOwn = none ∧ r.block = none ∧ r.file = none ∧ r.typeExported = false ∧
      r.unexportedDefault = .«private» ∧ r.unbinds = false := by
  rw [typeFixed_full] at h
  simp only [Run.typeWidens, Run.typeFixOffered, Bool.and_eq_true, beq_iff_eq,
    Option.isNone_iff_eq_none, Bool.not_eq_true'] at h
  obtain ⟨⟨⟨hs, -⟩, hb, hu⟩, -⟩ := h
  obtain ⟨ht, hbl, hf⟩ := typeInput_unstated r hb
  refine ⟨ht, hbl, hf, ?_, ?_, hu⟩ <;>
    cases he : r.typeExported <;> cases hd : r.unexportedDefault <;>
    simp_all [Run.typeInput, Input.scope, Input.chain, Input.at, Input.dflt, Kind.reach,
      resolve]

/-- A member's own fix is never written beside the type's: the narrower fix is subsumed.
With a narrowing, which only the type's fix makes, a member never carries two
insertions. -/
theorem member_fix_never_beside_type_fix (r : Run) (m : Member) (h : r.memberFixed m = true) :
    r.typeFixed = false := by
  obtain ⟨p, -, hp⟩ := List.any_eq_true.mp h
  rw [typeFixed_full]
  cases hw : r.typeWidens .full
  · rfl
  · exfalso
    cases p
    · simp_all [Run.memberFixWritten, Run.memberGate]
    · have hw' := hw
      simp only [Run.typeWidens, Run.typeFixOffered, Bool.and_eq_true, beq_iff_eq,
        Option.isNone_iff_eq_none] at hw'
      simp_all [Run.memberFixWritten, Run.memberGate]

private theorem narrowed_facts (r : Run) (m : Member) (h : r.narrowed m = true) :
    r.typeFixed = true ∧ m.own = none ∧ m.exported = false ∧ m.reach = .unreached := by
  obtain ⟨p, hp, hw⟩ := List.any_eq_true.mp h
  simp only [Bool.and_eq_true] at hw
  obtain ⟨hw, hn⟩ := hw
  simp only [Run.narrowable, Bool.and_eq_true, beq_iff_eq, Bool.not_eq_true',
    Option.isNone_iff_eq_none] at hn
  exact ⟨List.any_eq_true.mpr ⟨p, hp, hw⟩, (memberInput_unstated r m hn.1.1.2).1, hn.1.1.1.2,
    hn.1.2⟩

private theorem memberFixed_facts (r : Run) (m : Member) (h : r.memberFixed m = true) :
    (r.memberInput m).boundAt = none ∧ (r.memberInput m).scope = .«private» ∧
      m.reach ≠ .unreached := by
  obtain ⟨p, -, hp⟩ := List.any_eq_true.mp h
  simp only [Run.memberFixWritten, Run.memberGate, Bool.and_eq_true, beq_iff_eq,
    Option.isNone_iff_eq_none] at hp
  refine ⟨hp.2.1, hp.1.1.1.1, ?_⟩
  intro hr
  have := hp.1.1.1.2
  cases p <;> simp_all [Pass.sees]

/-! ### What the run leaves -/

/-- Every member that crossed and stated nothing stops crossing, whichever fix settles it:
the type's directive, or its own. The narrower fix is subsumed, never disabled: where the
type is answered, withheld, or crosses only in a test file the partial pass cannot see,
the member is fixed on its own. For any number of members. -/
theorem members_settle (r : Run) (m : Member) (hp : (r.memberInput m).scope = .«private»)
    (hs : Pass.full.sees m.reach = true) (hb : (r.memberInput m).boundAt = none)
    (ha : m.answered = false) (hi : r.typeAnswer ≠ .ignore) :
    (r.memberAfter m).scope = .shared := by
  obtain ⟨ho, ht, hbl, hf⟩ := memberInput_unstated r m hb
  have hn : r.narrowed m = false := by
    cases h : r.narrowed m
    · rfl
    · have := (narrowed_facts r m h).2.2.2
      simp_all [Pass.sees]
  cases hty : r.typeFixed
  · have hw : r.typeWidens .full = false := by rw [← typeFixed_full]; exact hty
    have hm : r.memberFixed m = true := by
      refine List.any_eq_true.mpr ⟨.full, full_mem_passes r, ?_⟩
      simp_all [Run.memberFixWritten, Run.memberGate]
    simp [Run.memberAfter, Run.ownAfter, Run.typeOwnAfter, hn, hm, hty, Run.memberInput,
      Input.scope, Input.chain, Input.at, Kind.reach, resolve]
  · cases hm : r.memberFixed m <;>
      simp [Run.memberAfter, Run.ownAfter, Run.typeOwnAfter, hn, hm, hty, Run.memberInput,
        Input.scope, Input.chain, Input.at, Kind.reach, resolve, ho]

/-- Every directive the run writes binds, under any mode of the unused rule: the type's,
a member's own, and a narrowing. -/
theorem inserted_directives_bind (r : Run) (m : Member) :
    (r.typeFixed = true → r.typeAfter.unusedAt r.unused .decl = false) ∧
    (r.memberFixed m = true → (r.memberAfter m).unusedAt r.unused .decl = false) ∧
    (r.narrowed m = true → (r.memberAfter m).unusedAt r.unused .decl = false) := by
  refine ⟨fun h => ?_, fun h => ?_, fun h => ?_⟩
  · obtain ⟨ht, hb, hf, he, hd, -⟩ := typeFixed_facts r h
    cases hu : r.unused <;>
      simp_all [Run.typeAfter, Run.typeOwnAfter, Run.typeInput, Input.unusedAt,
        Input.bindsAt, Input.withDefault, Input.set, Input.scope, Input.chain, Input.at,
        Input.dflt, Kind.reach, resolve]
  · obtain ⟨hb, hp, -⟩ := memberFixed_facts r m h
    have hty := member_fix_never_beside_type_fix r m h
    have hn : r.narrowed m = false := by
      cases hn : r.narrowed m
      · rfl
      · simp_all [(narrowed_facts r m hn).1]
    obtain ⟨ho, ht, hbl, hf⟩ := memberInput_unstated r m hb
    cases he : m.exported <;> cases hd : r.unexportedDefault <;> cases hu : r.unused <;>
      simp_all [Run.memberAfter, Run.ownAfter, Run.typeOwnAfter, Run.memberInput,
        Input.unusedAt, Input.bindsAt, Input.withDefault, Input.set, Input.scope,
        Input.chain, Input.at, Input.dflt, Kind.reach, resolve]
  · obtain ⟨hty, ho, he, -⟩ := narrowed_facts r m h
    obtain ⟨ht, hb, hf, -, hd, -⟩ := typeFixed_facts r hty
    cases hu : r.unused <;>
      simp_all [Run.memberAfter, Run.ownAfter, Run.typeOwnAfter, Run.memberInput,
        Input.unusedAt, Input.bindsAt, Input.withDefault, Input.set, Input.scope,
        Input.chain, Input.at, Input.dflt, Kind.reach, resolve]

/-- Every directive an author wrote on a member, and the unused rule did not report, is
still not reported once the run widens the type. This is why the type's fix is withheld
over a member's own //declscope:shared. -/
theorem authored_directives_stay_bound (r : Run) (m : Member) (hm : m ∈ r.members)
    (ho : m.own.isSome = true) (h : (r.memberInput m).unusedAt r.unused .decl = false) :
    (r.memberAfter m).unusedAt r.unused .decl = false := by
  have hn : r.narrowed m = false := by
    cases hn : r.narrowed m
    · rfl
    · simp_all [(narrowed_facts r m hn).2.1]
  have hf : r.memberFixed m = false := by
    cases hf : r.memberFixed m
    · rfl
    · have := memberInput_unstated r m (memberFixed_facts r m hf).1
      simp_all
  cases hty : r.typeFixed
  · simp_all [Run.memberAfter, Run.ownAfter, Run.typeOwnAfter, Run.memberInput]
  · obtain ⟨ht, hb, hfi, -, hd, hu⟩ := typeFixed_facts r hty
    have hu' := hu
    simp only [Run.unbinds, Bool.and_eq_false_iff, bne_eq_false_iff_eq] at hu'
    rcases hu' with hoff | hany
    · simp_all [Input.unusedAt]
    · have hmm := List.any_eq_false.mp hany m hm
      rcases hown : m.own with _ | s
      · simp_all
      · cases s <;> cases he : m.exported <;> cases hmo : r.unused <;>
          simp_all [Run.memberAfter, Run.ownAfter, Run.typeOwnAfter, Run.memberInput,
            Input.unusedAt, Input.bindsAt, Input.decided, Input.boundAt, Input.withDefault,
            Input.set, Input.scope, Input.chain, Input.at, Input.dflt, Kind.reach, resolve,
            List.find?]

/-- No crossing appears that the run did not start with: a narrowed member is one no other
namespace reaches, and every other edit states shared. -/
theorem no_new_boundary (r : Run) (m : Member) :
    (r.typeAfter.scope = .«private» → r.typeInput.scope = .«private») ∧
    ((r.memberAfter m).scope = .«private» → Pass.full.sees m.reach = true →
      (r.memberInput m).scope = .«private») := by
  constructor
  · intro h
    cases hs : r.typeInput.scope
    · have hat : ∀ l, r.typeAfter.at l = r.typeInput.at l ∨ r.typeAfter.at l = some .shared := by
        intro l
        cases l <;> first
          | (left; rfl)
          | (by_cases hf : r.typeFixed = true <;>
              simp [Run.typeAfter, Input.at, Run.typeOwnAfter, Run.typeInput, hf])
      have := resolve_restated r.typeInput.kind.reach r.typeInput.at r.typeAfter.at .shared
        r.typeInput.dflt hat hs
      have e : r.typeAfter.scope = resolve (r.typeInput.kind.reach.map r.typeAfter.at)
          r.typeInput.dflt := rfl
      rw [e, this] at h
      cases h
    · rfl
  · intro h hs
    have hn : r.narrowed m = false := by
      cases hn : r.narrowed m
      · rfl
      · have := (narrowed_facts r m hn).2.2.2
        simp_all [Pass.sees]
    cases hb : (r.memberInput m).scope
    · have hat : ∀ l, (r.memberAfter m).at l = (r.memberInput m).at l ∨
          (r.memberAfter m).at l = some .shared := by
        intro l
        cases l <;> first
          | (left; rfl)
          | (by_cases hf : r.memberFixed m = true <;> by_cases ht : r.typeFixed = true <;>
              simp [Run.memberAfter, Input.at, Run.typeOwnAfter, Run.ownAfter, Run.memberInput,
                hn, hf, ht])
      have := resolve_restated (r.memberInput m).kind.reach (r.memberInput m).at
        (r.memberAfter m).at .shared (r.memberInput m).dflt hat hb
      have e : (r.memberAfter m).scope = resolve ((r.memberInput m).kind.reach.map
          (r.memberAfter m).at) (r.memberInput m).dflt := rfl
      rw [e, this] at h
      cases h
    · rfl

/-- Under strict, where surplus reads every file, no member that strict would judge is
left taking shared from the type's new directive: the fix narrows it in the same edit. -/
theorem no_new_strict_surplus (r : Run) (m : Member)
    (hbl : r.blind = false) (hst : r.surplus = .strict) (hty : r.typeFixed = true)
    (he : m.exported = false) (hr : m.reach = .unreached) (hx : m.excused = false) :
    (r.memberAfter m).boundAt ≠ some .type := by
  obtain ⟨ht, hb, hf, -, hd, -⟩ := typeFixed_facts r hty
  have hw : r.typeWidens .full = true := by rw [← typeFixed_full]; exact hty
  rcases ho : m.own with _ | s
  · have hn : r.narrowed m = true := by
      refine List.any_eq_true.mpr ⟨.full, full_mem_passes r, ?_⟩
      simp_all [Run.narrowable, Run.memberInput, Input.boundAt, Input.at, Kind.reach,
        List.find?]
    simp [Run.memberAfter, Run.ownAfter, hn, Input.boundAt, Input.at, Kind.reach,
      Run.memberInput]
  · have hn : r.narrowed m = false := by
      cases hn : r.narrowed m
      · rfl
      · simp_all [(narrowed_facts r m hn).2.1]
    have hf' : r.memberFixed m = false := by
      cases hf' : r.memberFixed m
      · rfl
      · have := memberInput_unstated r m (memberFixed_facts r m hf').1
        simp_all
    simp [Run.memberAfter, Run.ownAfter, hn, hf', ho, Input.boundAt, Input.at, Kind.reach,
      Run.memberInput]

/-! ### Rejected rules

Each drops one guard of the run, and leaves a directive the unused rule reports, on a
concrete run. -/

def bothCrossMember : Member :=
  { exported := false, own := none, reach := .spelled, answered := false, excused := false }

/-- A type and a member, both unexported and spelled from another namespace. -/
def bothCross : Run :=
  { unexportedDefault := .«private», file := none, block := none, typeOwn := none,
    typeExported := false, typeReach := .spelled, testFiles := false, typeAnswer := .none,
    unused := .loose, surplus := .off, blind := false,
    members := [bothCrossMember] }

/-- Without the subsumption, both fixes are written, and the member's directive binds
nothing under the type's. -/
theorem unsubsumed_rule_rejected :
    bothCross.typeFixed = true ∧ bothCross.memberGate .full false bothCrossMember = true ∧
      ({ bothCross.memberInput bothCrossMember with
          decl := some .shared, type := some .shared }).unusedAt .loose .decl = true := by
  decide +kernel

/-- The type is spelled from another namespace only in a test file. The partial pass does
not see that, so it does not widen the type. -/
def testOnlyTypeCrossing : Run := { bothCross with typeReach := .spelledInTest, testFiles := true }

/-- Without the partial pass's deferral, it writes the member's own fix, the full pass
widens the type, and the member's directive binds nothing. -/
theorem undeferred_partial_rule_rejected :
    testOnlyTypeCrossing.typeFixed = true ∧
      testOnlyTypeCrossing.typeWidens .«partial» = false ∧
      (testOnlyTypeCrossing.memberInput bothCrossMember).boundAt.isNone = true ∧
      testOnlyTypeCrossing.memberGate .«partial» false bothCrossMember = false ∧
      ({ testOnlyTypeCrossing.memberInput bothCrossMember with
          decl := some .shared, type := some .shared }).unusedAt .loose .decl = true := by
  decide +kernel

/-- An unexported member that states //declscope:shared under a crossing type. -/
def ownSharedMember : Member :=
  { exported := false, own := some .shared, reach := .unreached, answered := false,
    excused := false }

def typeOverOwnShared : Run := { bothCross with members := [ownSharedMember] }

/-- Without the guard, the type's fix leaves the member's directive binding nothing. With
it, the fix is withheld. -/
theorem unbound_guard_rejected :
    typeOverOwnShared.unbinds = true ∧ typeOverOwnShared.typeFixed = false ∧
      (typeOverOwnShared.memberInput ownSharedMember).unusedAt .loose .decl = false ∧
      ({ typeOverOwnShared.memberInput ownSharedMember with
          type := some .shared }).unusedAt .loose .decl = true := by
  decide +kernel

/-! ## The tables the differential tests read -/

def bools : List Bool := [false, true]
def Dir.all : List Dir := [none, some .shared, some .«private»]
def Scope.all : List Scope := [.shared, .«private»]
def Kind.all : List Kind := [.packageLevel, .member, .method]
def Mode.all : List Mode := [.off, .loose, .strict]
def Reach.all : List Reach := [.unreached, .unspelled, .spelledInTest, .spelled]
def Pass.all : List Pass := [.full, .«partial»]

/-- Every input of resolution, once each: 3 · 2 · 2 · 3⁴ = 972 of them. -/
def Input.all : List Input :=
  Kind.all.flatMap fun kind => bools.flatMap fun exported =>
  Scope.all.flatMap fun unexportedDefault =>
  Dir.all.flatMap fun decl => Dir.all.flatMap fun block =>
  Dir.all.flatMap fun type => Dir.all.map fun file =>
  { kind, exported, unexportedDefault, decl, block, type, file }

/-- Every list of up to two members drawn from `ms`. -/
def upToTwo (ms : List Member) : List (List Member) :=
  [[]] ++ ms.map (fun m => [m]) ++ ms.flatMap fun a => ms.map fun b => [a, b]

/-- A run whose other fields the table does not vary. -/
def Run.base : Run :=
  { unexportedDefault := .«private», file := none, block := none, typeOwn := none,
    typeExported := false, typeReach := .unreached, testFiles := false, typeAnswer := .none,
    unused := .off, surplus := .off, blind := false, members := [] }

def Member.base : Member :=
  { exported := false, own := none, reach := .unreached, answered := false, excused := false }

/-- The inputs `typeFixOffered` reads: the type's chain, `rules.unused`, and up to two
members, each exported or not, with each directive. 108 · 3 · 43 = 13932 of them. -/
def Run.typeFixTable : List Run :=
  let ms := bools.flatMap fun exported => Dir.all.map fun own =>
    { Member.base with exported, own }
  bools.flatMap fun typeExported => Scope.all.flatMap fun unexportedDefault =>
  Dir.all.flatMap fun typeOwn => Dir.all.flatMap fun block => Dir.all.flatMap fun file =>
  Mode.all.flatMap fun unused => (upToTwo ms).map fun members =>
  { Run.base with typeExported, unexportedDefault, typeOwn, block, file, unused, members }

/-- The inputs `narrowable` reads, for a type that states nothing: 3 · 2 · 2 · 2 · 2353
= 56472 of them. -/
def Run.narrowTable : List (Pass × Run) :=
  let ms := bools.flatMap fun exported => Dir.all.flatMap fun own =>
    Reach.all.flatMap fun reach => bools.map fun excused =>
    { Member.base with exported, own, reach, excused }
  Pass.all.flatMap fun p => Mode.all.flatMap fun surplus =>
  Scope.all.flatMap fun unexportedDefault => bools.flatMap fun blind =>
  (upToTwo ms).map fun members =>
  (p, { Run.base with surplus, unexportedDefault, blind, testFiles := true, members })

/-- The inputs `memberGate` reads: 2 · 2 · 108 · 6 = 2592 of them. -/
def Run.memberTable : List (Pass × Bool × Run × Member) :=
  Pass.all.flatMap fun p => bools.flatMap fun widened =>
  bools.flatMap fun typeExported => Scope.all.flatMap fun unexportedDefault =>
  Dir.all.flatMap fun typeOwn => Dir.all.flatMap fun block => Dir.all.flatMap fun file =>
  bools.flatMap fun exported => Dir.all.map fun own =>
  let m : Member := { Member.base with exported, own }
  (p, widened,
    { Run.base with
      typeExported, unexportedDefault, typeOwn, block, file, testFiles := true,
      members := [m] }, m)

end Declscope.Scope
