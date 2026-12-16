/-!
# The rename keeps every selector and every type assertion

The model of the retired spec `rename_selections`. The Go code is `selectionsFree` in
`internal/rename.go`.

A method's name, and the field name an embedded type gives, are selected through types, not
scopes. `x.name` selects the shallowest member of that name on x's type, and fails when two
are equally shallow. A type that holds the renamed member (a holder) sees it at some depth:
a method at depth 0 on its receiver and deeper where an embedding promotes it, the field at
depth 0 in the struct that embeds the type and deeper beyond. The guard:

| Check | Go | What it keeps |
| --- | --- | --- |
| No holder has any member of the new name, at any depth | `selects(holder, newName)` on the owner and every holder | selectors of either name |
| A method: no interface of the package asks for the old name or the new one | `asked[obj.Name()] \|\| asked[newName]` | type assertions |
| An embedded type: no interface of the package asks for the old name | `asked[obj.Name()]` | type assertions: the field stops hiding a deeper method of that name |

The retired spec had one holder, a renamed member, one member of the new name and one more of the
old name, each at depth 0 to 2. Here a package has any number of holders, each with any number
of members at any depths. `guard_sound` proves that every selector that selected the renamed
member still selects it once rewritten, that every other selector of either name selects what
it did, that no interface's answer changes, and that no type declares a name twice.

`asked_new_embedded_rule_rejected` is why the guard is no broader than needed: a field is in no
method set, so an interface asking for the new name does not withhold the rename of an
embedded type. The other rejected rules are each check dropped.

Out of scope:
- Tied to `selectionsFree` in `internal/rename.go` (unexported-to-unexported renames), not
  `internal/shrink/rename.go` (which renames exported declarations to unexported ones and relies on
  separate escape, exposure, and static-satisfaction checks).
- The method set of a pointer against a value, method signatures, and interface type constraints
  are omitted; `inSet` models name-by-name method membership on each holder.
- Preservation of existing `new`-name selectors in `guard_sound` holds vacuously on affected
  holders, since the guard forbids any existing `new` member there.

`TestRenameSelectionsAgreesWithLean` holds the Go code to the model.
-/

namespace Declscope.RenameSelections

variable {α : Type} [DecidableEq α]

structure Member (α : Type) where
  name : α
  depth : Nat
  isMethod : Bool
  /-- It is the renamed method, or the field the renamed type gives. -/
  renamed : Bool
  deriving DecidableEq, Repr

/-- A holder: every member of a type, with its depth. -/
abbrev Holder (α : Type) := List (Member α)

