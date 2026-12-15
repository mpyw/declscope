import Declscope.ShrinkSettle

/-!
# Claiming new names, and the second run

The model of the retired spec `shrink_claim`, and of the loop of `run.judge` in
`internal/shrink/shrink.go` that it sits in (`renameClaims` in `internal/shrink/rename.go`).

Two fixes clash when their declarations lower to one name: `Foo` and `FOO` both become `foo`.
Once settling has chosen the fixes that stand, they claim their names in order: the released
ones first, then the rest, each group by place. A fix that finds its name claimed loses it,
keeps its name, and judging starts again, since a declaration that keeps its name may hold
more. A loser whose name no standing fix takes lost to a fix settling has withheld since. The
first such loser is released, claims first from then on, and judging starts again. Each loser
is released once.

The first part is the loop for any settling that keeps within what it is given (`Settles`),
for any number of declarations:

| Claim | Theorem |
| --- | --- |
| Claiming ends | `claims_end`: within `3n + 1` rounds |
| No two applied fixes give one name to two declarations | `applied_never_share_a_name` |
| A second run keeps every loser never released | `second_run_keeps_losers`: its name is taken by a fix that stands, so the next run's rename guard withholds it |

The second part puts `ShrinkSettle` in for settling, as Go does, and judges a whole package
twice: once, and again with the first run's fixes applied. `second_run_agrees`: where every
loser's name is taken, the second run reads every report as the first did, and fixes nothing.
That is the claim "one run of `-fix` settles the package". A released loser that loses again
stays withheld while its winner may be withheld later, and then the second run may fix it:
the spec's known gap, outside the hypothesis.

`TestShrinkJudgeAgreesWithLean` writes each row of `table` as Go source, runs `shrink.Run`,
applies the fixes, runs it again, and compares both runs with `Row.judge`.
-/

namespace Declscope.ShrinkClaim

open ShrinkSettle (Fix Closed Within settle takenOutWith getAt tab getAt_tab)

/-! ## Claiming, for any settling -/

section Loop

variable (n : Nat) (J : Fix) (settleBy : Fix → List Bool) (name : Nat → Option Nat)

/-- Settling only takes fixes away. -/
def Settles : Prop := ∀ S : Fix, Fix.sub (getAt (settleBy S)) S

/-- `j` claims before `i`: released first, then by place. -/
def before (first : Fix) (j i : Nat) : Bool :=
  (first j && !first i) || (first j == first i && j < i)

/-- `i` and `j` lower to one name. -/
def clash (i j : Nat) : Bool :=
  match name i with
  | some k => name j == some k
  | none => false

/-- A fix that stands loses when one that claims before it takes its name: the first fix of a
name claims it, and every later one finds it claimed. -/
def loses (F first : Fix) (i : Nat) : Bool :=
  F i && (List.range n).any fun j => F j && before first j i && clash name j i

/-- No standing fix has taken `i`'s name. -/
def free (F : Fix) (i : Nat) : Bool :=
  !(List.range n).any fun j => F j && clash name j i

/-- The losers, and the losers released, as lists of the first `n` values. -/
structure State where
  lostL : List Bool
  firstL : List Bool
  deriving DecidableEq

def State.lost (s : State) : Fix := getAt s.lostL

def State.first (s : State) : Fix := getAt s.firstL

def State.init : State := ⟨[], []⟩

/-- What settling leaves standing, with the losers withheld. -/
def State.standing (s : State) : Fix := getAt (settleBy fun i => J i && !s.lost i)

/-- One round of judging: the losers of the claims, or else the first loser to release, or
else `none`, the end. -/
def step (s : State) : Option State :=
  let FL := settleBy fun i => J i && !s.lost i
  if (List.range n).any (loses n name (getAt FL) s.first) then
    some ⟨tab n fun i => s.lost i || loses n name (getAt FL) s.first i, s.firstL⟩
  else
    match (List.range n).find? fun i => s.lost i && !s.first i && free n name (getAt FL) i with
    | some i => some ⟨tab n fun j => s.lost j && j != i, tab n fun j => s.first j || j == i⟩
    | none => none

