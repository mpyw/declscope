/-!
# Two renames in one run never take the same name

The model of the retired spec `rename_reserved`. The Go code is `renameFix`, `reserveForRename` and
the last checks of `safeToRename` in `internal/rename.go`, and `qualifyFinding` in
`internal/finding.go`, which tries a second name when the first is withheld.

Every fix of a pass is generated from one pre-fix state, so a fix cannot see the names other
fixes take. Two checks keep the names apart:

| Check | Go | What it keeps out |
| --- | --- | --- |
| The name is no name of the pre-fix package | `Pkg.Scope().Lookup` | a declaration that keeps its name |
| No earlier fix of the pass claimed the name | `renameState.reserved`, filled by `reserveForRename` | another renamed declaration |

The retired spec had two declarations and one fix each. Here a pass has any number of
declarations and tries any number of fixes, in any order. A declaration that a fix already
renamed is not tried again: `qualifyFinding` tries its second name only when the first is
withheld.

Out of scope: a name claimed for a fix that the baseline then withholds (`renameBaselined`)
stays claimed. That withholds more, never less, so it keeps every claim here. It is not
modelled. `TestRenameReservedAgreesWithLean` holds the Go code to the model.
-/

namespace Declscope.RenameReserved

variable {α : Type} [DecidableEq α]

