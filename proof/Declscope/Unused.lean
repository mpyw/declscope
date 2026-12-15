import Declscope.Scope

/-!
# The unused rule on a scope directive, and the fix that deletes it

The model of the retired spec `unused_modes`. The Go code is `bindAtScopeSite`, `judgeAtScopeSite`,
`reportUnusedScopeSites` and `scopesiteRemovals.decide` in `internal/scopesite.go`.

A **site** is one directive comment and everything it reaches. Each declaration it reaches
reads a chain of levels: the levels nearer than the directive (`Decl.nearer`), the
directive, and then the levels beyond it (`Site.beyond`). Everything a directive reaches
falls through to the same levels beyond it: a field's chain passes its type's directive and
then the type's block and file.

`rules.unused` judges a site three ways:

| Mode | Reports |
| --- | --- |
| `off` | nothing |
| `loose` | a directive that binds nothing: no declaration takes its scope (`Decl.takes`) and loses it to a deletion, under some value of `defaults.unexported` |
| `strict` | also a redundant directive: everything it reaches, shadowed or not, would take the scope it names from the levels beyond it, under the default in force |

Loose reads no default: `Site.bound` takes none, so a change of `defaults.unexported`
changes no loose report. Strict reads it on purpose.

**The fix.** Under strict, a redundant directive is deleted. `deletions_keep_scope` says
every declaration keeps its scope, for a chain of any length and any number of deleted
levels. `fix_keeps_nearer_judgment` says a nearer directive keeps its strict verdict. The
fix is still withheld where deleting the directive would change another report
(`Removal.offered`):

| Guard | The report it protects |
| --- | --- |
| a taker crosses and is private | the boundary report names the level that decided (`unguarded_crossing_rule_rejected`) |
| the pass does not read every file | a crossing the other variant sees (`partial_pass_rule_rejected`) |
| private, and a boundary fix widens a taker's type | the taker's scope (`owner_widened_rule_rejected`) |
| the next level out is reported and keeps its report | that report (`stuck_outer_rule_rejected`) |
| shared under surplus, the next level out is shared | surplus's report on that directive (`Surplus.lean`) |
| shared under surplus, an ignore of surplus on a taker | the ignore's own unused report (`Surplus.lean`) |

`TestUnusedAgreesWithLean` and `TestRemovalAgreesWithLean` hold the Go code to the model.
-/

namespace Declscope.Unused

open Declscope.Scope

/-- A declaration a directive reaches: the levels nearer than the directive, nearest first,
and whether its name is exported. -/
structure Decl where
  nearer : List Dir
  exported : Bool
  deriving DecidableEq, Repr

/-- A scope directive, the levels beyond it, and the declarations it reaches. -/
structure Site where
  stated : Scope
  beyond : List Dir
  reach : List Decl
  deriving DecidableEq, Repr

/-- Exportedness decides the default and nothing else. -/
def Decl.dflt (x : Decl) (d : Scope) : Scope := if x.exported then .shared else d

/-- The declaration takes its scope from the directive: no nearer level states one. -/
def Decl.takes (x : Decl) : Bool := x.nearer.all Option.isNone

def Site.chain (s : Site) (x : Decl) : List Dir := x.nearer ++ some s.stated :: s.beyond

def Site.without (s : Site) (x : Decl) : List Dir := x.nearer ++ s.beyond

/-- The loose test: some declaration takes the directive's scope, and deleting the directive
changes that scope under some value of `defaults.unexported`. -/
def Site.bound (s : Site) : Bool :=
  s.reach.any fun x => x.takes && Scope.all.any fun d =>
    resolve (s.chain x) (x.dflt d) != resolve (s.without x) (x.dflt d)

/-- Something the directive reaches, shadowed or not, would take another scope from the
levels beyond it, under the default `d`. -/
def Site.needed (s : Site) (d : Scope) : Bool :=
  s.reach.any fun x => s.stated != resolve s.beyond (x.dflt d)

/-- The strict test: the directive reaches something, and nothing it reaches needs it. -/
def Site.redundant (s : Site) (d : Scope) : Bool := !s.reach.isEmpty && !s.needed d