/-- `n` selects the member at `i`: it is named `n`, and every other member named `n` is deeper.
A tie at the shallowest depth selects nothing. -/
def selects (h : Holder α) (n : α) (i : Nat) : Bool :=
  (h[i]?).any fun m => m.name == n && (List.range h.length).all fun j =>
    j == i || (h[j]?).all fun m' => m'.name != n || decide (m.depth < m'.depth)

/-- The holder's method set has `n`, so it satisfies an interface that asks for `n`. -/
def inSet (h : Holder α) (n : α) : Bool :=
  (List.range h.length).any fun i => selects h n i && (h[i]?).any (·.isMethod)

/-- No two members of one name at depth 0: the type compiles. -/
def once (h : Holder α) : Bool :=
  (List.range h.length).all fun i => (List.range h.length).all fun j =>
    i == j || (h[i]?).all fun m => (h[j]?).all fun m' =>
      m.name != m'.name || m.depth != 0 || m'.depth != 0

/-- The holder once the member is renamed. -/
def rename (new : α) (h : Holder α) : Holder α :=
  h.map fun m => if m.renamed then { m with name := new } else m

def renamedAt (h : Holder α) (i : Nat) : Bool := (h[i]?).any (·.renamed)

inductive Kind where
  | method
  | embedded
  deriving DecidableEq, Repr

/-- The renamed members are named `old`, and are methods exactly when a method is renamed. -/
def wf (k : Kind) (old : α) (h : Holder α) : Prop :=
  ∀ m ∈ h, m.renamed = true → m.name = old ∧ m.isMethod = (k == .method)

/-- The guard as implemented. -/
def guard (k : Kind) (asked : List α) (old new : α) (hs : List (Holder α)) : Bool :=
  hs.all (fun h => !h.any (·.renamed) || !h.any (·.name == new)) &&
    match k with
    | .method => !asked.contains old && !asked.contains new
    | .embedded => !(hs.any (·.any (·.renamed)) && asked.contains old)

/-! ## Claims -/

omit [DecidableEq α] in
private theorem rename_getElem (new : α) (h : Holder α) (j : Nat) :
    (rename new h)[j]? =
      (h[j]?).map fun m => if m.renamed then { m with name := new } else m := by
  simp [rename]

omit [DecidableEq α] in
/-- A holder with no renamed member is left as it is. -/
private theorem rename_unaffected (new : α) (h : Holder α) (hu : h.any (·.renamed) = false) :
    rename new h = h := by
  simp only [List.any_eq_false, Bool.not_eq_true] at hu
  unfold rename
  conv => rhs; rw [← List.map_id h]
  exact List.map_congr_left fun m hm => by simp [hu m hm]

private theorem selects_some {h : Holder α} {n : α} {i : Nat} (hs : selects h n i = true) :
    ∃ m, h[i]? = some m ∧ m.name = n ∧
      ∀ j < h.length, j ≠ i → ∀ m', h[j]? = some m' → m'.name = n → m.depth < m'.depth := by
  simp only [selects, Option.any_eq_true, Bool.and_eq_true, beq_iff_eq, List.all_eq_true,
    List.mem_range, Bool.or_eq_true, Option.all_eq_true, bne_iff_ne, ne_eq,
    decide_eq_true_eq] at hs
  obtain ⟨m, hm, hn, hall⟩ := hs
  refine ⟨m, hm, hn, fun j hj hji m' hm' hn' => ?_⟩
  rcases hall j hj with h' | h'
  · exact absurd (by simpa using h') hji
  · rcases h' m' hm' with h'' | h''
    · exact absurd hn' h''
    · exact h''

private theorem selects_of {h : Holder α} {n : α} {i : Nat} (m : Member α) (hm : h[i]? = some m)
    (hn : m.name = n)
    (hd : ∀ j < h.length, j ≠ i → ∀ m', h[j]? = some m' → m'.name = n → m.depth < m'.depth) :
    selects h n i = true := by
  simp only [selects, Option.any_eq_true, Bool.and_eq_true, beq_iff_eq, List.all_eq_true,
    List.mem_range, Bool.or_eq_true, Option.all_eq_true, bne_iff_ne, ne_eq,
    decide_eq_true_eq]
  refine ⟨m, hm, hn, fun j hj => ?_⟩
  by_cases hji : j = i
  · exact Or.inl (by simp [hji])
  · right
    intro m' hm'
    by_cases hn' : m'.name = n
    · exact Or.inr (hd j hj hji m' hm' hn')
    · exact Or.inl hn'

/-- Selection reads, of each member, only whether it is named `n` and its depth. -/
private theorem selects_congr (h h' : Holder α) (n n' : α) (hl : h'.length = h.length)
    (he : ∀ j : Nat, (h'[j]?).map (fun m : Member α => (m.name == n', m.depth)) =
      (h[j]?).map (fun m : Member α => (m.name == n, m.depth))) (i : Nat) :
    selects h' n' i = selects h n i := by
  have tr : ∀ (a b : Holder α) (na nb : α), a.length = b.length →
      (∀ j : Nat, (a[j]?).map (fun m : Member α => (m.name == na, m.depth)) =
        (b[j]?).map (fun m : Member α => (m.name == nb, m.depth))) →
      selects a na i = true → selects b nb i = true := by
    intro a b na nb hl he hs
    obtain ⟨m, hm, hn, hd⟩ := selects_some hs
    have e := he i
    rw [hm] at e
    cases hb : b[i]? with
    | none => simp [hb] at e
    | some mb =>
      simp only [hb, Option.map_some, Option.some.injEq, Prod.mk.injEq, hn, beq_self_eq_true]
        at e
      refine selects_of mb hb (by simpa using e.1.symm) ?_
      intro j hj hji m' hm' hn'
      have e' := he j
      rw [hm'] at e'
      cases ha : a[j]? with
      | none => simp [ha] at e'
      | some ma =>
        simp only [ha, Option.map_some, Option.some.injEq, Prod.mk.injEq, hn',
          beq_self_eq_true] at e'
        have := hd j (hl ▸ hj) hji ma ha (by simpa using e'.1)
        omega
  rw [Bool.eq_iff_iff]
  exact ⟨tr h' h n' n hl he, tr h h' n n' hl.symm (fun j => (he j).symm)⟩

/-- The guard makes the rename sound, for any number of holders and members:
- a selector that selected the renamed member, rewritten, still selects it;
- a selector of the old name that selected another member still selects it;
- a selector of the new name selects what it did;
- every interface the package declares is satisfied by each holder as before;
- no type declares a name twice. -/
theorem guard_sound (k : Kind) (asked : List α) (old new : α) (hs : List (Holder α))
    (hne : old ≠ new) (hw : ∀ h ∈ hs, wf k old h) (hg : guard k asked old new hs = true) :
    ∀ h ∈ hs,
      (∀ i, selects h old i = true → renamedAt h i = true → selects (rename new h) new i = true) ∧
      (∀ i, selects h old i = true → renamedAt h i = false → selects (rename new h) old i = true) ∧
      (∀ i, selects h new i = true → selects (rename new h) new i = true) ∧
      (∀ n ∈ asked, inSet (rename new h) n = inSet h n) ∧
      (once h = true → once (rename new h) = true) := by
  intro h hh
  simp only [guard, Bool.and_eq_true, List.all_eq_true, Bool.or_eq_true, Bool.not_eq_true',
    List.any_eq_false, beq_iff_eq] at hg
  obtain ⟨hfree, hk⟩ := hg
  have hwh := hw h hh
  by_cases hu : h.any (·.renamed) = false
  · rw [rename_unaffected new h hu]
    exact ⟨fun i _ hr => absurd hr (by
        simp only [renamedAt, Option.any_eq_true, not_exists, not_and]
        intro m hm
        simp only [List.any_eq_false, Bool.not_eq_true] at hu
        simp [hu m (List.mem_of_getElem? hm)]),
      fun _ h1 _ => h1, fun _ h1 => h1, fun _ _ => rfl, id⟩
  have hu' : h.any (·.renamed) = true := by simpa using hu
  have hnew : ∀ m ∈ h, m.name ≠ new := by
    rcases hfree h hh with h1 | h1
    · obtain ⟨x, hx, hr⟩ := List.any_eq_true.mp hu'
      exact absurd hr (h1 x hx)
    · simpa using h1
  have getr : ∀ (j : Nat) (m : Member α), (rename new h)[j]? = some m →
      ∃ m₀ : Member α, h[j]? = some m₀ ∧
      m = (if m₀.renamed then { m₀ with name := new } else m₀) := by
    intro j m hj
    rw [rename_getElem] at hj
    cases e : h[j]? with
    | none => simp [e] at hj
    | some m₀ => exact ⟨m₀, rfl, by simp [e] at hj; exact hj.symm⟩
  have hlen : (rename new h).length = h.length := by simp [rename]
  refine ⟨?_, ?_, ?_, ?_, ?_⟩
  · -- the rewritten selector
    intro i hsel hr
    obtain ⟨m, hm, hn, hd⟩ := selects_some hsel
    have hmr : m.renamed = true := by simpa [renamedAt, hm] using hr
    refine selects_of { m with name := new } (by simp [rename_getElem, hm, hmr]) rfl ?_
    intro j hj hji m' hm' hn'
    obtain ⟨m₀, h₀, rfl⟩ := getr j m' hm'
    by_cases r₀ : m₀.renamed
    · simp only [r₀, ite_true] at hn' ⊢
      exact hd j (hlen ▸ hj) hji m₀ h₀ (hwh m₀ (List.mem_of_getElem? h₀) r₀).1
    · simp only [r₀, Bool.false_eq_true, ite_false] at hn'
      exact absurd hn' (hnew m₀ (List.mem_of_getElem? h₀))
  · -- a selector of the old name left alone
    intro i hsel hr
    obtain ⟨m, hm, hn, hd⟩ := selects_some hsel
    have hmr : m.renamed = false := by simpa [renamedAt, hm] using hr
    refine selects_of m (by simp [rename_getElem, hm, hmr]) hn ?_
    intro j hj hji m' hm' hn'
    obtain ⟨m₀, h₀, rfl⟩ := getr j m' hm'
    by_cases r₀ : m₀.renamed
    · simp only [r₀, ite_true] at hn'
      exact absurd hn'.symm hne
    · simp only [r₀, Bool.false_eq_true, ite_false] at hn' ⊢
      exact hd j (hlen ▸ hj) hji m₀ h₀ hn'
  · -- nothing on the holder was named new
    intro i hsel
    obtain ⟨m, hm, hn, -⟩ := selects_some hsel
    exact absurd hn (hnew m (List.mem_of_getElem? hm))
  · -- every interface
    intro n hn
    have hany : hs.any (·.any (·.renamed)) = true := List.any_eq_true.mpr ⟨h, hh, hu'⟩
    have hnold : n ≠ old := by
      intro e
      subst e
      cases k with
      | method => simp_all
      | embedded => simp [hany, hn] at hk
    unfold inSet
    rw [hlen]
    by_cases e : n = new
    · -- only an embedded type gets here, and its field is in no method set
      subst e
      have hk' : k = .embedded := by cases k <;> simp_all
      have lhs : ∀ i, (selects (rename n h) n i && ((rename n h)[i]?).any (·.isMethod)) = false := by
        intro i
        cases hsel : selects (rename n h) n i
        · rfl
        · obtain ⟨m, hm, hmn, -⟩ := selects_some hsel
          obtain ⟨m₀, h₀, rfl⟩ := getr i m hm
          by_cases r₀ : m₀.renamed
          · have := (hwh m₀ (List.mem_of_getElem? h₀) r₀).2
            have hm' : m₀.isMethod = false := by rw [this, hk']; rfl
            simp [hm, r₀, hm']
          · simp only [r₀, Bool.false_eq_true, ite_false] at hmn
            exact absurd hmn (hnew m₀ (List.mem_of_getElem? h₀))
      have rhs : ∀ i, (selects h n i && (h[i]?).any (·.isMethod)) = false := by
        intro i
        cases hsel : selects h n i
        · rfl
        · obtain ⟨m, hm, hmn, -⟩ := selects_some hsel
          exact absurd hmn (hnew m (List.mem_of_getElem? hm))
      simp [lhs, rhs]
    · have same : ∀ j : Nat,
          ((rename new h)[j]?).map (fun m : Member α => (m.name == n, m.depth)) =
            (h[j]?).map (fun m : Member α => (m.name == n, m.depth)) ∧
          ((rename new h)[j]?).any (·.isMethod) = (h[j]?).any (·.isMethod) := by
        intro j
        rw [rename_getElem]
        cases e' : h[j]? with
        | none => simp
        | some m₀ =>
          by_cases r₀ : m₀.renamed
          · have := (hwh m₀ (List.mem_of_getElem? e') r₀).1
            have a : (new == n) = false := beq_false_of_ne (Ne.symm e)
            have b : (old == n) = false := beq_false_of_ne (Ne.symm hnold)
            simp [r₀, this, a, b]
          · simp [r₀]
      congr 1
      funext i
      rw [selects_congr h (rename new h) n n hlen (fun j => (same j).1) i, (same i).2]
  · -- no name declared twice
    intro ho
    simp only [once, List.all_eq_true, List.mem_range, Bool.or_eq_true, beq_iff_eq,
      Option.all_eq_true, bne_iff_ne, ne_eq] at ho ⊢
    intro i hi j hj
    rw [hlen] at hi hj
    rcases ho i hi j hj with e | ho
    · exact Or.inl e
    right
    intro m hm m' hm'
    obtain ⟨m₀, h₀, rfl⟩ := getr i m hm
    obtain ⟨m₀', h₀', rfl⟩ := getr j m' hm'
    have := ho m₀ h₀ m₀' h₀'
    have n₀ := hnew m₀ (List.mem_of_getElem? h₀)
    have n₀' := hnew m₀' (List.mem_of_getElem? h₀')
    by_cases r : m₀.renamed <;> by_cases r' : m₀'.renamed
    · have a := (hwh m₀ (List.mem_of_getElem? h₀) r).1
      have b := (hwh m₀' (List.mem_of_getElem? h₀') r').1
      simp_all
    · simp only [r, r', ite_true, Bool.false_eq_true, ite_false]
      exact Or.inl (Or.inl (Ne.symm n₀'))
    · simp only [r, r', ite_true, Bool.false_eq_true, ite_false]
      exact Or.inl (Or.inl n₀)
    · simp only [r, r', Bool.false_eq_true, ite_false]
      exact this

/-! ## Rejected rules -/

/-- A check of the guard. -/
inductive Check where
  | newOnHolders
  | askedOld
  | askedNew
  deriving DecidableEq, Repr

/-- The guard with one check dropped. -/
def guardWithout (c : Check) (k : Kind) (asked : List α) (old new : α)
    (hs : List (Holder α)) : Bool :=
  (c == .newOnHolders || hs.all (fun h => !h.any (·.renamed) || !h.any (·.name == new))) &&
    match k with
    | .method => (c == .askedOld || !asked.contains old) && (c == .askedNew || !asked.contains new)
    | .embedded => c == .askedOld || !(hs.any (·.any (·.renamed)) && asked.contains old)

inductive Name where
  | old
  | new
  deriving DecidableEq, Repr

open Name

/-- A deeper method of the new name. A selector `x.new` selected it, and after the rename the
renamed method, shallower, takes it over. So the guard asks for the new name at any depth, not
only where it would hide the member. -/
theorem deeper_new_rule_rejected :
    let h : Holder Name := [⟨old, 0, true, true⟩, ⟨new, 1, true, false⟩]
    guard .method [] old new [h] = false ∧ guardWithout .newOnHolders .method [] old new [h] ∧
      selects h new 1 ∧ !selects (rename new h) new 1 := by
  decide

/-- A type that embeds the method's receiver and has a field of the new name. The receiver
itself has none. A selector of the method through the embedder, rewritten, selects the field.
So the guard asks every holder, not only the receiver. -/
theorem embedder_rule_rejected :
    let owner : Holder Name := [⟨old, 0, true, true⟩]
    let embedder : Holder Name := [⟨old, 1, true, true⟩, ⟨new, 0, false, false⟩]
    guard .method [] old new [owner, embedder] = false ∧
      guardWithout .newOnHolders .method [] old new [owner, embedder] ∧
      selects embedder old 0 ∧ !selects (rename new embedder) new 0 := by
  decide

/-- An interface asks for a method's old name. The type stops satisfying it. -/
theorem asked_old_method_rule_rejected :
    let h : Holder Name := [⟨old, 0, true, true⟩]
    guard .method [old] old new [h] = false ∧ guardWithout .askedOld .method [old] old new [h] ∧
      inSet h old ∧ !inSet (rename new h) old := by
  decide

/-- An interface asks for a method's new name. The type starts satisfying it. -/
theorem asked_new_method_rule_rejected :
    let h : Holder Name := [⟨old, 0, true, true⟩]
    guard .method [new] old new [h] = false ∧ guardWithout .askedNew .method [new] old new [h] ∧
      !inSet h new ∧ inSet (rename new h) new := by
  decide

/-- An interface asks for an embedded type's old name. The field hid a deeper method of that
name. Renamed, it hides it no more, and the type starts satisfying the interface. -/
theorem asked_old_embedded_rule_rejected :
    let h : Holder Name := [⟨old, 0, false, true⟩, ⟨old, 1, true, false⟩]
    guard .embedded [old] old new [h] = false ∧
      guardWithout .askedOld .embedded [old] old new [h] ∧
      !inSet h old ∧ inSet (rename new h) old := by
  decide

/-- An interface asks for an embedded type's new name. A field is in no method set, so the
rename changes no answer, and the guard offers it. A guard that asked here, as it does for a
method, would withhold a sound rename. -/
theorem asked_new_embedded_rule_rejected :
    let h : Holder Name := [⟨old, 0, false, true⟩]
    guard .embedded [new] old new [h] ∧ inSet h new = inSet (rename new h) new := by
  decide

/-! ## The table the differential test reads -/

/-- The types of the table's package: `h` embeds `e1` and `f1`, and `e1` embeds `e2`. -/
inductive Place where
  | h
  | e1
  | f1
  | e2
  deriving DecidableEq, Repr

def Place.all : List Place := [.h, .e1, .f1, .e2]

/-- The depth, in the type `t`, of a member declared on `p`. -/
def Place.depthIn : Place → Place → Option Nat
  | .h, .h => some 0
  | .e1, .h => some 1
  | .f1, .h => some 1
  | .e2, .h => some 2
  | .e1, .e1 => some 0
  | .e2, .e1 => some 1
  | .f1, .f1 => some 0
  | .e2, .e2 => some 0
  | _, _ => none

/-- A member declared on a type: a field or a method. -/
structure Decl where
  place : Place
  isMethod : Bool
  deriving DecidableEq, Repr

/-- One package. The renamed member is declared on `h` or `e1`: a method, or a field the
renamed type gives as it is embedded there. Another member may take the new name, another the
old one, and interfaces may ask for either name. -/
structure Row where
  kind : Kind
  place : Place
  newMember : Option Decl
  oldMember : Option Decl
  asksOld : Bool
  asksNew : Bool
  deriving DecidableEq, Repr

def Row.asked (r : Row) : List Name :=
  (if r.asksOld then [old] else []) ++ (if r.asksNew then [new] else [])

def Row.holder (r : Row) (t : Place) : Holder Name :=
  ((r.place.depthIn t).map fun d => ⟨old, d, r.kind == .method, true⟩).toList ++
    (r.newMember.bind fun m => (m.place.depthIn t).map fun d => ⟨new, d, m.isMethod, false⟩).toList ++
    (r.oldMember.bind fun m => (m.place.depthIn t).map fun d => ⟨old, d, m.isMethod, false⟩).toList

def Row.holders (r : Row) : List (Holder Name) := Place.all.map r.holder

def Row.verdict (r : Row) : Bool := guard r.kind r.asked old new r.holders

/-- Two members of one name on one type do not compile. -/
def Row.valid (r : Row) : Bool := r.oldMember.all (·.place != r.place)

def Decl.all : List (Option Decl) :=
  [none] ++ Place.all.flatMap fun place => [false, true].map fun isMethod => some ⟨place, isMethod⟩

def Row.all : List Row :=
  ([Kind.method, .embedded].flatMap fun kind => [Place.h, .e1].flatMap fun place =>
    Decl.all.flatMap fun newMember => Decl.all.flatMap fun oldMember =>
    [false, true].flatMap fun asksOld => [false, true].map fun asksNew =>
    { kind, place, newMember, oldMember, asksOld, asksNew }).filter (·.valid)

end Declscope.RenameSelections