/-- The fixes of one pass that were offered, in order: the declaration each renames (its
place in the package's list of names) and the name it takes. -/
abbrev Run (α : Type) := List (Nat × α)

/-- Every name a fix of the pass claimed (`renameState.reserved`). -/
def reserved (r : Run α) : List α := r.map (·.2)

/-- The guard: the name is free in the pre-fix package, which also refuses the declaration's
own name, and no earlier fix claimed it. -/
def free (orig : List α) (r : Run α) (n : α) : Bool :=
  !orig.contains n && !(reserved r).contains n

/-- One attempt: declaration `a.1` to the name `a.2`. -/
def step (orig : List α) (r : Run α) (a : Nat × α) : Run α :=
  if (r.map (·.1)).contains a.1 || !free orig r a.2 then r else r ++ [a]

/-- The fixes offered for a list of attempts. -/
def run (orig : List α) (as : List (Nat × α)) : Run α := as.foldl (step orig) []

/-- The name of declaration `i` once the fixes are applied. -/
def name (orig : List α) (r : Run α) (i : Nat) : Option α :=
  match r.find? (·.1 == i) with
  | some a => some a.2
  | none => orig[i]?

/-! ## Claims -/

/-- What the run keeps true: every name a fix takes is free in the pre-fix package, and no
two fixes rename one declaration or take one name. -/
def Inv (orig : List α) (r : Run α) : Prop :=
  (∀ a ∈ r, a.2 ∉ orig) ∧ r.Pairwise fun a b => a.1 ≠ b.1 ∧ a.2 ≠ b.2

theorem step_inv (orig : List α) (r : Run α) (a : Nat × α) (h : Inv orig r) :
    Inv orig (step orig r a) := by
  unfold step
  split
  · exact h
  · rename_i hc
    simp [free, reserved] at hc
    obtain ⟨h1, h2, h3⟩ := hc
    refine ⟨fun b hb => ?_, ?_⟩
    · rcases List.mem_append.mp hb with hb | hb
      · exact h.1 b hb
      · simp only [List.mem_singleton] at hb
        subst hb
        exact h2
    · refine List.pairwise_append.mpr ⟨h.2, by simp, fun b hb c hc => ?_⟩
      simp only [List.mem_singleton] at hc
      subst hc
      refine ⟨fun e => h1 b.2 ?_, fun e => h3 b.1 ?_⟩
      · rw [← e]; exact hb
      · rw [← e]; exact hb

theorem run_inv (orig : List α) (as : List (Nat × α)) : Inv orig (run orig as) := by
  unfold run
  suffices ∀ r, Inv orig r → Inv orig (as.foldl (step orig) r) from this [] (by simp [Inv])
  induction as with
  | nil => exact fun r h => h
  | cons a as ih => exact fun r h => ih _ (step_inv orig r a h)

theorem pairwise_mem {β : Type} {R : β → β → Prop} (hs : ∀ a b, R a b → R b a) :
    ∀ {l : List β}, l.Pairwise R → ∀ a ∈ l, ∀ b ∈ l, a ≠ b → R a b
  | [], _, a, ha, _, _, _ => absurd ha (by simp)
  | x :: xs, h, a, ha, b, hb, hab => by
    rw [List.pairwise_cons] at h
    simp only [List.mem_cons] at ha hb
    rcases ha with rfl | ha <;> rcases hb with rfl | hb
    · exact absurd rfl hab
    · exact h.1 b hb
    · exact hs _ _ (h.1 a ha)
    · exact pairwise_mem hs h.2 a ha b hb hab

/-- Two declarations of one package never end the run with one name, for any number of
declarations and any attempts in any order. -/
theorem names_stay_distinct (orig : List α) (as : List (Nat × α)) (hd : orig.Nodup)
    {i j : Nat} (hi : i < orig.length) (hj : j < orig.length) (hij : i ≠ j) :
    name orig (run orig as) i ≠ name orig (run orig as) j := by
  obtain ⟨hfree, hpw⟩ := run_inv orig as
  have hsym : ∀ a b : Nat × α, (a.1 ≠ b.1 ∧ a.2 ≠ b.2) → (b.1 ≠ a.1 ∧ b.2 ≠ a.2) :=
    fun _ _ h => ⟨Ne.symm h.1, Ne.symm h.2⟩
  unfold name
  cases ha : (run orig as).find? (·.1 == i) with
  | some a =>
    have ma := List.mem_of_find?_eq_some ha
    have ea : a.1 = i := by simpa using List.find?_some ha
    cases hb : (run orig as).find? (·.1 == j) with
    | some b =>
      have mb := List.mem_of_find?_eq_some hb
      have eb : b.1 = j := by simpa using List.find?_some hb
      have hne : a ≠ b := fun e => hij (by rw [← ea, ← eb, e])
      intro e
      exact (pairwise_mem hsym hpw a ma b mb hne).2 (Option.some.inj e)
    | none =>
      simp only [List.getElem?_eq_getElem hj]
      intro e
      exact hfree a ma (Option.some.inj e ▸ List.getElem_mem hj)
  | none =>
    cases hb : (run orig as).find? (·.1 == j) with
    | some b =>
      have mb := List.mem_of_find?_eq_some hb
      simp only [List.getElem?_eq_getElem hi]
      intro e
      exact hfree b mb (Option.some.inj e ▸ List.getElem_mem hi)
    | none =>
      intro e
      exact hij ((List.Nodup.getElem?_inj hi hd).mp e)

/-! ## Rejected rules -/

/-- The guard without the reservation: the name is only checked against the pre-fix
package. -/
def runUnreserved (orig : List Nat) (as : List (Nat × Nat)) : Run Nat :=
  as.foldl (fun r a => if (r.map (·.1)).contains a.1 || orig.contains a.2 then r
    else r ++ [a]) []

/-- Two declarations, 0 and 1, both aimed at the free name 2. The guard offers the first
fix and withholds the second. Without the reservation both are offered, and the package
ends with two declarations named 2. -/
theorem unreserved_rule_rejected :
    run [0, 1] [(0, 2), (1, 2)] = [(0, 2)] ∧
      name [0, 1] (runUnreserved [0, 1] [(0, 2), (1, 2)]) 0 =
        name [0, 1] (runUnreserved [0, 1] [(0, 2), (1, 2)]) 1 := by
  decide

/-- The guard without the pre-fix check: the name is only checked against the other fixes.
-/
def runReservedOnly (as : List (Nat × Nat)) : Run Nat :=
  as.foldl (fun r a => if (r.map (·.1)).contains a.1 || (reserved r).contains a.2 then r
    else r ++ [a]) []

/-- Declaration 0 aimed at the name of declaration 1, which no fix renames. The pre-fix
check withholds it. Without it, both end named 1. -/
theorem pre_fix_rule_rejected :
    run [0, 1] [(0, 1)] = [] ∧
      name [0, 1] (runReservedOnly [(0, 1)]) 0 = name [0, 1] (runReservedOnly [(0, 1)]) 1 := by
  decide

/-! ## The table the differential test reads -/

/-- Names for the table: `a` and `b` are the declarations the fixes rename, `c` is a third
declaration that keeps its name, and `f1` and `f2` are free. -/
inductive Word where
  | a | b | c | f1 | f2
  deriving DecidableEq, Repr

def Word.all : List Word := [.a, .b, .c, .f1, .f2]

def pkg : List Word := [.a, .b, .c]

/-- Each of `a` and `b`, in that order, gets a first name and maybe a second, which is
tried only when the first is withheld, as in `qualifyFinding`. -/
structure Row where
  first : Word × Word
  second : Option Word × Option Word
  deriving DecidableEq, Repr

def Row.attempts (r : Row) : List (Nat × Word) :=
  [(0, r.first.1)] ++ (r.second.1.map fun n => (0, n)).toList ++
    [(1, r.first.2)] ++ (r.second.2.map fun n => (1, n)).toList

/-- The names of `a`, `b` and `c` once the fixes are applied. -/
def Row.names (r : Row) : List Word :=
  [0, 1, 2].map fun i => (name pkg (run pkg r.attempts) i).getD .c

/-- 5 · 6 names for each of the two declarations: 900 rows. -/
def Row.all : List Row :=
  Word.all.flatMap fun n0 => ([none] ++ Word.all.map some).flatMap fun s0 =>
  Word.all.flatMap fun n1 => ([none] ++ Word.all.map some).map fun s1 =>
  { first := (n0, n1), second := (s0, s1) }

end Declscope.RenameReserved
