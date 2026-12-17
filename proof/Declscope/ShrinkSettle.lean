/-!
# Settling which types keep their names

The model of the retired spec `shrink_settle`. The Go code is `run.settle`, `run.carrierRoots`,
`run.typesCarried` and `run.judgeSets` in `internal/shrink/shrink.go`, and `reach.ByName` in
`internal/shrink/reach/reach.go`.

An exported declaration that keeps its name holds every type it hands out: unexporting such a
type would leave the declaration returning a type its callers cannot name. Which declarations
keep their names is known only once each is judged, so `settle` takes fixes away until
nothing changes.

The package is a graph. Each declaration lists what it hands out (`Decl.edges`): a func, a
method or a const its result and value types, and a type its exported methods. `reach` walks
it as `reach.ByName` does: from every root that keeps its name (an exported declaration at
package scope, or a member another package uses), into every type it meets, and through a
method only while the method keeps its name. A type it meets is taken out of the fix set:
`used` when a root another package uses reaches it, and `kept` otherwise. A value of a const
set goes with its type when the type is used, and is held while another value of its set
keeps its name.

`Fix` sets are `Nat → Bool`. `U` is every declaration that does not keep its name: fixed in
this run, or unexported by an earlier one. The retired spec had three declarations. Here the
theory is for any anti-monotone way of taking fixes out (`Antitone`), over any number of
declarations, and `takenOut` is one:

| Claim | Theorem |
| --- | --- |
| Settling ends | `settle_closed`: after as many rounds as declarations, nothing left is taken out |
| The result does not hang on the order fixes are taken out in | `settle_greatest` and `valid_steps_eq_settle`: any removal schedule that drops only taken-out fixes and stops closed reaches the exact same fixed point |
| Tight | `settle_tight`: each fix taken out has a reason in the result |
| One run of `-fix` settles the package | `second_run_fixes_nothing` |
| Reachability matches the package graph | `reach_iff_reachable`: `reach` is sound and complete with respect to inductive paths `Reachable` |
| No kept carrier hands out a fixed type | `nothing_hands_out_a_fixed_type`: no path from any kept root reaches a fixed type |
| A const block is fixed or kept whole, independently per block | `sets_stay_whole`, `merged_sets_rule_rejected` |

`TestShrinkJudgeAgreesWithLean` holds the Go code to `ShrinkClaim.judge`, which settles with
this model.

Out of scope:
- Go's `run.settle` takes fixes out in two passes per round (types, then const sets) and also
  records which types are used. No definition here shows that this schedule is a `ValidSteps`
  schedule. `TestShrinkJudgeAgreesWithLean` checks that it reaches the same result.
- `strict_steps_bound` bounds a schedule that removes a fix at every step. It does not bound the
  number of rounds of Go's loop. A round can mark a withheld type used without removing a fix.
  Go's loop ends because `used` and `Withheld` only grow.
- Blocks are told apart by `id` alone. Go's `*constSet` pointer gives each block one type, so
  two `ConstSet`s with one `id` and different `typ` do not occur. The model does not enforce it.
- Ignore and baseline suppression in `internal/shrink/shrink.go` are outside this model.
-/

namespace Declscope.ShrinkSettle

/-- A set of declarations, by their place in the package. -/
abbrev Fix := Nat → Bool

def Fix.sub (F G : Fix) : Prop := ∀ i, F i = true → G i = true

def Fix.union (F G : Fix) : Fix := fun i => F i || G i

/-- The set a list of the first declarations' values holds. The model runs as a program, and a
set held as a function built from the one before would be computed again at every lookup, so
the program holds each set it computes as a list, and the claims read it through `getAt`. It is
not inlined, so a list passed to it is computed once. -/
@[noinline] def getAt (L : List Bool) (i : Nat) : Bool := L.getD i false

/-- The first `n` values of `F`. -/
def tab (n : Nat) (F : Fix) : List Bool := (List.range n).map F

theorem getAt_tab (n : Nat) (F : Fix) (i : Nat) : getAt (tab n F) i = (decide (i < n) && F i) := by
  by_cases h : i < n <;> simp [getAt, tab, List.getD_eq_getElem?_getD, h]

/-! ## Settling, for any way of taking fixes out that only grows as the fix set shrinks -/

section Theory

variable (n : Nat) (T : Fix → Fix)

/-- `T F c` says `c` is taken out of `F`. Fewer fixes leave more declarations keeping their
names, so more is taken out. -/
def Antitone : Prop := ∀ F G : Fix, F.sub G → ∀ c, T G c = true → T F c = true

/-- What a round keeps of `F`, given `t`, what is taken out. It is a function of its own, so
that the program computes `t` once a round. -/
@[noinline] def roundBy (F t : Fix) (c : Nat) : Bool := F c && !t c

/-- One round: every fix taken out goes. -/
def round (F : Fix) : Fix := roundBy F (T F)

/-- `k` rounds. -/
def rounds : Nat → Fix → Fix
  | 0, F => F
  | k + 1, F => rounds k (round T F)

/-- No fix of `F` is taken out. -/
def Closed (F : Fix) : Prop := ∀ c, F c = true → T F c = false

/-- How many of the first `n` declarations `F` holds. -/
def count (F : Fix) : Nat := ((List.range n).filter fun i => F i).length

/-- Settling: as many rounds as declarations. -/
def settle (J : Fix) : Fix := rounds T n J

variable {n T}

private theorem round_sub (F : Fix) : (round T F).sub F := by
  intro i h
  simp only [round, roundBy, Bool.and_eq_true] at h
  exact h.1

private theorem rounds_succ (k : Nat) (F : Fix) : rounds T (k + 1) F = rounds T k (round T F) :=
  rfl