def Site.unused (s : Site) (m : Mode) (d : Scope) : Bool :=
  match m with
  | .off => false
  | .loose => !s.bound
  | .strict => !s.bound || s.redundant d

/-! ## What the deletion leaves -/

/-- A chain as written, each level marked with whether the run deletes its directive. -/
abbrev Marked := List (Dir × Bool)

def written (c : Marked) : List Dir := c.map (·.1)

/-- The levels the run leaves. -/
def left (c : Marked) : List Dir := (c.filter fun l => !l.2).map (·.1)

/-- Every level the run deletes states the scope that the levels beyond it give, as
written. This is what `Site.redundant` asks of each declaration the directive reaches. -/
def Deletable : Marked → Scope → Prop
  | [], _ => True
  | (l, del) :: rest, d => (del = true → l = some (resolve (written rest) d)) ∧ Deletable rest d

/-- One run deletes any number of redundant directives, and every declaration keeps its
scope, for a chain of any length. -/
theorem deletions_keep_scope (c : Marked) (d : Scope) (h : Deletable c d) :
    resolve (left c) d = resolve (written c) d := by
  induction c with
  | nil => rfl
  | cons hd rest ih =>
    obtain ⟨l, del⟩ := hd
    obtain ⟨hl, hr⟩ := h
    cases del with
    | true =>
      have e : l = some (resolve (written rest) d) := hl rfl
      subst e
      simp only [left, written, List.filter_cons, Bool.not_true, List.map_cons, resolve] at ih ⊢
      exact ih hr
    | false =>
      have := ih hr
      cases l with
      | none => simpa [left, written, resolve] using this
      | some s => simp [left, written, resolve]

/-- A level stated beyond the declaration's nearer levels stays where it is once deleted,
when it states what the levels beyond it give. -/
private theorem resolve_drop (pre post : List Dir) (s d : Scope) (h : s = resolve post d) :
    resolve (pre ++ post) d = resolve (pre ++ some s :: post) d := by
  induction pre with
  | nil => simp [resolve, h]
  | cons x rest ih =>
    cases x with
    | none => simpa [resolve] using ih
    | some t => rfl

