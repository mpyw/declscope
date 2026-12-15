import Declscope.Unused

/-!
# surplus: a //declscope:shared that nothing outside its namespace uses

The model of the retired spec `surplus_strict`. The Go code is `computeSurplus`,
`computeSurplusDeclarations` and `surplusEnclosed` in `internal/surplus.go`.

A //declscope:shared directive **groups** the declarations that take their scope from it.
The rule makes two findings:

| Finding | Mode | Made when |
| --- | --- | --- |
| loose, on the directive | `loose`, `strict` | no declaration of the group is exported or reached, in a pass that reads every file |
| strict, on one declaration | `strict` | the declaration is unexported, takes shared from an enclosing level under the private default, is not reached, and the loose finding is not made on its directive |

*Reached* is `surplusState.reachesOutside`: another namespace spells the declaration, or
reaches it on a path that spells nothing (an interface it satisfies, a conversion, an unkeyed
literal), or a directive names it as text. A source the analysis never reads (an unread test
file, a build-excluded file, cgo, assembly) switches the rule off for the package
(`seesAll`).

The strict finding's fix inserts //declscope:private on the declaration. It is withheld where
the directive would then bind nothing, and where a member of a narrowed type states its own
//declscope:private.

What the model leaves out, as the Go tests pin it: which paths count as reached, and the
suppressors of the strict finding that do not read scope (another name of the same entry is
reached, a type's member keeps it, it is `main`). `TestSurplusAgreesWithLean` holds the two
findings and the fix to the model for a `var ( ... )` block and its file.
-/

namespace Declscope.Surplus

open Declscope.Scope
open Declscope.Unused (Site Decl)

/-- A declaration that takes its scope from a //declscope:shared directive. -/
structure Member where
  exported : Bool
  /-- A path the rule counts reaches it from another namespace. -/
  reached : Bool
  deriving DecidableEq, Repr

/-- The loose finding on a directive, given what takes its scope from it. -/
def looseFires (seesAll : Bool) (group : List Member) : Bool :=
  seesAll && !group.isEmpty && group.all fun m => !m.exported && !m.reached

/-- The strict finding on `x`, a member of `group`. `enclosed` says it takes shared from a
directive it did not write, under the private default. -/
def strictFires (seesAll enclosed : Bool) (group : List Member) (x : Member) : Bool :=
  seesAll && enclosed && !x.exported && !x.reached && !looseFires seesAll group

/-! ## What the rule may say -/

/-- Neither finding is made of a declaration another namespace reaches. `reaches` is the
truth, which no guard reads. Every reach shows on a path the rule counts, or comes from a
source the analysis never reads. -/
theorem never_reports_reachable (seesAll enclosed : Bool) (group : List Member)
    (reaches : Member → Prop)
    (h : ∀ m ∈ group, reaches m → m.reached = true ∨ seesAll = false) :
    (looseFires seesAll group = true → ∀ m ∈ group, ¬ reaches m) ∧
      (∀ x ∈ group, strictFires seesAll enclosed group x = true → ¬ reaches x) := by
  constructor
  · intro hf m hm hr
    simp only [looseFires, Bool.and_eq_true, Bool.not_eq_true', List.all_eq_true] at hf
    have := hf.2 m hm
    rcases h m hm hr with h' | h' <;> simp_all
  · intro x hx hf hr
    simp only [strictFires, Bool.and_eq_true, Bool.not_eq_true'] at hf
    rcases h x hx hr with h' | h' <;> simp_all

/-- The fix never makes the loose finding: narrowing any number of declarations the strict
finding reports leaves the directive's group with what kept it quiet. -/
theorem fix_never_fires_loose (seesAll : Bool) (enclosed : Member → Bool) (group : List Member)
    (narrowed : Member → Bool)
    (h : ∀ x ∈ group, narrowed x = true → strictFires seesAll (enclosed x) group x = true)
    (hn : ∃ x ∈ group, narrowed x = true) :
    looseFires seesAll (group.filter fun m => !narrowed m) = false := by
  obtain ⟨x, hx, hnx⟩ := hn
  have hq := h x hx hnx
  simp only [strictFires, Bool.and_eq_true, Bool.not_eq_true'] at hq
  have hl := hq.2
  cases hs : seesAll
  · simp [looseFires]
  · simp only [looseFires, hs, Bool.true_and, Bool.and_eq_false_iff, Bool.not_eq_false',
      List.isEmpty_iff, List.all_eq_false] at hl ⊢
    rcases hl with hl | ⟨y, hy, hq'⟩
    · exact absurd (hl ▸ hx) (by simp)
    · right
      refine ⟨y, List.mem_filter.mpr ⟨hy, ?_⟩, hq'⟩
      cases hny : narrowed y
      · rfl
      · have := h y hy hny
        simp only [strictFires, Bool.and_eq_true, Bool.not_eq_true'] at this
        simp_all
/-! ## What the fix leaves -/

/-- The inserted //declscope:private settles the strict finding: the declaration takes its
scope from its own directive now. The unused rule does not report the insertion, under any
mode: deleting it would hand the declaration the enclosing //declscope:shared. -/
theorem narrowing_binds_and_settles (i : Input) (m : Mode) (hs : i.scope = .shared)
    (he : i.exported = false) (hb : i.boundAt ≠ none) (hd : i.decl = none) :
    (i.set .decl (some .«private»)).scope = .«private» ∧
      (i.set .decl (some .«private»)).boundAt = some .decl ∧
      (i.set .decl (some .«private»)).unusedAt m .decl = false := by
  rcases i with ⟨k, e, u, dc, b, t, f⟩
  simp only at he hd
  subst he hd
  cases k <;> cases u <;> rcases b with _ | (_ | _) <;> rcases t with _ | (_ | _) <;>
    rcases f with _ | (_ | _) <;> cases m <;>
    simp_all [Input.set, Input.scope, Input.chain, Input.boundAt, Input.at, Input.dflt,
      Input.unusedAt, Input.bindsAt, Input.withDefault, Kind.reach, resolve, List.find?] <;>
    decide

/-- The site after the fix: each declaration of `narrowed` states //declscope:private. -/
def narrowSite (stated : Scope) (beyond : List Dir) (kept narrowed : List Decl) : Site :=
  ⟨stated, beyond, kept ++ narrowed.map fun x => { x with nearer := some .«private» :: x.nearer }⟩

/-- Where a declaration the fix leaves alone still binds the directive, the directive still
binds once the others are narrowed, so the unused rule reports nothing new. This is the
guard of the fix: something else under the directive still decides. -/
theorem narrowing_keeps_directive_bound (stated : Scope) (beyond : List Dir)
    (kept narrowed : List Decl) (h : (Site.mk stated beyond kept).bound = true) :
    (narrowSite stated beyond kept narrowed).bound = true := by
  simp only [Site.bound, narrowSite, List.any_append, Bool.or_eq_true] at h ⊢
  exact Or.inl h

/-- A //declscope:shared block holding an unexported spec and an exported one, under the
private default. Only the unexported spec binds the block's directive. -/
def blockOverTwo : Site := ⟨.shared, [none], [⟨[none], false⟩, ⟨[none], true⟩]⟩

/-- The exported spec keeps the loose finding quiet, so strict reports the other. Narrowing
it would leave the block's directive binding nothing. -/
theorem unguarded_narrowing_rule_rejected :
    strictFires true true [⟨false, false⟩, ⟨true, false⟩] ⟨false, false⟩ = true ∧
      blockOverTwo.unused .loose .«private» = false ∧
      (narrowSite .shared [none] [⟨[none], true⟩] [⟨[none], false⟩]).unused .loose .«private» =
        true := by
  decide

/-- An unexported field that states //declscope:private, of a type that takes shared from
its block, under the private default. -/
def ownPrivateUnderSharedBlock : Input :=
  { kind := .member, exported := false, unexportedDefault := .«private», decl := some .«private»,
    block := some .shared, type := none, file := none }

/-- Narrowing the type would leave the field's own //declscope:private binding nothing. -/
theorem member_private_rule_rejected :
    ownPrivateUnderSharedBlock.unusedAt .loose .decl = false ∧
      (ownPrivateUnderSharedBlock.set .type (some .«private»)).unusedAt .loose .decl = true := by
  decide

/-- Where no member's own directive decides private for it, narrowing its type leaves every
member's own directive the unused rule did not report still unreported. This is the guard
of the fix on a type (`unboundAtScopeSite`). -/
theorem narrowed_type_keeps_member_directives (i : Input) (m : Mode) (hk : i.kind = .member)
    (ht : i.type = none)
    (hg : ¬ (i.boundAt = some .decl ∧ i.decided = true ∧ i.scope = .«private»))
    (h : i.unusedAt m .decl = false) :
    (i.set .type (some .«private»)).unusedAt m .decl = false := by
  rcases i with ⟨k, e, u, dc, b, t, f⟩
  simp only at hk ht
  subst hk ht
  cases e <;> cases u <;> rcases dc with _ | (_ | _) <;> rcases b with _ | (_ | _) <;>
    rcases f with _ | (_ | _) <;> cases m <;>
    simp_all [Input.set, Input.scope, Input.chain, Input.boundAt, Input.at, Input.dflt,
      Input.unusedAt, Input.bindsAt, Input.decided, Input.withDefault, Kind.reach, resolve,
      List.find?] <;>
    decide

/-! ## The unused rule's deletion, where surplus reads the directive

`Unused.Removal` withholds the deletion of a //declscope:shared under surplus on two more
guards. `Unused.fix_joins_no_shared_directive` says what the first one keeps. -/

/-- A //declscope:shared block restating a //declscope:shared file, under the private
default. The block's spec is reached. Another declaration of the file, quiet, takes the
file's directive. -/
def restatingBlock : Site := ⟨.shared, [some .shared], [⟨[], false⟩]⟩

/-- Deleting the block's directive would hand its reached spec to the file's directive,
and the loose finding on the file's directive would go. -/
theorem restated_outer_rule_rejected :
    restatingBlock.redundant .«private» = true ∧ restatingBlock.restatesOuter = true ∧
      looseFires true [⟨false, false⟩] = true ∧
      looseFires true [⟨false, true⟩, ⟨false, false⟩] = false ∧
      ({ stated := .shared, redundant := true, boundary := true, surplus := true,
          restatesOuter := true, outerStuck := false, testFiles := false, takers := [] } :
        Unused.Removal).deleted = false := by
  decide

/-- A //declscope:shared file under the shared default, over one quiet declaration that an
ignore of surplus covers. -/
def ignoredFile : Site := ⟨.shared, [], [⟨[], false⟩]⟩

/-- The loose finding on the directive is made, and the ignore answers it. Deleting the
directive leaves the declaration under no directive, so no finding of surplus can name it,
and the ignore would answer nothing. -/
theorem surplus_ignore_rule_rejected :
    ignoredFile.redundant .shared = true ∧ looseFires true [⟨false, false⟩] = true ∧
      Unused.firstStated (ignoredFile.without ⟨[], false⟩) = none ∧
      ({ stated := .shared, redundant := true, boundary := true, surplus := true,
          restatesOuter := false, outerStuck := false, testFiles := false,
          takers := [⟨.unreached, false, true⟩] } : Unused.Removal).deleted = false := by
  decide

/-! ## The table the differential test reads -/

/-- A spec of a `var ( ... )` block. -/
structure Spec where
  exported : Bool
  own : Dir
  /-- Another namespace spells it. -/
  reached : Bool
  deriving DecidableEq, Repr

/-- A file as `TestSurplusAgreesWithLean` writes it: a file directive, and a `var ( ... )`
block with its directive and its specs. -/
structure Layout where
  unexportedDefault : Scope
  surplus : Mode
  unused : Mode
  /-- The pass reads every file: no file the build excludes writes a name. -/
  seesAll : Bool
  file : Dir
  block : Dir
  specs : List Spec
  deriving DecidableEq, Repr

def Layout.input (L : Layout) (x : Spec) : Input :=
  { kind := .packageLevel, exported := x.exported, unexportedDefault := L.unexportedDefault,
    decl := x.own, block := L.block, type := none, file := L.file }

def Spec.member (x : Spec) : Member := ⟨x.exported, x.reached⟩

/-- What takes its scope from the directive that decides `x`'s, when that is a
//declscope:shared. A spec's own directive is its own. -/
def Layout.groupOf (L : Layout) (x : Spec) : List Spec :=
  match (L.input x).boundAt with
  | some .decl => [x]
  | lvl => L.specs.filter fun y => (L.input y).boundAt == lvl

def Layout.looseOn (L : Layout) (g : List Spec) : Bool :=
  L.surplus != .off && looseFires L.seesAll (g.map Spec.member)

/-- The loose finding on the directive at `l`, block or file. -/
def Layout.looseAt (L : Layout) (l : Level) (d : Dir) : Bool :=
  d == some .shared &&
    L.looseOn (L.specs.filter fun y => (L.input y).boundAt == some l)

/-- The loose finding on a spec's own directive. -/
def Layout.looseOwn (L : Layout) (x : Spec) : Bool := x.own == some .shared && L.looseOn [x]

/-- Shared, from the block or the file, under the private default (`surplusEnclosed`). -/
def Layout.enclosed (L : Layout) (x : Spec) : Bool :=
  L.unexportedDefault == .«private» && (L.input x).scope == .shared &&
    ((L.input x).boundAt == some .block || (L.input x).boundAt == some .file)

def Layout.strict (L : Layout) (x : Spec) : Bool :=
  L.surplus == .strict &&
    strictFires L.seesAll (L.enclosed x) ((L.groupOf x).map Spec.member) x.member

/-- The site of the directive at the block or the file, with each spec's own directive
replaced by `own`. -/
def Layout.site (L : Layout) (l : Level) (s : Scope) (own : Spec → Dir) : Site :=
  match l with
  | .file => ⟨s, [], L.specs.map fun x => ⟨[own x, L.block], x.exported⟩⟩
  | _ => ⟨s, [L.file], L.specs.map fun x => ⟨[own x], x.exported⟩⟩

/-- The strict finding on `x` carries the fix. -/
def Layout.fix (L : Layout) (x : Spec) : Bool :=
  L.strict x &&
    match (L.input x).boundAt with
    | some l =>
      let before := (L.site l .shared Spec.own).bound
      let after := (L.site l .shared fun y => if L.strict y then some .«private» else y.own).bound
      -- A block's unused report names each spec that takes its scope, so narrowing one
      -- rewords it while the unused rule is on.
      let rewords := L.unused != .off && l == .block
      after || !before && !rewords
    | none => false

def Spec.all : List Spec :=
  bools.flatMap fun exported => Dir.all.flatMap fun own => bools.map fun reached =>
  { exported, own, reached }

/-- Every list of up to two specs: 1 + 12 + 144 = 157 of them. -/
def specLists : List (List Spec) :=
  [[]] ++ Spec.all.map (fun x => [x]) ++ Spec.all.flatMap fun a => Spec.all.map fun b => [a, b]

/-- `rules.unused` is read only by the strict fix, and only whether it reports, so it is off
or strict, under strict surplus alone: 2 · 4 · 2 · 9 · 157 = 22608 layouts. -/
def Layout.all : List Layout :=
  Scope.all.flatMap fun unexportedDefault =>
  [(Mode.off, Mode.strict), (.loose, .strict), (.strict, .off), (.strict, .strict)].flatMap
    fun (surplus, unused) => bools.flatMap fun seesAll =>
  Dir.all.flatMap fun file => Dir.all.flatMap fun block => specLists.map fun specs =>
  { unexportedDefault, surplus, unused, seesAll, file, block, specs }

end Declscope.Surplus