private theorem rounds_sub (k : Nat) (F : Fix) : (rounds T k F).sub F := by
  induction k generalizing F with
  | zero => exact fun _ h => h
  | succ k ih => exact fun i h => round_sub F i (ih (round T F) i (rounds_succ k F ▸ h))

private theorem filter_le {F G : Fix} (h : F.sub G) (l : List Nat) :
    (l.filter fun i => F i).length ≤ (l.filter fun i => G i).length := by
  induction l with
  | nil => simp
  | cons a l ih =>
    simp only [List.filter_cons]
    by_cases hf : F a = true
    · simp [hf, h a hf, ih]
    · by_cases hg : G a = true <;> simp [hf, hg] <;> omega

private theorem filter_lt {F G : Fix} (h : F.sub G) {c : Nat} (hg : G c = true) (hf : F c = false) :
    ∀ l : List Nat, c ∈ l → (l.filter fun i => F i).length < (l.filter fun i => G i).length
  | [], hm => absurd hm (by simp)
  | a :: l, hm => by
    simp only [List.filter_cons]
    by_cases hac : a = c
    · subst hac
      have := filter_le h l
      simp [hg, hf]; omega
    · have hl : c ∈ l := by
        rcases List.mem_cons.mp hm with e | e
        · exact absurd e.symm hac
        · exact e
      have := filter_lt h hg hf l hl
      by_cases hfa : F a = true
      · simp [hfa, h a hfa]; omega
      · by_cases hga : G a = true <;> simp [hfa, hga] <;> omega

theorem count_lt_of_sub {F G : Fix} (h : F.sub G) {c : Nat} (hc : c < n) (hg : G c = true)
    (hf : F c = false) : count n F < count n G :=
  filter_lt h hg hf _ (List.mem_range.mpr hc)

private theorem not_of_sub {U V : Fix} (h : U.sub V) {e : Nat} (hv : V e = false) : U e = false := by
  cases hu : U e
  · rfl
  · rw [h e hu] at hv; exact absurd hv (by simp)

/-- Whatever `J` holds beyond the first `n` declarations, no round keeps. A set within them. -/
def Within (n : Nat) (F : Fix) : Prop := ∀ i, F i = true → i < n

/-- Each round either takes nothing out or takes at least one fix: after `k` rounds the set is
closed, or it has lost `k` fixes. -/
private theorem rounds_progress (J : Fix) (hJ : Within n J) (k : Nat) :
    Closed T (rounds T k J) ∨ count n (rounds T k J) + k ≤ count n J := by
  induction k generalizing J with
  | zero => right; simp [rounds]
  | succ k ih =>
    by_cases hc : Closed T J
    · -- A closed set stays as it is.
      have hfix : ∀ m, rounds T m J = J := by
        intro m
        induction m with
        | zero => rfl
        | succ m ihm =>
          rw [rounds_succ]
          have : round T J = J := by
            funext c
            simp only [round, roundBy]
            cases h : J c
            · rfl
            · simp [hc c h]
          rw [this, ihm]
      left
      rw [hfix]
      exact hc
    · have hR : Within n (round T J) := fun i h => hJ i (round_sub J i h)
      rcases ih (round T J) hR with h | h
      · left; rw [rounds_succ]; exact h
      · right
        -- The first round takes some fix out.
        have : ∃ c, J c = true ∧ T J c = true := by
          apply Classical.byContradiction
          intro hne
          apply hc
          intro c hcj
          cases ht : T J c
          · rfl
          · exact absurd ⟨c, hcj, ht⟩ hne
        obtain ⟨c, hcj, hct⟩ := this
        have hlt : count n (round T J) < count n J :=
          count_lt_of_sub (round_sub J) (hJ c hcj) hcj (by simp [round, roundBy, hcj, hct])
        rw [rounds_succ]
        omega

/-- Settling ends: after as many rounds as declarations, nothing left is taken out. -/
theorem settle_closed (J : Fix) (hJ : Within n J) : Closed T (settle n T J) := by
  rcases rounds_progress J hJ n with h | h
  · exact h
  · -- Every fix is gone, so the set is closed.
    have hle : count n J ≤ n := by
      unfold count
      exact Nat.le_trans (List.length_filter_le _ _) (by simp)
    intro c hc
    have hc : rounds T n J c = true := hc
    have hw : c < n := hJ c (rounds_sub n J c hc)
    have : count n (rounds T n J) = 0 := by omega
    unfold count at this
    rw [List.length_eq_zero_iff, List.filter_eq_nil_iff] at this
    exact absurd hc (by simpa using this c (List.mem_range.mpr hw))