/-- Deleting a redundant directive keeps the scope of every declaration it reaches, shadowed
or not. -/
theorem fix_keeps_every_scope (s : Site) (d : Scope) (h : s.redundant d = true) :
    ∀ x ∈ s.reach, resolve (s.without x) (x.dflt d) = resolve (s.chain x) (x.dflt d) := by
  intro x hx
  have hn : s.needed d = false := by
    simp only [Site.redundant, Bool.and_eq_true, Bool.not_eq_true'] at h
    exact h.2
  have := List.any_eq_false.mp hn x hx
  exact resolve_drop _ _ _ _ (by simpa using this)

private theorem any_congr_mem {α} {l : List α} {f g : α → Bool} (h : ∀ x ∈ l, f x = g x) :
    l.any f = l.any g := by
  induction l with
  | nil => rfl
  | cons a rest ih =>
    simp only [List.any_cons, h a (by simp), ih fun x hx => h x (by simp [hx])]

private theorem resolve_none_prefix (pre r : List Dir) (d : Scope) (h : ∀ y ∈ pre, y = none) :
    resolve (pre ++ r) d = resolve r d := by
  induction pre with
  | nil => rfl
  | cons y rest ih =>
    have hy : y = none := h y (by simp)
    subst hy
    exact ih fun z hz => h z (by simp [hz])

private theorem resolve_stated_prefix (pre r₁ r₂ : List Dir) (d : Scope)
    (h : ¬ ∀ y ∈ pre, y = none) : resolve (pre ++ r₁) d = resolve (pre ++ r₂) d := by
  induction pre with
  | nil => simp at h
  | cons y rest ih =>
    cases y with
    | none =>
      simp only [List.cons_append, resolve]
      exact ih fun hall => h fun z hz => by
        simp only [List.mem_cons] at hz
        rcases hz with hz | hz
        · exact hz
        · exact hall z hz
    | some t => rfl

private theorem takes_nearer (x : Decl) (h : x.takes = true) : ∀ y ∈ x.nearer, y = none := by
  intro y hy
  have := List.all_eq_true.mp h y hy
  simpa using this

/-- A nearer directive keeps its strict verdict when a redundant directive beyond it is
deleted. `n` is the nearer directive. Everything it reaches, the deleted directive reaches
too, and the deleted directive states `s`, beyond the levels `mid`. -/
theorem fix_keeps_nearer_judgment (n : Site) (mid post : List Dir) (s d : Scope)
    (hb : n.beyond = mid ++ some s :: post) (hr : ∀ x ∈ n.reach, s = resolve post (x.dflt d)) :
    ({ n with beyond := mid ++ post } : Site).unused .strict d = n.unused .strict d := by
  obtain ⟨t, beyond, reach⟩ := n
  simp only at hb hr
  subst hb
  have hneed : (Site.mk t (mid ++ post) reach).needed d =
      (Site.mk t (mid ++ some s :: post) reach).needed d :=
    any_congr_mem fun x hx => by
      simp only
      rw [resolve_drop mid post s _ (hr x hx)]
  by_cases hm : ∀ y ∈ mid, y = none
  · by_cases hts : t = s
    · subst hts
      have hb₀ : (Site.mk t (mid ++ some t :: post) reach).bound = false := by
        simp only [Site.bound, Site.chain, Site.without]
        refine List.any_eq_false.mpr fun x hx => ?_
        cases htk : x.takes
        · simp
        · have hn := takes_nearer x htk
          simp [resolve_none_prefix _ _ _ hn, resolve_none_prefix _ _ _ hm, resolve]
      cases hre : reach.isEmpty
      · have hred : (Site.mk t (mid ++ post) reach).redundant d = true := by
          have hn : (Site.mk t (mid ++ post) reach).needed d = false := by
            simp only [Site.needed]
            refine List.any_eq_false.mpr fun x hx => ?_
            simp [resolve_none_prefix _ _ _ hm, ← hr x hx]
          simp [Site.redundant, hre, hn]
        simp [Site.unused, hred, hb₀]
      · have he : reach = [] := List.isEmpty_iff.mp hre
        subst he
        simp [Site.unused, Site.bound]
    · have hred₀ : (Site.mk t (mid ++ some s :: post) reach).redundant d = false := by
        cases hre : reach.isEmpty
        · simp only [Site.redundant, hre, Bool.not_false, Bool.true_and, Bool.not_eq_false']
          obtain ⟨x, hx⟩ := List.exists_mem_of_ne_nil reach (by simpa using hre)
          exact List.any_eq_true.mpr
            ⟨x, hx, by simp [resolve_none_prefix _ _ _ hm, resolve, hts]⟩
        · simp [Site.redundant, hre]
      have hred : (Site.mk t (mid ++ post) reach).redundant d = false := by
        simp only [Site.redundant, hneed]
        simpa [Site.redundant] using hred₀
      have hbound : (Site.mk t (mid ++ post) reach).bound =
          (Site.mk t (mid ++ some s :: post) reach).bound := by
        simp only [Site.bound, Site.chain, Site.without]
        refine any_congr_mem fun x hx => ?_
        cases htk : x.takes
        · rfl
        · have hn := takes_nearer x htk
          simp only [Bool.true_and, resolve_none_prefix _ _ _ hn, resolve,
            resolve_none_prefix _ _ _ hm]
          have hs := hr x hx
          have hd : d ∈ Scope.all := by cases d <;> simp [Scope.all]
          rw [List.any_eq_true.mpr ⟨d, hd, by simp [← hs, hts]⟩]
          symm
          exact List.any_eq_true.mpr ⟨d, hd, by simp [hts]⟩
      simp [Site.unused, hred, hred₀, hbound]
  · have hbound : (Site.mk t (mid ++ post) reach).bound =
        (Site.mk t (mid ++ some s :: post) reach).bound := by
      simp only [Site.bound, Site.chain, Site.without]
      refine any_congr_mem fun x _ => ?_
      congr 1
      refine any_congr_mem fun e _ => ?_
      have h₁ := resolve_stated_prefix (x.nearer ++ some t :: mid) post (some s :: post)
        (x.dflt e) (fun hall => by simpa using hall (some t) (by simp))
      have h₂ := resolve_stated_prefix (x.nearer ++ mid) post (some s :: post) (x.dflt e)
        (fun hall => hm fun y hy => hall y (by simp [hy]))
      simp only [List.append_assoc, List.cons_append] at h₁ h₂ ⊢
      rw [h₁, h₂]
    simp [Site.unused, Site.redundant, hneed, hbound]

/-- Shadowing one more declaration never turns a reported directive into a used one, in any
mode. Read the other way: once the run deletes a nearer directive, the directive beyond it
is never newly reported. -/
theorem shadowing_never_makes_it_used (pre post : List Decl) (x : Decl) (l : Dir) (stated : Scope)
    (beyond : List Dir) (m : Mode) (d : Scope)
    (h : (Site.mk stated beyond (pre ++ x :: post)).unused m d = true) :
    (Site.mk stated beyond (pre ++ { x with nearer := l :: x.nearer } :: post)).unused m d =
      true := by
  have hn : (Site.mk stated beyond (pre ++ { x with nearer := l :: x.nearer } :: post)).needed d =
      (Site.mk stated beyond (pre ++ x :: post)).needed d := by
    simp [Site.needed, Decl.dflt]
  have he : (pre ++ { x with nearer := l :: x.nearer } :: post).isEmpty =
      (pre ++ x :: post).isEmpty := by cases pre <;> rfl
  have hb : (Site.mk stated beyond (pre ++ { x with nearer := l :: x.nearer } :: post)).bound =
      true → (Site.mk stated beyond (pre ++ x :: post)).bound = true := by
    intro h'
    simp only [Site.bound, List.any_append, List.any_cons, Bool.or_eq_true] at h' ⊢
    rcases h' with h' | h' | h'
    · exact Or.inl h'
    · right; left
      cases l with
      | none => simpa [Decl.takes, Site.chain, Site.without, resolve, Decl.dflt] using h'
      | some _ => simp [Decl.takes] at h'
    · exact Or.inr (Or.inr h')
  cases m with
  | off => simp [Site.unused] at h
  | loose =>
    simp only [Site.unused, Bool.not_eq_true'] at h ⊢
    cases hb' : (Site.mk stated beyond (pre ++ { x with nearer := l :: x.nearer } :: post)).bound
    · rfl
    · rw [hb hb'] at h; exact absurd h (by decide)
  | strict =>
    simp only [Site.unused, Site.redundant, Bool.or_eq_true, Bool.not_eq_true'] at h ⊢
    rw [hn, he]
    rcases h with h | h
    · left
      cases hb' : (Site.mk stated beyond (pre ++ { x with nearer := l :: x.nearer } :: post)).bound
      · rfl
      · rw [hb hb'] at h; exact absurd h (by decide)
    · exact Or.inr h

/-- The first level that states a scope. -/
def firstStated : List Dir → Dir
  | [] => none
  | some t :: _ => some t
  | none :: rest => firstStated rest

/-- Some declaration takes the directive's scope. -/
def Site.taken (s : Site) : Bool := s.reach.any Decl.takes

/-- The next level out states the scope the directive states, for a declaration that takes
it (`scopeSite.restatesOuter`). -/
def Site.restatesOuter (s : Site) : Bool := s.taken && firstStated s.beyond == some s.stated

/-- Once the run deletes a redundant directive, a declaration that took its scope takes no
//declscope:shared it did not take before, unless the next level out restates the deleted
directive's //declscope:shared. So surplus, which judges a //declscope:shared by what takes
its scope, judges no directive anew. -/
theorem fix_joins_no_shared_directive (s : Site) (d : Scope) (hr : s.redundant d = true)
    (x : Decl) (hx : x ∈ s.reach) (ht : x.takes = true)
    (hg : ¬ (s.stated = .shared ∧ firstStated s.beyond = some .shared)) :
    firstStated (s.without x) ≠ some .shared := by
  have hn : s.needed d = false := by
    simp only [Site.redundant, Bool.and_eq_true, Bool.not_eq_true'] at hr
    exact hr.2
  have hs : s.stated = resolve s.beyond (x.dflt d) := by
    simpa using List.any_eq_false.mp hn x hx
  have hfirst : ∀ (c : List Dir) (e t : Scope), firstStated c = some t →
      resolve c e = t := by
    intro c e t h
    induction c with
    | nil => simp [firstStated] at h
    | cons y rest ih =>
      cases y with
      | none => exact ih h
      | some u => simpa [firstStated, resolve] using h
  have hpre : ∀ (pre c : List Dir), (∀ y ∈ pre, y = none) →
      firstStated (pre ++ c) = firstStated c := by
    intro pre c h
    induction pre with
    | nil => rfl
    | cons y rest ih =>
      have hy : y = none := h y (by simp)
      subst hy
      exact ih fun z hz => h z (by simp [hz])
  simp only [Site.without]
  rw [hpre _ _ (takes_nearer x ht)]
  intro hf
  exact hg ⟨hs.trans (hfirst _ _ _ hf), hf⟩

/-! ## When the fix is offered -/

/-- A declaration that takes its scope from the directive, and what the run does around
it. -/
structure Taker where
  /-- How another namespace spells it. A name written in a file the build excludes is
  `spelled`: every pass reads such a file for its names. -/
  reach : Reach
  /-- A boundary fix in this run widens its type. -/
  ownerWidened : Bool
  /-- An ignore of the surplus rule covers it. -/
  surplusIgnored : Bool
  deriving DecidableEq, Repr

/-- What `scopesiteRemovals.decide` reads of a strict report. -/
structure Removal where
  stated : Scope
  redundant : Bool
  /-- `rules.boundary` reports. -/
  boundary : Bool
  /-- `rules.surplus` reports. -/
  surplus : Bool
  /-- The next level out states the same scope. -/
  restatesOuter : Bool
  /-- The next level out is reported, and its own fix is withheld. -/
  outerStuck : Bool
  /-- The package has in-package test files, so a partial pass runs too. -/
  testFiles : Bool
  takers : List Taker
  deriving DecidableEq, Repr

/-- Surplus judges the directive: it is //declscope:shared, and the rule is on. -/
def Removal.surplusReads (r : Removal) : Bool := r.surplus && r.stated == .shared

/-- The pass offers the deletion. A pass that does not read every file offers none: a
crossing may sit in a file it cannot see. -/
def Removal.offered (r : Removal) (p : Pass) : Bool :=
  r.redundant && p == .full && !(r.surplusReads && r.restatesOuter) && !r.outerStuck &&
    r.takers.all fun t =>
      !(r.boundary && r.stated == .«private» && p.sees t.reach) &&
        !(r.stated == .«private» && t.ownerWidened) &&
        !(r.surplusReads && t.surplusIgnored)

def Removal.passes (r : Removal) : List Pass := if r.testFiles then [.full, .«partial»] else [.full]

/-- The run deletes what any pass offers. -/
def Removal.deleted (r : Removal) : Bool := r.passes.any r.offered

private theorem sees_full (p : Pass) (x : Reach) (h : p.sees x = true) :
    Pass.full.sees x = true := by
  cases p <;> cases x <;> simp_all [Pass.sees]

/-- Where the run deletes a directive, no pass reports a boundary finding on a declaration
that took its scope from it. The finding names the level that decided, which the deletion
moves. -/
theorem fix_moves_no_boundary_report (r : Removal) (h : r.deleted = true) :
    ∀ t ∈ r.takers, ∀ p : Pass,
      ¬ (r.boundary = true ∧ r.stated = .«private» ∧ p.sees t.reach = true) := by
  intro t ht p ⟨hb, hs, hp⟩
  obtain ⟨q, -, hq⟩ := List.any_eq_true.mp h
  simp only [Removal.offered, Bool.and_eq_true, beq_iff_eq, Bool.not_eq_true'] at hq
  have hq' := hq.1.1.1.2
  subst hq'
  have := List.all_eq_true.mp hq.2 t ht
  simp [hb, hs, sees_full p _ hp] at this

/-! ### Rejected rules

Each passes every guard but one, which withholds the fix. Without that guard, the deletion
would change a report the run did not start with. -/

/-- An unexported field that states //declscope:private, under the private default. -/
def ownPrivateField : Input :=
  { kind := .member, exported := false, unexportedDefault := .«private», decl := some .«private»,
    block := none, type := none, file := none }

/-- Its directive, as a site. -/
def ownPrivateSite : Site := ⟨.«private», [none, none, none], [⟨[], false⟩]⟩

def crossingRemoval : Removal :=
  { stated := .«private», redundant := true, boundary := true, surplus := false,
    restatesOuter := false, outerStuck := false, testFiles := false,
    takers := [⟨.spelled, false, false⟩] }

/-- The field crosses. Deleting its redundant directive leaves it private, but the boundary
finding would move from the directive to the default, and then offer the boundary fix,
which the directive withheld. -/
theorem unguarded_crossing_rule_rejected :
    ownPrivateSite.redundant .«private» = true ∧ crossingRemoval.deleted = false ∧
      ownPrivateField.boundAt = some .decl ∧
      (ownPrivateField.set .decl none).scope = .«private» ∧
      (ownPrivateField.set .decl none).boundAt = none := by
  decide

/-- The field crosses only in an in-package test file. -/
def testCrossingRemoval : Removal :=
  { crossingRemoval with testFiles := true, takers := [⟨.spelledInTest, false, false⟩] }

/-- The partial pass sees no crossing, so only its own guard withholds the deletion there.
The full pass reports the crossing, whose level the deletion would move. -/
theorem partial_pass_rule_rejected :
    testCrossingRemoval.deleted = false ∧ Pass.«partial».sees .spelledInTest = false ∧
      Pass.full.sees .spelledInTest = true ∧
      (ownPrivateField.set .decl none).boundAt = none := by
  decide

/-- A boundary fix in the same run widens the field's type. -/
def widenedRemoval : Removal := { crossingRemoval with takers := [⟨.unreached, true, false⟩] }

/-- With the directive kept, the field stays private under its widened type. With it
deleted, the field takes the type's new //declscope:shared. A field that states
//declscope:shared keeps its scope either way, so its deletion is offered in the same run
(`widened_owner_keeps_scope`). -/
theorem owner_widened_rule_rejected :
    widenedRemoval.deleted = false ∧
      (ownPrivateField.set .type (some .shared)).scope = .«private» ∧
      ((ownPrivateField.set .decl none).set .type (some .shared)).scope = .shared ∧
      ({ widenedRemoval with stated := .shared } : Removal).deleted = true := by
  decide

/-- Where the run deletes a directive that a member under a widened type takes its scope
from, the member keeps its scope: the deletion and the type's new //declscope:shared together
leave it where the type's insertion alone would. -/
theorem widened_owner_keeps_scope (r : Removal) (h : r.deleted = true) (t : Taker)
    (ht : t ∈ r.takers) (hw : t.ownerWidened = true) (i : Input) (hk : i.kind = .member)
    (hd : i.decl = some r.stated) :
    ((i.set .decl none).set .type (some .shared)).scope = (i.set .type (some .shared)).scope := by
  obtain ⟨p, -, hp⟩ := List.any_eq_true.mp h
  have ht' := List.all_eq_true.mp (Bool.and_eq_true_iff.mp hp).2 t ht
  have hs : r.stated = .shared := by
    cases hst : r.stated with
    | shared => rfl
    | «private» => simp [hst, hw] at ht'
  rcases i with ⟨k, e, u, d, b, ty, f⟩
  simp only at hk hd
  subst hk hd
  simp [hs, Input.set, Input.scope, Input.chain, Kind.reach, Input.at, resolve]

/-- //declscope:private on a file, and on a block that holds every declaration of the file,
under the shared default. -/
def stuckOuter : Site := ⟨.«private», [], [⟨[some .«private»], false⟩]⟩

def stuckInner : Site := ⟨.«private», [some .«private»], [⟨[], false⟩]⟩

/-- The file's directive is reported, since it binds nothing, and it is not redundant, so
its own fix is withheld. The block's is redundant. Deleting it would hand the file's
directive a declaration, and its report would go. -/
theorem stuck_outer_rule_rejected :
    stuckOuter.unused .strict .shared = true ∧ stuckOuter.redundant .shared = false ∧
      stuckInner.redundant .shared = true ∧
      ({ stuckOuter with reach := [⟨[], false⟩] } : Site).unused .strict .shared = false ∧
      ({ crossingRemoval with takers := [], outerStuck := true } : Removal).deleted = false := by
  decide

/-! ## The tables the differential tests read -/

/-- A file as `TestUnusedAgreesWithLean` writes it: a file directive, a `type ( ... )` block
holding one type, the type's own directive, and its fields. Nothing crosses, so the guards
that read uses stay open, and `TestRemovalAgreesWithLean` covers them. -/
structure Layout where
  unexportedDefault : Scope
  unused : Mode
  /-- `rules.surplus` reports. -/
  surplus : Bool
  file : Dir
  block : Dir
  typeOwn : Dir
  typeExported : Bool
  /-- Each field: whether it is exported, and its own directive. -/
  fields : List (Bool × Dir)
  deriving DecidableEq, Repr

/-- The site a directive stating `s` would have at each level of the layout. -/
def Layout.fileSite (L : Layout) (s : Scope) : Site :=
  ⟨s, [], ⟨[L.typeOwn, L.block], L.typeExported⟩ ::
    L.fields.map fun f => ⟨[f.2, L.typeOwn, L.block], f.1⟩⟩

def Layout.blockSite (L : Layout) (s : Scope) : Site :=
  ⟨s, [L.file], ⟨[L.typeOwn], L.typeExported⟩ ::
    L.fields.map fun f => ⟨[f.2, L.typeOwn], f.1⟩⟩

def Layout.typeSite (L : Layout) (s : Scope) : Site :=
  ⟨s, [L.block, L.file], ⟨[], L.typeExported⟩ :: L.fields.map fun f => ⟨[f.2], f.1⟩⟩

def Layout.fieldSite (L : Layout) (exported : Bool) (s : Scope) : Site :=
  ⟨s, [L.typeOwn, L.block, L.file], [⟨[], exported⟩]⟩

/-- Of the levels beyond a directive, each with whether its report may be left as it is
(none, or its own fix is offered), the answer of the first that states a scope. -/
def outerSettles : List (Dir × Bool) → Bool
  | [] => true
  | (some _, ok) :: _ => ok
  | (none, _) :: rest => outerSettles rest

/-- The fix is offered on a site of the layout. `outer` holds the levels beyond it. -/
def Layout.offers (L : Layout) (s : Site) (outer : List (Dir × Bool)) : Bool :=
  L.unused == .strict && s.redundant L.unexportedDefault &&
    !(L.surplus && s.stated == .shared && s.restatesOuter) && (!s.taken || outerSettles outer)

/-- A directive's verdict: reported, and offered the fix. -/
abbrev Verdict := Bool × Bool

def Layout.verdict (L : Layout) (s : Site) (outer : List (Dir × Bool)) : Verdict :=
  (s.unused L.unused L.unexportedDefault, L.offers s outer)

/-- Its report may be left as it is: none under strict, or its own fix is offered. -/
def settles (s : Site) (d : Scope) (offered : Bool) : Bool := !s.unused .strict d || offered

def Layout.fileVerdict (L : Layout) : Option Verdict :=
  L.file.map fun s => L.verdict (L.fileSite s) []

def Layout.fileSettles (L : Layout) : Bool :=
  match L.file with
  | none => true
  | some s => settles (L.fileSite s) L.unexportedDefault (L.offers (L.fileSite s) [])

def Layout.blockOuter (L : Layout) : List (Dir × Bool) := [(L.file, L.fileSettles)]

def Layout.blockVerdict (L : Layout) : Option Verdict :=
  L.block.map fun s => L.verdict (L.blockSite s) L.blockOuter

def Layout.blockSettles (L : Layout) : Bool :=
  match L.block with
  | none => true
  | some s => settles (L.blockSite s) L.unexportedDefault (L.offers (L.blockSite s) L.blockOuter)

def Layout.typeOuter (L : Layout) : List (Dir × Bool) := (L.block, L.blockSettles) :: L.blockOuter

def Layout.typeVerdict (L : Layout) : Option Verdict :=
  L.typeOwn.map fun s => L.verdict (L.typeSite s) L.typeOuter

def Layout.typeSettles (L : Layout) : Bool :=
  match L.typeOwn with
  | none => true
  | some s => settles (L.typeSite s) L.unexportedDefault (L.offers (L.typeSite s) L.typeOuter)

def Layout.fieldVerdict (L : Layout) (f : Bool × Dir) : Option Verdict :=
  f.2.map fun s => L.verdict (L.fieldSite f.1 s) ((L.typeOwn, L.typeSettles) :: L.typeOuter)

/-- Every list of up to two fields, each exported or not, with each directive:
1 + 6 + 36 = 43 of them. -/
def fieldLists : List (List (Bool × Dir)) :=
  let fs := bools.flatMap fun e => Dir.all.map fun o => (e, o)
  [[]] ++ fs.map (fun f => [f]) ++ fs.flatMap fun a => fs.map fun b => [a, b]

/-- `rules.surplus` is read only by the fix, which only strict offers: 2 · 4 · 27 · 2 · 43 =
18576 layouts. -/
def Layout.all : List Layout :=
  Scope.all.flatMap fun unexportedDefault =>
  [(Mode.off, false), (.loose, false), (.strict, false), (.strict, true)].flatMap
    fun (unused, surplus) =>
  Dir.all.flatMap fun file => Dir.all.flatMap fun block =>
  Dir.all.flatMap fun typeOwn => bools.flatMap fun typeExported => fieldLists.map fun fields =>
  { unexportedDefault, unused, surplus, file, block, typeOwn, typeExported, fields }

/-- An unexported type in a file that states nothing, with one field that states `stated`,
as `TestRemovalAgreesWithLean` writes it. The type and the field may each be spelled from
another namespace. -/
structure Guarded where
  stated : Scope
  unexportedDefault : Scope
  fieldExported : Bool
  fieldReach : Reach
  typeReach : Reach
  testFiles : Bool
  boundary : Bool
  surplus : Bool
  /-- An ignore of the surplus rule on the field. -/
  surplusIgnored : Bool
  deriving DecidableEq, Repr

/-- The run of the boundary fix on the type and its field (`Scope.Run`). -/
def Guarded.run (g : Guarded) : Run :=
  { Run.base with
    unexportedDefault := g.unexportedDefault, typeReach := g.typeReach, testFiles := g.testFiles,
    unused := .strict,
    members := [{ Member.base with
      exported := g.fieldExported, own := some g.stated, reach := g.fieldReach }] }

def Guarded.removal (g : Guarded) : Removal :=
  { stated := g.stated,
    redundant := (Site.mk g.stated [none, none, none] [⟨[], g.fieldExported⟩]).redundant
      g.unexportedDefault,
    boundary := g.boundary, surplus := g.surplus, restatesOuter := false, outerStuck := false,
    testFiles := g.testFiles,
    takers := [⟨g.fieldReach, g.boundary && g.run.typeWidens .full, g.surplusIgnored⟩] }

def Reach.used : List Reach := [.unreached, .spelledInTest, .spelled]

/-- Every guarded input whose test files hold what it spells in them: 1296 at most. -/
def Guarded.all : List Guarded :=
  Scope.all.flatMap fun stated => Scope.all.flatMap fun unexportedDefault =>
  bools.flatMap fun fieldExported => Reach.used.flatMap fun fieldReach =>
  Reach.used.flatMap fun typeReach => bools.flatMap fun testFiles =>
  bools.flatMap fun boundary => bools.flatMap fun surplus => bools.filterMap fun surplusIgnored =>
  if !testFiles && (fieldReach == .spelledInTest || typeReach == .spelledInTest) then none
  else some {
    stated, unexportedDefault, fieldExported, fieldReach, typeReach, testFiles, boundary,
    surplus, surplusIgnored }

end Declscope.Unused