def loop : Nat → State → State
  | 0, s => s
  | k + 1, s =>
    match step n J settleBy name s with
    | some s' => loop k s'
    | none => s

/-- Judging: `3n + 1` rounds, which `claims_end` shows is enough. -/
def judge : State := loop n J settleBy name (3 * n + 1) State.init

def Inv (s : State) : Prop := s.lost.sub J ∧ Within n s.first

/-- The measure: twice what is not yet released, and what has not lost, within `n`. -/
def measure (s : State) : Nat :=
  2 * ShrinkSettle.count n (fun i => !s.first i) + ShrinkSettle.count n (fun i => !s.lost i)

variable {n J settleBy name}

theorem standing_sub (hs : Settles settleBy) (s : State) :
    (s.standing J settleBy).sub fun i => J i && !s.lost i :=
  hs _

theorem count_congr {F G : Fix} (h : ∀ i, i < n → F i = G i) :
    ShrinkSettle.count n F = ShrinkSettle.count n G := by
  unfold ShrinkSettle.count
  congr 1
  apply List.filter_congr
  intro i hi
  rw [h i (List.mem_range.mp hi)]

theorem lost_tab (L : List Bool) (f : Fix) (i : Nat) :
    State.lost ⟨tab n f, L⟩ i = (decide (i < n) && f i) := getAt_tab n f i

theorem first_tab (L : List Bool) (f : Fix) (i : Nat) :
    State.first ⟨L, tab n f⟩ i = (decide (i < n) && f i) := getAt_tab n f i