/-- Settling keeps every set within `J` no fix of which is taken out, so it is the largest
such set, whatever the order fixes are taken out in. -/
theorem settle_greatest (hT : Antitone T) (J G : Fix) (hGJ : G.sub J) (hG : Closed T G) :
    G.sub (settle n T J) := by
  unfold settle
  suffices ∀ k F, G.sub F → G.sub (rounds T k F) from this n J hGJ
  intro k
  induction k with
  | zero => exact fun _ h => h
  | succ k ih =>
    intro F hF
    rw [rounds_succ]
    apply ih
    intro c hc
    simp only [round, roundBy, hF c hc, Bool.true_and, Bool.not_eq_true']
    cases ht : T F c
    · rfl
    · exact absurd (hT G F hF c ht) (by simp [hG c hc])

/-- A sequence of removal steps from `F` to `G` where every step removes only fixes that `T`
marks as taken out (in any order or batching, such as Go's type pass followed by const-set pass). -/
inductive ValidSteps (T : Fix → Fix) : Fix → Fix → Prop where
  | refl (F : Fix) : ValidSteps T F F
  | step {F F' G : Fix} (hsub : F'.sub F)
      (honly : ∀ c, F c = true → F' c = false → T F c = true)
      (hrest : ValidSteps T F' G) : ValidSteps T F G

private theorem valid_steps_sub {F G : Fix} (h : ValidSteps T F G) : G.sub F := by
  induction h with
  | refl => exact fun _ hc => hc
  | step hsub _ _ ih => exact fun c hc => hsub c (ih c hc)

private theorem valid_steps_preserves_closed (hT : Antitone T) {F G H : Fix}
    (hsteps : ValidSteps T F G) (hH : Closed T H) (hHF : H.sub F) : H.sub G := by
  induction hsteps with
  | refl => exact hHF
  | @step F F' G hsub honly _ ih =>
    apply ih
    intro c hc
    cases hf' : F' c with
    | true => rfl
    | false =>
      have htF : T F c = true := honly c (hHF c hc) hf'
      have htH : T H c = true := hT H F hHF c htF
      rw [hH c hc] at htH
      exact absurd htH (by simp)

/-- Order independence: any finite valid removal schedule starting from `J` that reaches a closed
set `G` lands on the exact same fixed point as synchronous `settle n T J`. -/
theorem valid_steps_eq_settle (hT : Antitone T) (J G : Fix) (hJ : Within n J)
    (hsteps : ValidSteps T J G) (hG : Closed T G) :
    ∀ c, G c = settle n T J c := by
  have h1 : G.sub (settle n T J) := settle_greatest hT J G (valid_steps_sub hsteps) hG
  have h2 : (settle n T J).sub G :=
    valid_steps_preserves_closed hT hsteps (settle_closed J hJ) (rounds_sub n J)
  intro c
  cases hg : G c with
  | true => exact (h1 c hg).symm
  | false =>
    cases hs : settle n T J c with
    | false => rfl
    | true => rw [h2 c hs] at hg; exact absurd hg (by simp)

/-- A strict-progress removal schedule of length `k`: every step removes only fixes marked by `T`
and removes at least one fix within `n`. Go's `for changed := true; changed;` loop is not one: a
round can change only which types are used. -/
inductive StrictSteps (n : Nat) (T : Fix → Fix) : Nat → Fix → Fix → Prop where
  | refl (F : Fix) : StrictSteps n T 0 F F
  | step {k : Nat} {F F' G : Fix} (hsub : F'.sub F)
      (honly : ∀ c, F c = true → F' c = false → T F c = true)
      (hprog : ∃ c, c < n ∧ F c = true ∧ F' c = false)
      (hrest : StrictSteps n T k F' G) : StrictSteps n T (k + 1) F G

private theorem strict_steps_to_valid {n k : Nat} {T : Fix → Fix} {F G : Fix}
    (h : StrictSteps n T k F G) : ValidSteps T F G := by
  induction h with
  | refl F => exact ValidSteps.refl F
  | step hsub honly _ _ ih => exact ValidSteps.step hsub honly ih

/-- Strict-progress termination: any strict removal schedule starting from `F` takes at most
`count n F` steps (at most `n`). Combined with `valid_steps_eq_settle`, every strict schedule
terminates and, once closed, agrees with synchronous `settle n T J`. -/
theorem strict_steps_bound {n k : Nat} {T : Fix → Fix} {F G : Fix}
    (h : StrictSteps n T k F G) : k + count n G ≤ count n F := by
  induction h with
  | refl F => omega
  | @step k F F' G hsub _ hprog _ ih =>
    obtain ⟨c, hcn, hfc, hf'c⟩ := hprog
    have hlt : count n F' < count n F := count_lt_of_sub hsub hcn hfc hf'c
    omega

/-- Any strict removal schedule starting from `J` that reaches a closed set `G` takes at most
`count n J` steps and equals `settle n T J`. -/
theorem strict_steps_eq_settle (hT : Antitone T) (J G : Fix) (hJ : Within n J) {k : Nat}
    (hsteps : StrictSteps n T k J G) (hG : Closed T G) :
    k ≤ count n J ∧ ∀ c, G c = settle n T J c :=
  ⟨by have := strict_steps_bound hsteps; omega,
   valid_steps_eq_settle hT J G hJ (strict_steps_to_valid hsteps) hG⟩

/-- Tight: each fix of `J` that settling takes out is taken out of the result. -/
theorem settle_tight (hT : Antitone T) (J : Fix) (c : Nat) (hc : J c = true)
    (hs : settle n T J c = false) : T (settle n T J) c = true := by
  unfold settle at hs ⊢
  suffices ∀ k F, F c = true ∨ T F c = true → rounds T k F c = false →
      T (rounds T k F) c = true from this n J (Or.inl hc) hs
  intro k
  induction k with
  | zero =>
    intro F h hr
    rcases h with h | h
    · simp [rounds, h] at hr
    · exact h
  | succ k ih =>
    intro F h hr
    rw [rounds_succ] at hr ⊢
    apply ih (round T F) _ hr
    by_cases hf : round T F c = true
    · exact Or.inl hf
    · right
      rcases h with h | h
      · simp only [round, roundBy, h, Bool.true_and, Bool.not_eq_true'] at hf
        exact hT _ _ (round_sub F) c (by simpa using hf)
      · exact hT _ _ (round_sub F) c h

/-- The second run: what the first run fixed (`F₁`) no longer keeps its name. `T₂ F` is
`T (F₁ ∪ F)`. Each fix the first run took out is judged again, and settling takes every one
out again. -/
theorem second_run_fixes_nothing (T : Fix → Fix) (hT : Antitone T) (J : Fix) (hJ : Within n J) :
    let F₁ := settle n T J
    let T₂ := fun F => T (F₁.union F)
    let J₂ : Fix := fun i => J i && !F₁ i
    ∀ c, settle n T₂ J₂ c = false := by
  intro F₁ T₂ J₂ c
  have hT₂ : Antitone T₂ := fun F G h c hc =>
    hT _ _ (fun i hi => by
      simp only [Fix.union, Bool.or_eq_true] at hi ⊢
      exact hi.imp id (h i)) c hc
  have hJ₂ : Within n J₂ := fun i h => hJ i (by simp only [J₂, Bool.and_eq_true] at h; exact h.1)
  let G₂ := settle n T₂ J₂
  have hG₂ : Closed T₂ G₂ := settle_closed J₂ hJ₂
  have hG₂J : G₂.sub J₂ := rounds_sub n J₂
  -- F₁ ∪ G₂ is closed in the first run, so it is within F₁.
  have hU : Closed T (F₁.union G₂) := by
    intro c hc
    simp only [Fix.union, Bool.or_eq_true] at hc
    rcases hc with hc | hc
    · have h1 : T F₁ c = false := settle_closed J hJ c hc
      cases ht : T (F₁.union G₂) c
      · rfl
      · have := hT F₁ (F₁.union G₂) (fun i hi => by simp [Fix.union, hi]) c ht
        rw [h1] at this; exact absurd this (by simp)
    · exact hG₂ c hc
  have hUJ : (F₁.union G₂).sub J := by
    intro i hi
    simp only [Fix.union, Bool.or_eq_true] at hi
    rcases hi with hi | hi
    · exact rounds_sub n J i hi
    · have := hG₂J i hi
      simp only [J₂, Bool.and_eq_true] at this
      exact this.1
  have hsub := settle_greatest (n := n) hT J _ hUJ hU
  cases hc : G₂ c
  · exact hc
  · have h1 : F₁ c = true := hsub c (by simp [Fix.union, hc])
    have := hG₂J c hc
    simp [J₂, h1] at this

end Theory

/-! The rounds the program runs. Each set is a list of the first `n` values, and what is taken
out is computed once a round, as a list too (`TL`). -/

def roundsL (n : Nat) (TL : Fix → List Bool) : Nat → List Bool → List Bool
  | 0, L => L
  | k + 1, L => roundsL n TL k (tab n (roundBy (getAt L) (getAt (TL (getAt L)))))

def settleL (n : Nat) (TL : Fix → List Bool) (J : Fix) : List Bool := roundsL n TL n (tab n J)

private theorem getAt_within {n : Nat} (L : List Bool) (h : L.length ≤ n) : Within n (getAt L) := by
  intro i hi
  simp only [getAt, List.getD_eq_getElem?_getD] at hi
  cases hl : L[i]? with
  | none => simp [hl] at hi
  | some _ => exact Nat.lt_of_lt_of_le (List.getElem?_eq_some_iff.mp hl).1 h

private theorem roundsL_eq {n : Nat} {TL : Fix → List Bool} : ∀ (k : Nat) (L : List Bool),
    Within n (getAt L) → getAt (roundsL n TL k L) = rounds (fun F => getAt (TL F)) k (getAt L)
  | 0, _, _ => rfl
  | k + 1, L, hL => by
    have h : getAt (tab n (roundBy (getAt L) (getAt (TL (getAt L))))) =
        round (fun F => getAt (TL F)) (getAt L) := by
      funext i
      simp only [getAt_tab, round, roundBy]
      by_cases hi : i < n
      · simp [hi]
      · have : getAt L i = false := by
          cases h : getAt L i
          · rfl
          · exact absurd (hL i h) hi
        simp [hi, this]
    simp only [roundsL, rounds]
    rw [roundsL_eq k _ (getAt_within _ (by simp [tab])), h]

/-- The program's settling is `settle`. -/
theorem settleL_eq {n : Nat} {TL : Fix → List Bool} (J : Fix) (hJ : Within n J) :
    getAt (settleL n TL J) = settle n (fun F => getAt (TL F)) J := by
  have : getAt (tab n J) = J := by
    funext i
    simp only [getAt_tab]
    by_cases hi : i < n
    · simp [hi]
    · cases h : J i
      · simp
      · exact absurd (hJ i h) hi
  unfold settleL settle
  rw [roundsL_eq n _ (getAt_within _ (by simp [tab])), this]

/-- The program's settling keeps within what it is given, whatever it is given. -/
theorem settleL_sub {n : Nat} {TL : Fix → List Bool} (J : Fix) :
    Fix.sub (getAt (settleL n TL J)) J := by
  unfold settleL
  suffices ∀ k L, Fix.sub (getAt (roundsL n TL k L)) (getAt L) by
    intro i h
    have := this n _ i h
    simp only [getAt_tab, Bool.and_eq_true] at this
    exact this.2
  intro k
  induction k with
  | zero => exact fun _ _ h => h
  | succ k ih =>
    intro L i h
    have := ih _ i h
    simp only [getAt_tab, roundBy, Bool.and_eq_true] at this
    exact this.2.1

/-! ## The package -/

/-- A func or var at package scope, a type, a method, or a value of a const set. -/
inductive Kind where
  | func | type | method | value
  deriving DecidableEq, Repr

/-- A const block membership: `id` identifies the `const (...)` block (Go's `*constSet` pointer),
and `typ` is the place of the block's type (`constSet.typ`). Multiple blocks may share one type.
One `id` must always come with one `typ`, which the model assumes and does not check. -/
structure ConstSet where
  id : Nat
  typ : Nat
  deriving DecidableEq, Repr

/-- A declaration. `edges` is what it hands out, by place: the types a func, method or value
names, and the methods of a type. `outside` marks one another package uses. `set` is, for a
value of a const block, the block's identity and its type's place. -/
structure Decl where
  kind : Kind
  outside : Bool
  edges : List Nat
  set : Option ConstSet
  deriving DecidableEq, Repr

abbrev Pkg := List Decl

def Pkg.kind (P : Pkg) (i : Nat) : Option Kind := P[i]?.map (·.kind)

def Pkg.isType (P : Pkg) (i : Nat) : Bool := P.kind i == some .type

/-- Direct edge from `a` to `b` in package `P`, both within `P.length`. -/
def Pkg.edge (P : Pkg) (a b : Nat) : Prop :=
  a < P.length ∧ b < P.length ∧ (P[a]?.map (·.edges.contains b)).getD false = true

/-- Graph reachability in `P` from roots `R` that keep their names (`!U`), walking into every
type met and through every non-type declaration only while it keeps its name (`!U`). -/
inductive Reachable (P : Pkg) (U R : Fix) : Nat → Prop where
  | root {a : Nat} (ha : a < P.length) (hr : R a = true) (hu : U a = false) :
      Reachable P U R a
  | step {a b : Nat} (h : Reachable P U R a) (he : P.edge a b)
      (hkeep : P.isType b = true ∨ U b = false) :
      Reachable P U R b

/-- An exported declaration at package scope, or a member another package uses: what
`carrierRoots` lists. -/
def Pkg.root (P : Pkg) (i : Nat) : Bool :=
  (P[i]?.map fun d => d.kind != .method || d.outside).getD false

def Pkg.outsideRoot (P : Pkg) (i : Nat) : Bool := P.root i && (P[i]?.map (·.outside)).getD false

/-- One step of the walk from the roots `R` that keep their names: into every type met, and
through a method only while it keeps its name. -/
@[noinline] def walk (P : Pkg) (U R : Fix) (S : Fix) (b : Nat) : Bool :=
  S b || (R b && !U b) ||
    ((List.range P.length).any fun a =>
      S a && (P[a]?.map (·.edges.contains b)).getD false) && (P.isType b || !U b)

def walkL (P : Pkg) (U R : Fix) : Nat → List Bool
  | 0 => []
  | k + 1 => tab P.length (walk P U R (getAt (walkL P U R k)))

/-- What the roots `R` that keep their names reach. -/
def reach (P : Pkg) (U R : Fix) : Fix := getAt (walkL P U R (P.length + 1))

private theorem walkL_within (P : Pkg) (U R : Fix) (k : Nat) :
    Within P.length (getAt (walkL P U R k)) := by
  cases k with
  | zero => intro i hi; simp [walkL, getAt] at hi
  | succ k => exact getAt_within _ (by simp [walkL, tab])

private theorem walkL_mono_step (P : Pkg) (U R : Fix) (k : Nat) :
    Fix.sub (getAt (walkL P U R k)) (getAt (walkL P U R (k + 1))) := by
  intro b hb
  have hlt : b < P.length := walkL_within P U R k b hb
  simp only [walkL, getAt_tab, hlt, decide_true, Bool.true_and]
  simp [walk, hb]

private theorem walkL_sound (P : Pkg) (U R : Fix) :
    ∀ k b, getAt (walkL P U R k) b = true → Reachable P U R b
  | 0, _, h => by simp [walkL, getAt] at h
  | k + 1, b, h => by
    simp only [walkL, getAt_tab, Bool.and_eq_true, decide_eq_true_eq] at h
    obtain ⟨hb, hw⟩ := h
    simp only [walk, Bool.or_eq_true, Bool.and_eq_true, List.any_eq_true, List.mem_range,
      Bool.not_eq_true'] at hw
    rcases hw with (hs | ⟨hr, hu⟩) | ⟨⟨a, ha, hs, he⟩, hkeep⟩
    · exact walkL_sound P U R k b hs
    · exact Reachable.root hb hr hu
    · exact Reachable.step (walkL_sound P U R k a hs) ⟨ha, hb, he⟩ hkeep

private theorem walkL_fixed_or_count (P : Pkg) (U R : Fix) :
    ∀ k, (∀ b < P.length, walk P U R (getAt (walkL P U R k)) b = true →
            getAt (walkL P U R k) b = true) ∨
         k ≤ count P.length (getAt (walkL P U R k))
  | 0 => Or.inr (Nat.zero_le _)
  | k + 1 => by
    by_cases hfix : ∀ b < P.length, walk P U R (getAt (walkL P U R k)) b = true →
        getAt (walkL P U R k) b = true
    · have heq : getAt (walkL P U R (k + 1)) = getAt (walkL P U R k) := by
        funext b
        by_cases hb : b < P.length
        · simp only [walkL, getAt_tab, hb, decide_true, Bool.true_and]
          cases hs : getAt (walkL P U R k) b with
          | true => simp [walk, hs]
          | false =>
            cases hw : walk P U R (getAt (walkL P U R k)) b with
            | false => rfl
            | true =>
              have := hfix b hb hw
              rw [hs] at this
              exact absurd this (by simp)
        · have h1 : getAt (walkL P U R (k + 1)) b = false := by simp [walkL, getAt_tab, hb]
          have h2 : getAt (walkL P U R k) b = false := by
            cases hs : getAt (walkL P U R k) b with
            | false => rfl
            | true => exact absurd (walkL_within P U R k b hs) hb
          rw [h1, h2]
      left
      simpa [heq] using hfix
    · have hcnt : k ≤ count P.length (getAt (walkL P U R k)) := by
        rcases walkL_fixed_or_count P U R k with hf | hc
        · exact absurd hf hfix
        · exact hc
      have hex : ∃ b, b < P.length ∧ walk P U R (getAt (walkL P U R k)) b = true ∧
          getAt (walkL P U R k) b = false := by
        apply Classical.byContradiction
        intro hne
        apply hfix
        intro b hb hw
        cases hs : getAt (walkL P U R k) b with
        | true => rfl
        | false => exact absurd ⟨b, hb, hw, hs⟩ hne
      obtain ⟨b, hb, hw, hs⟩ := hex
      have hnext : getAt (walkL P U R (k + 1)) b = true := by
        simp [walkL, getAt_tab, hb, hw]
      have hlt : count P.length (getAt (walkL P U R k)) <
          count P.length (getAt (walkL P U R (k + 1))) :=
        count_lt_of_sub (walkL_mono_step P U R k) hb hnext hs
      right
      omega

private theorem walkL_fixed (P : Pkg) (U R : Fix) :
    ∀ b < P.length, walk P U R (reach P U R) b = true → reach P U R b = true := by
  rcases walkL_fixed_or_count P U R (P.length + 1) with hf | hc
  · exact hf
  · have hle : count P.length (reach P U R) ≤ P.length := by
      unfold count
      exact Nat.le_trans (List.length_filter_le _ _) (by simp)
    unfold reach at hle
    omega

private theorem walkL_complete (P : Pkg) (U R : Fix) {b : Nat} (h : Reachable P U R b) :
    reach P U R b = true := by
  induction h with
  | root ha hr hu =>
    apply walkL_fixed P U R _ ha
    simp [walk, hr, hu]
  | step _ he hkeep ih =>
    obtain ⟨ha, hb, hedge⟩ := he
    apply walkL_fixed P U R _ hb
    simp only [walk, Bool.or_eq_true, Bool.and_eq_true, List.any_eq_true, List.mem_range,
      Bool.not_eq_true']
    exact Or.inr ⟨⟨_, ha, ih, hedge⟩, hkeep⟩

/-- `reach` is sound and complete with respect to inductive graph reachability `Reachable`:
`walkL` after `P.length + 1` steps captures every node reachable from kept roots `R` through kept
declarations and into types, and nothing else. -/
theorem reach_iff_reachable (P : Pkg) (U R : Fix) (b : Nat) :
    reach P U R b = true ↔ Reachable P U R b :=
  ⟨walkL_sound P U R (P.length + 1) b, walkL_complete P U R⟩

/-- A type the roots another package uses reach is used. -/
def used (P : Pkg) (U : Fix) (i : Nat) : Bool :=
  P.isType i && reach P U P.outsideRoot i

/-- What settling takes out of the fix set, given `U`, all that does not keep its name: a
type any root reaches, a value of a const block whose type is used, and a value of a const block
another value of which keeps its name. -/
@[noinline] def takenOutBy (P : Pkg) (U all out : Fix) (c : Nat) : Bool :=
  match P[c]? with
  | some d =>
    match d.kind, d.set with
    | .type, _ => all c
    | .value, some s =>
      (P.isType s.typ && out s.typ) ||
        (List.range P.length).any fun e =>
          e != c && (P[e]?.map fun d' => d'.set.any (·.id == s.id)).getD false && !U e
    | _, _ => false
  | none => false

/-- What is taken out, as a list. The walks are passed as lists, so each is computed once. -/
def takenOutL (P : Pkg) (U : Fix) : List Bool :=
  tab P.length (takenOutBy P U (getAt (walkL P U P.root (P.length + 1)))
    (getAt (walkL P U P.outsideRoot (P.length + 1))))

def takenOut (P : Pkg) (U : Fix) : Fix := getAt (takenOutL P U)

/-- The walk is antitone in `U`: fixing more declarations (larger `U`) can only shrink what is
reached, while fixing fewer can only grow it. -/
private theorem walk_anti (P : Pkg) {U V R S S' : Fix} (hUV : U.sub V) (hS : S'.sub S) :
    Fix.sub (walk P V R S') (walk P U R S) := by
  intro b h
  simp only [walk, Bool.or_eq_true, Bool.and_eq_true, List.any_eq_true, Bool.not_eq_true']
    at h ⊢
  rcases h with (h | ⟨hr, hv⟩) | ⟨⟨a, ha, hs, he⟩, hb⟩
  · exact Or.inl (Or.inl (hS b h))
  · exact Or.inl (Or.inr ⟨hr, not_of_sub hUV hv⟩)
  · refine Or.inr ⟨⟨a, ha, hS a hs, he⟩, ?_⟩
    rcases hb with hb | hb
    · exact Or.inl hb
    · exact Or.inr (not_of_sub hUV hb)

private theorem reach_anti (P : Pkg) (R : Fix) {U V : Fix} (h : U.sub V) :
    (reach P V R).sub (reach P U R) := by
  unfold reach
  suffices ∀ k, Fix.sub (getAt (walkL P V R k)) (getAt (walkL P U R k)) from this _
  intro k
  induction k with
  | zero => exact fun _ h => h
  | succ k ih =>
    intro b hb
    simp only [walkL, getAt_tab, Bool.and_eq_true] at hb ⊢
    exact ⟨hb.1, walk_anti P h ih b hb.2⟩

private theorem walk_mono_roots (P : Pkg) {U R R' S S' : Fix} (hR : R.sub R') (hS : S.sub S') :
    Fix.sub (walk P U R S) (walk P U R' S') := by
  intro b h
  simp only [walk, Bool.or_eq_true, Bool.and_eq_true, List.any_eq_true, Bool.not_eq_true'] at h ⊢
  rcases h with (h | ⟨hr, hu⟩) | ⟨⟨a, ha, hs, he⟩, hb⟩
  · exact Or.inl (Or.inl (hS b h))
  · exact Or.inl (Or.inr ⟨hR b hr, hu⟩)
  · exact Or.inr ⟨⟨a, ha, hS a hs, he⟩, hb⟩

theorem reach_mono_roots (P : Pkg) (U : Fix) {R R' : Fix} (hR : R.sub R') :
    (reach P U R).sub (reach P U R') := by
  unfold reach
  suffices ∀ k, Fix.sub (getAt (walkL P U R k)) (getAt (walkL P U R' k)) from this _
  intro k
  induction k with
  | zero => exact fun _ h => h
  | succ k ih =>
    intro b hb
    simp only [walkL, getAt_tab, Bool.and_eq_true] at hb ⊢
    exact ⟨hb.1, walk_mono_roots P hR ih b hb.2⟩

/-- `takenOut` with every fix, unexported or not, counted as not keeping its name. -/
def takenOutWith (P : Pkg) (X : Fix) (F : Fix) : Fix := takenOut P (X.union F)

theorem takenOut_anti (P : Pkg) (X : Fix) : Antitone (takenOutWith P X) := by
  intro F G hFG c h
  have hU : (X.union F).sub (X.union G) := fun i hi => by
    simp only [Fix.union, Bool.or_eq_true] at hi ⊢
    exact hi.imp id (hFG i)
  simp only [takenOutWith, takenOut, takenOutL, getAt_tab, Bool.and_eq_true, decide_eq_true_eq] at h ⊢
  refine ⟨h.1, ?_⟩
  have h := h.2
  simp only [takenOutBy] at h ⊢
  split at h
  · rename_i d _
    split at h
    · exact reach_anti P _ hU c h
    · rw [Bool.or_eq_true] at h ⊢
      rcases h with h | h
      · left
        simp only [Bool.and_eq_true] at h ⊢
        exact ⟨h.1, reach_anti P _ hU _ h.2⟩
      · right
        rw [List.any_eq_true] at h ⊢
        obtain ⟨e, he, hh⟩ := h
        refine ⟨e, he, ?_⟩
        rw [Bool.and_eq_true] at hh ⊢
        refine ⟨hh.1, ?_⟩
        have : (X.union G) e = false := by simpa using hh.2
        simp [not_of_sub hU this]
    · exact h
  · exact h

/-! ## Claims on the package -/

/-- Values of one const block (`s.id`): after settling, each is fixed or none is. A value left
out keeps its name, and holds every other value of the same block. -/
theorem sets_stay_whole (P : Pkg) (J : Fix) (hJ : Within P.length J) {c e : Nat} {s : ConstSet}
    {d : Decl} (hd : P[c]? = some d) (hk : d.kind = .value) (hs : d.set = some s)
    (he : (P[e]?.map fun d' => d'.set.any (·.id == s.id)).getD false = true) (hce : c ≠ e)
    (hfix : settle P.length (takenOutWith P (fun _ => false)) J c = true) :
    settle P.length (takenOutWith P (fun _ => false)) J e = true := by
  have hcl := settle_closed (T := takenOutWith P (fun _ => false)) J hJ c hfix
  have hel : e < P.length := by
    cases h : P[e]? with
    | none => simp [h] at he
    | some _ => exact (List.getElem?_eq_some_iff.mp h).1
  cases hse : settle P.length (takenOutWith P (fun _ => false)) J e
  · exfalso
    have hany : ((List.range P.length).any fun e' => e' != c &&
        (P[e']?.map fun d' => d'.set.any (·.id == s.id)).getD false &&
        !(Fix.union (fun _ => false) (settle P.length (takenOutWith P fun _ => false) J)) e') =
        true := by
      rw [List.any_eq_true]
      refine ⟨e, List.mem_range.mpr hel, ?_⟩
      simp [he, hse, Fix.union, Ne.symm hce]
    have hcn : c < P.length := (List.getElem?_eq_some_iff.mp hd).1
    simp only [takenOutWith, takenOut, takenOutL, getAt_tab, takenOutBy, hd, hk, hs, hany, Bool.or_true,
      Bool.and_true, hcn, decide_true] at hcl
    exact absurd hcl (by simp)
  · rfl

/-- Once settled, no path from any kept root through kept declarations reaches a fixed type:
the fixes leave no exported declaration returning a type its callers cannot name. -/
theorem nothing_hands_out_a_fixed_type (P : Pkg) (J : Fix) (hJ : Within P.length J) (c : Nat)
    (ht : P.isType c = true)
    (hfix : settle P.length (takenOutWith P (fun _ => false)) J c = true) :
    ¬ Reachable P (settle P.length (takenOutWith P (fun _ => false)) J) P.root c := by
  intro hreach
  have hcl := settle_closed (T := takenOutWith P (fun _ => false)) J hJ c hfix
  have hcn : c < P.length := hJ c (rounds_sub P.length J c hfix)
  simp only [Pkg.isType, Pkg.kind, beq_iff_eq] at ht
  cases hd : P[c]? with
  | none => simp [hd] at ht
  | some d =>
    simp only [hd, Option.map_some, Option.some.injEq] at ht
    have hU : (Fix.union (fun _ => false) (settle P.length (takenOutWith P fun _ => false) J)) =
        settle P.length (takenOutWith P fun _ => false) J := by
      funext i; simp [Fix.union]
    simp only [takenOutWith, takenOut, takenOutL, getAt_tab, takenOutBy, hd, ht, hcn, decide_true,
      Bool.true_and, hU] at hcl
    have hr := (reach_iff_reachable P (settle P.length (takenOutWith P (fun _ => false)) J)
      P.root c).mpr hreach
    unfold reach at hr
    rw [hcl] at hr
    exact absurd hr (by simp)

/-! ## Rejected rules of settling

Each rule below changes what stops the walk, drops the hold of a set, or merges distinct const
blocks of the same type, and the package beside it shows what breaks. `X` is what an earlier run
unexported, and `F` what this run fixes. The walk stops a root at `Rstop` and a method at `Mstop`;
the real walk stops both at `X ∪ F`. -/

def walkV (P : Pkg) (Rstop Mstop R : Fix) (S : Fix) (b : Nat) : Bool :=
  S b || (R b && !Rstop b) ||
    ((List.range P.length).any fun a =>
      S a && (P[a]?.map (·.edges.contains b)).getD false) && (P.isType b || !Mstop b)

def walkVL (P : Pkg) (Rstop Mstop R : Fix) : Nat → List Bool
  | 0 => []
  | k + 1 => tab P.length (walkV P Rstop Mstop R (getAt (walkVL P Rstop Mstop R k)))

/-- A rule's run: `rootsX` stops a root only at what an earlier run unexported, `methodsX` a
method, `hold` keeps the hold of a block, and `byType` keys blocks by their type instead of block
identity. -/
def runV (P : Pkg) (rootsX methodsX hold byType : Bool) (J X : Fix) : List Bool :=
  settleL P.length (fun F =>
    let U := X.union F
    let reachFrom (R : Fix) := getAt (walkVL P (if rootsX then X else U) (if methodsX then X else U) R
      (P.length + 1))
    let all := reachFrom P.root
    let out := reachFrom P.outsideRoot
    tab P.length fun c =>
      match P[c]? with
      | some d =>
        match d.kind, d.set with
        | .type, _ => all c
        | .value, some s =>
          (P.isType s.typ && out s.typ) || (hold && (List.range P.length).any fun e =>
            e != c && (P[e]?.map fun d' => d'.set.any fun s' =>
              if byType then s'.typ == s.typ else s'.id == s.id).getD false && !U e)
        | _, _ => false
      | none => false) fun i => J i && !X i

/-- Both runs of a rule: the second with the first's fixes unexported. -/
def twoRuns (P : Pkg) (rootsX methodsX hold byType : Bool) (J : Fix) : List Bool × List Bool :=
  let r₁ := runV P rootsX methodsX hold byType J fun _ => false
  (r₁, runV P rootsX methodsX hold byType J (getAt r₁))

/-- A type `T` withheld before settling, its method `M`, and the type `U` that `M` returns.
The same run unexports `M`, and so nothing that keeps its name hands `U` out. -/
def methodPkg : Pkg :=
  [⟨.type, false, [1], none⟩, ⟨.method, false, [2], none⟩, ⟨.type, false, [], none⟩]

/-- Following a method the same run unexports withholds `U`, and the next run, which no longer
finds `M` exported, fixes it: one run of -fix does not settle the package. The real walk fixes
`M` and `U` together. -/
theorem follow_fixed_member_rule_rejected :
    let J : Fix := fun i => i == 1 || i == 2
    twoRuns methodPkg false true true false J = ([false, true, false], [false, false, true]) ∧
    twoRuns methodPkg false false true false J = ([false, true, true], [false, false, false]) := by
  decide

/-- A func `F` that returns a type `T`, both unexported by the run. -/
def funcPkg : Pkg := [⟨.func, false, [1], none⟩, ⟨.type, false, [], none⟩]

/-- Counting a root the same run unexports as keeping its name, every type keeps itself: `T` is
never fixed, though once `F` is unexported nothing hands it out. The real walk fixes `F` and `T`
together. -/
theorem fixed_root_rule_rejected :
    let J : Fix := fun i => i < 2
    twoRuns funcPkg true false true false J = ([true, false], [false, false]) ∧
    twoRuns funcPkg false false true false J = ([true, true], [false, false]) := by
  decide

/-- A type `T`, and two values of its const block, the second withheld before settling. -/
def setPkg : Pkg :=
  [⟨.type, false, [], none⟩, ⟨.value, false, [0], some ⟨0, 0⟩⟩, ⟨.value, false, [0], some ⟨0, 0⟩⟩]

/-- Without the hold, the first value is fixed while the second keeps its name: the block is
split, which `sets_stay_whole` rules out. -/
theorem sibling_hold_rule_rejected :
    let J : Fix := fun i => i == 1
    (twoRuns setPkg false false false false J).1 = [false, true, false] ∧
    (twoRuns setPkg false false true false J).1 = [false, false, false] := by
  decide

/-- A type `T` with two separate `const` blocks: block 0 has a value withheld before settling,
and block 1 has two fixable values. -/
def twoBlocksPkg : Pkg :=
  [⟨.type, false, [], none⟩,
   ⟨.value, false, [0], some ⟨0, 0⟩⟩, ⟨.value, false, [0], some ⟨0, 0⟩⟩,
   ⟨.value, false, [0], some ⟨1, 0⟩⟩, ⟨.value, false, [0], some ⟨1, 0⟩⟩]

/-- Keying const sets by their type merges distinct `const` blocks: the withheld value in block 0
would wrongly hold block 1 as well. Go's `*constSet` is per block, so block 1 is fixed. -/
theorem merged_sets_rule_rejected :
    let J : Fix := fun i => i == 1 || i == 3 || i == 4
    (twoRuns twoBlocksPkg false false true true J).1 = [false, false, false, false, false] ∧
    (twoRuns twoBlocksPkg false false true false J).1 = [false, false, false, true, true] := by
  decide

end Declscope.ShrinkSettle