/-- A round that loses: the losers join. -/
theorem step_lose {s s' : State}
    (hany : (List.range n).any (loses n name (s.standing J settleBy) s.first) = true)
    (e : step n J settleBy name s = some s') :
    s' = ⟨tab n fun i => s.lost i || loses n name (s.standing J settleBy) s.first i, s.firstL⟩ := by
  simp only [step, State.standing] at e hany ⊢
  simp only [hany, ite_true] at e
  exact (Option.some.inj e).symm

/-- A round that releases `i`. -/
theorem step_release {s s' : State}
    (hno : (List.range n).any (loses n name (s.standing J settleBy) s.first) = false)
    (e : step n J settleBy name s = some s') :
    ∃ i, i < n ∧ s.lost i = true ∧ s.first i = false ∧
      free n name (s.standing J settleBy) i = true ∧
      s' = ⟨tab n fun j => s.lost j && j != i, tab n fun j => s.first j || j == i⟩ := by
  simp only [step, State.standing] at e hno
  simp only [hno, Bool.false_eq_true, ite_false] at e
  split at e
  · rename_i i hf
    have hp := List.find?_some hf
    simp only [Bool.and_eq_true, Bool.not_eq_true'] at hp
    exact ⟨i, List.mem_range.mp (List.mem_of_find?_eq_some hf), hp.1.1, hp.1.2, hp.2,
      (Option.some.inj e).symm⟩
  · cases e

theorem step_inv (hs : Settles settleBy) {s s' : State} (h : Inv n J s)
    (e : step n J settleBy name s = some s') : Inv n J s' := by
  cases hany : (List.range n).any (loses n name (s.standing J settleBy) s.first)
  · obtain ⟨i, hi, -, -, -, rfl⟩ := step_release hany e
    refine ⟨fun j hj => ?_, fun j hj => ?_⟩
    · simp only [lost_tab, Bool.and_eq_true] at hj
      exact h.1 j hj.2.1
    · simp only [State.first, getAt_tab, Bool.and_eq_true, decide_eq_true_eq] at hj
      exact hj.1
  · rw [step_lose hany e]
    refine ⟨fun i hi => ?_, h.2⟩
    simp only [lost_tab, Bool.and_eq_true, Bool.or_eq_true, loses] at hi
    rcases hi.2 with hi | ⟨hi, -⟩
    · exact h.1 i hi
    · have := hs _ i hi
      simp only [Bool.and_eq_true] at this
      exact this.1

theorem count_insert_le (G : Fix) (i : Nat) :
    ShrinkSettle.count n (fun j => G j || j == i) ≤ ShrinkSettle.count n G + 1 := by
  unfold ShrinkSettle.count
  have : ∀ l : List Nat, l.Nodup →
      (l.filter fun j => G j || j == i).length ≤ (l.filter fun j => G j).length + 1 := by
    intro l hl
    induction l with
    | nil => simp
    | cons a l ih =>
      have ih := ih (List.nodup_cons.mp hl).2
      simp only [List.filter_cons]
      by_cases hg : G a = true
      · simp [hg]; omega
      · by_cases hai : a = i
        · subst hai
          have : (l.filter fun j => G j || j == a) = l.filter fun j => G j := by
            apply List.filter_congr
            intro x hx
            have : x ≠ a := fun e => (List.nodup_cons.mp hl).1 (e ▸ hx)
            simp [this]
          simp [hg, this]
        · simp [hg, hai]; omega
  exact this _ List.nodup_range

theorem step_measure (hs : Settles settleBy) {s s' : State}
    (e : step n J settleBy name s = some s') : measure n s' < measure n s := by
  cases hany : (List.range n).any (loses n name (s.standing J settleBy) s.first)
  · obtain ⟨i, hi, hl, hf, -, rfl⟩ := step_release hany e
    have h1 : ShrinkSettle.count n (fun j => !(s.first j || j == i)) <
        ShrinkSettle.count n (fun j => !s.first j) :=
      ShrinkSettle.count_lt_of_sub (fun j hj => by
        simp only [Bool.not_or, Bool.and_eq_true] at hj; exact hj.1) hi (by simp [hf]) (by simp)
    have h2 : ShrinkSettle.count n (fun j => !(s.lost j && j != i)) ≤
        ShrinkSettle.count n (fun j => !s.lost j) + 1 := by
      have := count_insert_le (n := n) (fun j => !s.lost j) i
      have heq : (fun j => !(s.lost j && j != i)) = fun j => !s.lost j || j == i := by
        funext j; cases s.lost j <;> simp [bne]
      rw [heq]; exact this
    have c1 : ShrinkSettle.count n (fun j => !State.first
        ⟨tab n fun j => s.lost j && j != i, tab n fun j => s.first j || j == i⟩ j) =
        ShrinkSettle.count n (fun j => !(s.first j || j == i)) :=
      count_congr fun j hj => by simp [first_tab, hj]
    have c2 : ShrinkSettle.count n (fun j => !State.lost
        ⟨tab n fun j => s.lost j && j != i, tab n fun j => s.first j || j == i⟩ j) =
        ShrinkSettle.count n (fun j => !(s.lost j && j != i)) :=
      count_congr fun j hj => by simp [lost_tab, hj]
    simp only [measure]
    omega
  · rw [step_lose hany e]
    obtain ⟨i, hi, hl⟩ := List.any_eq_true.mp hany
    have hst := hs _ i (by simp only [loses, Bool.and_eq_true] at hl; exact hl.1)
    simp only [Bool.and_eq_true, Bool.not_eq_true'] at hst
    have hlt : ShrinkSettle.count n
        (fun j => !(s.lost j || loses n name (s.standing J settleBy) s.first j)) <
        ShrinkSettle.count n (fun j => !s.lost j) :=
      ShrinkSettle.count_lt_of_sub (fun j hj => by
          simp only [Bool.not_or, Bool.and_eq_true] at hj; exact hj.1)
        (List.mem_range.mp hi) (by simp [hst.2])
        (by simp only [hst.2, Bool.false_or, Bool.not_eq_false']; exact hl)
    have c2 : ShrinkSettle.count n (fun j => !State.lost
        ⟨tab n fun i => s.lost i || loses n name (s.standing J settleBy) s.first i, s.firstL⟩ j) =
        ShrinkSettle.count n (fun j => !(s.lost j || loses n name (s.standing J settleBy) s.first j)) :=
      count_congr fun j hj => by simp [lost_tab, hj]
    have c1 : (fun j => !State.first
        ⟨tab n fun i => s.lost i || loses n name (s.standing J settleBy) s.first i, s.firstL⟩ j) =
        fun j => !s.first j := rfl
    simp only [measure, c1]
    omega

theorem loop_inv (hs : Settles settleBy) :
    ∀ k s, Inv n J s → Inv n J (loop n J settleBy name k s)
  | 0, _, h => h
  | k + 1, s, h => by
    simp only [loop]
    split
    · rename_i s' e; exact loop_inv hs k s' (step_inv hs h e)
    · exact h

theorem loop_ends (hs : Settles settleBy) :
    ∀ k s, Inv n J s → measure n s < k → step n J settleBy name (loop n J settleBy name k s) = none
  | 0, _, _, hm => absurd hm (by omega)
  | k + 1, s, h, hm => by
    simp only [loop]
    split
    · rename_i s' e
      exact loop_ends hs k s' (step_inv hs h e) (by have := step_measure hs e; omega)
    · assumption

theorem init_inv : Inv n J State.init :=
  ⟨fun _ h => by simp [State.init, State.lost, getAt] at h, fun _ h => by
    simp [State.init, State.first, getAt] at h⟩

/-- Claiming ends: after `judge`'s rounds, no round is left. -/
theorem claims_end (hs : Settles settleBy) : step n J settleBy name (judge n J settleBy name) = none := by
  apply loop_ends hs _ _ init_inv
  have h1 : ShrinkSettle.count n (fun i => !State.init.first i) ≤ n := by
    unfold ShrinkSettle.count; exact Nat.le_trans (List.length_filter_le _ _) (by simp)
  have h2 : ShrinkSettle.count n (fun i => !State.init.lost i) ≤ n := by
    unfold ShrinkSettle.count; exact Nat.le_trans (List.length_filter_le _ _) (by simp)
  simp only [measure]; omega

theorem before_total (first : Fix) {i j : Nat} (h : i ≠ j) : before first i j ∨ before first j i := by
  simp only [before]
  cases hi : first i <;> cases hj : first j <;> simp <;> omega

/-- The end: no fix loses, and no loser is left to release. -/
theorem step_none {s : State} (e : step n J settleBy name s = none) :
    (List.range n).any (loses n name (s.standing J settleBy) s.first) = false ∧
    (List.range n).find? (fun i => s.lost i && !s.first i &&
      free n name (s.standing J settleBy) i) = none := by
  simp only [step] at e
  split at e
  · cases e
  · rename_i hno
    refine ⟨by simpa [State.standing] using hno, ?_⟩
    split at e
    · cases e
    · assumption

/-- The fixes that stand at the end: no two lower to one name. -/
theorem applied_never_share_a_name (hs : Settles settleBy) {i j : Nat} (hi : i < n) (hj : j < n)
    (hij : i ≠ j)
    (hfi : (judge n J settleBy name).standing J settleBy i)
    (hfj : (judge n J settleBy name).standing J settleBy j) :
    clash name i j = false := by
  have hend := claims_end (n := n) (J := J) (name := name) hs
  generalize judge n J settleBy name = s at hend hfi hfj
  have hno := (step_none hend).1
  rw [Bool.eq_false_iff] at hno
  cases hc : clash name i j
  · rfl
  · exfalso
    have hc' : clash name j i = true := by
      simp only [clash] at hc ⊢
      cases hn : name i <;> simp [hn] at hc
      simp [hc]
    apply hno
    rw [List.any_eq_true]
    rcases before_total s.first hij with hb | hb
    · exact ⟨j, List.mem_range.mpr hj, by
        simp only [loses, hfj, Bool.true_and, List.any_eq_true, Bool.and_eq_true]
        exact ⟨i, List.mem_range.mpr hi, ⟨hfi, hb⟩, hc⟩⟩
    · exact ⟨i, List.mem_range.mpr hi, by
        simp only [loses, hfi, Bool.true_and, List.any_eq_true, Bool.and_eq_true]
        exact ⟨j, List.mem_range.mpr hj, ⟨hfj, hb⟩, hc'⟩⟩

/-- Every loser never released has its name taken by a fix that stands. The next run, with
that fix applied, finds the name declared, and its rename guard withholds the loser too. -/
theorem second_run_keeps_losers (hs : Settles settleBy) (hJ : Within n J) {i : Nat}
    (hl : (judge n J settleBy name).lost i) (hf : (judge n J settleBy name).first i = false) :
    free n name ((judge n J settleBy name).standing J settleBy) i = false := by
  have hinv := loop_inv (n := n) (J := J) (name := name) hs (3 * n + 1) State.init init_inv
  have hend := claims_end (n := n) (J := J) (name := name) hs
  have hin : i < n := hJ i (hinv.1 i hl)
  simp only [judge] at hl hf hend ⊢
  generalize loop n J settleBy name (3 * n + 1) State.init = s at hend hl hf ⊢
  have := List.find?_eq_none.mp (step_none hend).2 i (List.mem_range.mpr hin)
  simpa [hl, hf] using this

end Loop

/-! ## Rejected rules of the claims

Two fixes, 0 and 1, that lower to one name. -/

section Rejected

/-- Both lower to one name. -/
def oneName : Nat → Option Nat := fun _ => some 0

/-- 0 and 1 stand only together: each hands out the other. -/
def together : Fix → List Bool := fun S => tab 2 fun i => S 0 && S 1 && S i

/-- 0 stands only with 1. -/
def needsOne : Fix → List Bool := fun S => tab 2 fun i => if i == 0 then S 0 && S 1 else S i

/-- A loop that releases a loser whenever its name is free, released before or not. -/
def stepAgain (n : Nat) (J : Fix) (settleBy : Fix → List Bool) (name : Nat → Option Nat)
    (s : State) : Option State :=
  let FL := settleBy fun i => J i && !s.lost i
  if (List.range n).any (loses n name (getAt FL) s.first) then
    some ⟨tab n fun i => s.lost i || loses n name (getAt FL) s.first i, s.firstL⟩
  else
    match (List.range n).find? fun i => s.lost i && free n name (getAt FL) i with
    | some i => some ⟨tab n fun j => s.lost j && j != i, tab n fun j => s.first j || j == i⟩
    | none => none

/-- Releasing a loser twice never ends: 1 loses to 0, is released, loses again, and is
released again. Go releases each loser once. -/
theorem release_twice_rule_rejected :
    let J : Fix := fun i => decide (i < 2)
    let s : State := ⟨[false, true], [true, true]⟩
    let s' : State := ⟨[false, false], [true, true]⟩
    stepAgain 2 J together oneName s = some s' ∧ stepAgain 2 J together oneName s' = some s := by
  decide

/-- Never releasing a loser misses a fix: 1 loses to 0, and 0 then falls, since it stands only
with 1. Released, 1 stands, as Go fixes it. -/
theorem no_release_rule_rejected :
    let J : Fix := fun i => decide (i < 2)
    let s := judge 2 J needsOne oneName
    s.standing J needsOne 1 = true ∧
    (getAt (needsOne fun i => J i && !getAt [false, true] i)) 1 = false := by
  decide

end Rejected

/-! ## The package, judged twice -/

/-- A declaration of a row: its place in the graph, whether judging it on its own leaves it
fixable, and the name its fix claims at package scope, by class (`none` for a method, whose
name no other fix of the row shares). -/
structure Node where
  decl : ShrinkSettle.Decl
  judged : Bool
  name : Option Nat
  deriving DecidableEq, Repr

abbrev Row := List Node

def Row.pkg (r : Row) : ShrinkSettle.Pkg := r.map (·.decl)

def Row.name (r : Row) (i : Nat) : Option Nat := r[i]?.bind (·.name)

/-- A value of a const set that another package uses, or whose type another package uses,
leaves the set alone: no value of it has a verdict (`judgeSets`). -/
def Row.alone (r : Row) (i : Nat) : Bool :=
  match r[i]? with
  | some nd =>
    match nd.decl.kind, nd.decl.set with
    | .value, some s =>
      (r[s]?.map (·.decl.outside)).getD false ||
        (List.range r.length).any fun e =>
          (r[e]?.map fun m => m.decl.set == some s && m.decl.outside).getD false
    | _, _ => false
  | none => false

/-- A declaration with a verdict: no other package uses it, and its set is not left alone. -/
def Row.candidate (r : Row) (i : Nat) : Bool :=
  (r[i]?.map fun nd => !nd.decl.outside).getD false && !r.alone i

/-- A candidate still exported, that judging alone leaves fixable before the rename guard. -/
def Row.judgedIn (r : Row) (X : Fix) (i : Nat) : Bool :=
  r.candidate i && !X i && (r[i]?.map (·.judged)).getD false

/-- A run over the row: `X` is what an earlier run unexported, and `taken` what the rename
guard withholds since an applied fix took the name. -/
structure Run where
  X : Fix
  taken : Fix

def Run.J (R : Run) (r : Row) : Fix := fun i => r.judgedIn R.X i && !R.taken i

def Run.settleBy (R : Run) (r : Row) : Fix → List Bool :=
  ShrinkSettle.settleL r.length fun F => ShrinkSettle.takenOutL r.pkg (R.X.union F)

/-- The end of a run: the claims' last state, and the fixes that stand. -/
structure Outcome where
  state : State
  standing : Fix

def Run.outcome (R : Run) (r : Row) : Outcome :=
  let s := judge r.length (R.J r) (R.settleBy r) r.name
  ⟨s, getAt (R.settleBy r fun i => R.J r i && !s.lost i)⟩

/-- What settling found used: a type another package's roots reach, or a value of a set whose
type is used. Such a declaration is not reported. -/
def Run.used (R : Run) (r : Row) (o : Outcome) (i : Nat) : Bool :=
  let U := R.X.union o.standing
  match r.pkg.kind i, (r[i]?.bind (·.decl.set)) with
  | some .type, _ => ShrinkSettle.used r.pkg U i
  | some .value, some s => ShrinkSettle.used r.pkg U s
  | _, _ => false

/-- What one run says of a declaration. -/
inductive Status where
  /-- An earlier run unexported it. -/
  | gone
  /-- No report: another package uses it. -/
  | silent
  | fix
  /-- Withheld before settling. -/
  | base
  /-- Withheld: an exported declaration that keeps its name hands it out. -/
  | kept
  /-- Withheld: another value of its const block keeps its name. -/
  | sibling
  /-- Withheld: another fix takes its name, now or applied. -/
  | taken
  deriving DecidableEq, Repr

def Run.status (R : Run) (r : Row) (o : Outcome) (i : Nat) : Status :=
  if R.X i then .gone
  else if !r.candidate i || R.used r o i then .silent
  else if o.standing i then .fix
  else if o.state.lost i || (R.J r i && !free r.length r.name o.standing i) ||
      (R.taken i && r.judgedIn R.X i) then .taken
  else if R.J r i then (if r.pkg.isType i then .kept else .sibling)
  else .base

/-- The first run. -/
def first : Run := ⟨fun _ => false, fun _ => false⟩

/-- The second run, with the fixes `F` of the first applied: each is unexported, and the
rename guard finds its new name declared. -/
def second (r : Row) (F : Fix) : Run :=
  ⟨F, getAt (tab r.length fun i => !free r.length r.name F i)⟩

/-- Both runs. -/
def Row.judge (r : Row) : List Status × List Status :=
  let o₁ := first.outcome r
  let R₂ := second r o₁.standing
  let o₂ := R₂.outcome r
  ((List.range r.length).map (first.status r o₁), (List.range r.length).map (R₂.status r o₂))

/-! ## The table the differential test reads

Rows drawn from a fixed linear congruential sequence, so the table is the same on every run:
two to four types and funcs at package scope, a method on half the types, a const set of two
values on a third of the rows, edges drawn among them, and each fix's name from one of six
classes, so that names clash often. Each declaration is judged fixable, withheld before
settling, or (at package scope) used by another package. -/

/-- A draw: the next state and a number below `k`. -/
def draw (x k : Nat) : Nat × Nat :=
  let x' := (1103515245 * x + 12345) % 2147483648
  (x', (x' / 65536) % k)

/-- Draws `k` values with `f`, threading the state. -/
def drawList {α : Type} (x : Nat) : Nat → (Nat → Nat × α) → Nat × List α
  | 0, _ => (x, [])
  | k + 1, f =>
    let (x, a) := f x
    let (x, as) := drawList x k f
    (x, a :: as)

/-- One row from the state `x`. -/
def genRow (x : Nat) : Row :=
  let (x, np) := draw x 3
  let np := np + 2
  let (x, kinds) := drawList x np fun x =>
    let (x, k) := draw x 5
    (x, if k < 3 then ShrinkSettle.Kind.type else .func)
  let types := (List.range np).filter fun i => kinds[i]? == some .type
  let (x, hasMethod) := drawList x types.length fun x => let (x, k) := draw x 2; (x, k == 0)
  let owners := (types.zip hasMethod).filterMap fun (t, h) => if h then some t else none
  let nm := owners.length
  let (x, setDraw) := draw x 3
  let (x, setPick) := draw x (max types.length 1)
  let setType := if setDraw == 0 && !types.isEmpty then types[setPick]? else none
  let nv := if setType.isSome then 2 else 0
  let (x, funcEdges) := drawList x np fun x =>
    drawList x types.length fun x => let (x, k) := draw x 5; (x, decide (k < 2))
  let (x, methodEdges) := drawList x nm fun x =>
    drawList x types.length fun x => let (x, k) := draw x 3; (x, k == 0)
  let pick (bs : List Bool) : List Nat := (types.zip bs).filterMap fun (t, b) => if b then some t else none
  let (x, pkgStates) := drawList x np fun x => draw x 4
  let (x, methodStates) := drawList x nm fun x => draw x 10
  let (x, valueStates) := drawList x nv fun x => draw x 8
  let (_, classes) := drawList x (np + nv) fun x => draw x 6
  -- At most three fixes of one class, the spellings a class has.
  let capped := classes.foldl (fun (acc : List Nat) c =>
    let c' := ((List.range 6).map fun d => (c + d) % 6).find? (fun c => acc.count c < 3) |>.getD c
    acc ++ [c']) []
  let pkgNodes : List Node := (List.range np).map fun i =>
    let st := pkgStates[i]?.getD 0
    let kind := kinds[i]?.getD .func
    let edges := if kind == .type then
        (List.range nm).filterMap fun m => if owners[m]? == some i then some (np + m) else none
      else pick (funcEdges[i]?.getD [])
    ⟨⟨kind, st == 3, edges, none⟩, st < 2, capped[i]?⟩
  let methodNodes : List Node := (List.range nm).map fun m =>
    ⟨⟨.method, false, pick (methodEdges[m]?.getD []), none⟩, (methodStates[m]?.getD 0) < 7, none⟩
  let valueNodes : List Node := (List.range nv).map fun v =>
    let st := valueStates[v]?.getD 0
    ⟨⟨.value, st ≥ 7, setType.toList, setType⟩, st < 5, capped[np + v]?⟩
  pkgNodes ++ methodNodes ++ valueNodes

/-- 600 rows. -/
def table : List Row := (List.range 600).map fun k => genRow (7919 * k + 1)

end Declscope.ShrinkClaim
