/-!
# An ignore beside a file the pass cannot read

The model of the retired spec `unused_ignore_unseen`. The Go code is `reportUnusedIgnores` and
`ignoreMayCrossUnseen` in `internal/ignore.go`, `mayCrossUnseen` and `literalNames` in
`internal/subject.go`, and `surplusBlindOnlyToExcluded` in `internal/surplus.go`.

`UnusedIgnore` judges an ignore within one pass. Here some files of the package are behind
build constraints. A configuration reads some of them, and leaves the others out, reading
those for their names only (`unseenFiles.names`). Every such file writes a name of the
package: its package clause. The ignore is on one declaration, and covers one rule:

| Rule | What a run has for it to silence | The run keeps it, beside a file it leaves out, where |
| --- | --- | --- |
| boundary | a crossing into the declaration, in a file every run reads or in one this run reads | the file writes the declaration's name, or, for a field, a type name or a container name an unkeyed literal fills the field through (`mayCrossUnseen`) |
| surplus | its finding, made only where the run reads every file | always: any name may be a use (`surplusBlindOnlyToExcluded`) |
| another rule, such as qualify | its finding, which reads the declaration alone | never |

A run reports the ignore unused where it has nothing for it to silence and does not keep it.

The retired spec had one constrained file, read by one configuration and left out by the other.
Here a declaration has any number of them, and a configuration is any choice of the ones it
reads. `one_passes_every` holds for every pair of configurations. A file-level ignore, which
reaches every declaration of its file, and a bare ignore, which covers every rule, are left
out. `TestIgnoreUnseenAgreesWithLean` holds the Go code to the model.
-/

namespace Declscope.UnusedIgnoreUnseen

inductive Rule where
  | boundary
  | surplus
  /-- A rule judged on the declaration alone, such as qualify. -/
  | other
  deriving DecidableEq, Repr

/-- What a file does with one name. -/
inductive Use where
  | none
  /-- It writes the name, and crosses into the declaration nowhere through it: a local of
  that name, a use from the declaration's own namespace, or a keyed literal. -/
  | written
  /-- It crosses into the declaration through the name, from another namespace. -/
  | crosses
  deriving DecidableEq, Repr

def Use.writes : Use → Bool
  | .none => false
  | _ => true

def Use.crossing : Use → Bool
  | .crosses => true
  | _ => false

/-- A file of the package behind a build constraint. -/
structure File where
  /-- The declaration's own name. -/
  name : Use
  /-- The field's struct, or a type defined over it or naming it. A crossing writes it in an
  unkeyed literal, as T{1}. -/
  typeName : Use
  /-- A slice, array or map type holding the struct. A crossing writes it as Items{{1}}. -/
  container : Use
  deriving DecidableEq, Repr

structure Decl where
  rule : Rule
  isField : Bool
  /-- A file every configuration reads crosses into it. -/
  seenCrossing : Bool
  /-- The finding of `.other` fires. -/
  otherFires : Bool
  files : List File
  deriving DecidableEq, Repr

/-- The file crosses into the declaration. Only a field is crossed by position. -/
def File.crosses (isField : Bool) (f : File) : Bool :=
  f.name.crossing || isField && (f.typeName.crossing || f.container.crossing)

/-- A configuration: whether it reads the constrained file at each index. -/
abbrev Config := Nat → Bool

def Decl.at (d : Decl) (c : Config) : List (File × Bool) := d.files.mapIdx fun i f => (f, c i)

/-- A constrained file the configuration reads has the property. -/
def Decl.read (d : Decl) (c : Config) (p : File → Bool) : Bool := (d.at c).any fun x => x.2 && p x.1

/-- A constrained file the configuration leaves out has the property. -/
def Decl.left (d : Decl) (c : Config) (p : File → Bool) : Bool := (d.at c).any fun x => !x.2 && p x.1

/-- The guards of `reportUnusedIgnores`. Each is on; a rejected rule turns one off. -/
structure Guards where
  /-- `mayCrossUnseen` reads the declaration's name. -/
  name : Bool := true
  /-- It reads a type name an unkeyed literal fills the field through: `ownerObj`, and the
  holders of `Sets.Literal` and `Sets.Constrained`. -/
  typeName : Bool := true
  /-- It reads a container name: the holders of `Sets.Elided` and `Sets.ElidedConstrained`. -/
  container : Bool := true
  /-- `ignoreMayCrossUnseen` asks it only of an ignore covering boundary. -/
  boundaryOnly : Bool := true
  /-- `surplusBlindOnlyToExcluded`. -/
  surplus : Bool := true
  deriving DecidableEq, Repr

/-- The left-out file may cross into the declaration: it writes one of the names a crossing
needs (`mayCrossUnseen`). -/
def File.mayCross (g : Guards) (isField : Bool) (f : File) : Bool :=
  g.name && f.name.writes ||
    isField && (g.typeName && f.typeName.writes || g.container && f.container.writes)

/-- A crossing into the declaration, in a file the run reads. -/
def Decl.crossed (d : Decl) (c : Config) : Bool := d.seenCrossing || d.read c (File.crosses d.isField)

/-- The run reads every constrained file. -/
def Decl.readsAll (d : Decl) (c : Config) : Bool := !d.left c fun _ => true

/-- The run has a finding for the ignore to silence. surplus fires where nothing crosses, and
only where the run reads every file. -/
def Decl.finding (d : Decl) (c : Config) : Bool :=
  match d.rule with
  | .boundary => d.crossed c
  | .surplus => !d.crossed c && d.readsAll c
  | .other => d.otherFires

def Decl.keepsBy (g : Guards) (d : Decl) (c : Config) : Bool :=
  match d.rule with
  | .boundary => d.left c (File.mayCross g d.isField)
  | .surplus => g.surplus && !d.readsAll c
  | .other => !g.boundaryOnly && d.left c (File.mayCross g d.isField)

def Decl.unusedBy (g : Guards) (d : Decl) (c : Config) : Bool := !d.finding c && !d.keepsBy g c

def Decl.unused (d : Decl) (c : Config) : Bool := d.unusedBy {} c

theorem mem_at {d : Decl} {c : Config} {f : File} {b : Bool} (h : (f, b) ∈ d.at c) :
    ∃ i, ∃ hi : i < d.files.length, d.files[i] = f ∧ c i = b := by
  obtain ⟨i, hi, he⟩ := List.mem_mapIdx.mp h
  simp only [Prod.mk.injEq] at he
  exact ⟨i, hi, he⟩

/-- A file one configuration reads, another reads or leaves out. -/
theorem read_or_left {d : Decl} {c₁ c₂ : Config} {p : File → Bool} (h : d.read c₁ p = true) :
    d.read c₂ p = true ∨ d.left c₂ p = true := by
  obtain ⟨⟨f, b⟩, hm, hb⟩ := List.any_eq_true.mp h
  simp only [Bool.and_eq_true] at hb
  obtain ⟨i, hi, hf, -⟩ := mem_at hm
  have hm₂ : (f, c₂ i) ∈ d.at c₂ := List.mem_mapIdx.mpr ⟨i, hi, by simp [hf]⟩
  cases hc : c₂ i
  · exact Or.inr (List.any_eq_true.mpr ⟨_, hm₂, by simp [hc, hb.2]⟩)
  · exact Or.inl (List.any_eq_true.mpr ⟨_, hm₂, by simp [hc, hb.2]⟩)

theorem left_mono {d : Decl} {c : Config} {p q : File → Bool} (hpq : ∀ f, p f = true → q f = true)
    (h : d.left c p = true) : d.left c q = true := by
  obtain ⟨x, hm, hb⟩ := List.any_eq_true.mp h
  simp only [Bool.and_eq_true] at hb
  exact List.any_eq_true.mpr ⟨x, hm, by simp [hb.1, hpq _ hb.2]⟩

/-- A run that reads every file reads what another run reads. -/
theorem read_of_readsAll {d : Decl} {c₁ c₂ : Config} {p : File → Bool}
    (h₂ : d.readsAll c₂ = true) (h : d.read c₁ p = true) : d.read c₂ p = true := by
  rcases read_or_left (c₂ := c₂) h with h' | h'
  · exact h'
  · have := left_mono (q := fun _ => true) (fun _ _ => rfl) h'
    simp [Decl.readsAll, this] at h₂

theorem crosses_mayCross (isField : Bool) (f : File) (h : f.crosses isField = true) :
    f.mayCross {} isField = true := by
  rcases f with ⟨n, t, k⟩
  cases n <;> cases t <;> cases k <;> cases isField <;>
    simp_all [File.crosses, File.mayCross, Use.crossing, Use.writes]

/-! ## Claims -/

/-- One ignore passes every configuration wherever any of them needs it, for any number of
constrained files and any choice of the ones each reads. -/
theorem one_passes_every (d : Decl) (c₁ c₂ : Config) (h : d.finding c₁ = true) :
    d.unused c₂ = false := by
  simp only [Decl.unused, Decl.unusedBy, Bool.and_eq_false_iff, Bool.not_eq_false']
  cases hr : d.rule
  · simp only [Decl.finding, Decl.crossed, hr, Bool.or_eq_true] at h
    simp only [Decl.finding, Decl.keepsBy, Decl.crossed, hr, Bool.or_eq_true]
    rcases h with h | h
    · exact Or.inl (Or.inl h)
    · rcases read_or_left (c₂ := c₂) h with h' | h'
      · exact Or.inl (Or.inr h')
      · exact Or.inr (left_mono (crosses_mayCross d.isField) h')
  · simp only [Decl.finding, hr, Bool.and_eq_true, Bool.not_eq_true'] at h
    simp only [Decl.finding, Decl.keepsBy, hr, Bool.true_and]
    cases ha : d.readsAll c₂
    · exact Or.inr rfl
    · left
      have : d.crossed c₂ = false := by
        have h1 := h.1
        simp only [Decl.crossed, Bool.or_eq_false_iff] at h1 ⊢
        refine ⟨h1.1, Bool.eq_false_iff.mpr fun h₂ => ?_⟩
        have := read_of_readsAll h.2 h₂
        simp [h1.2] at this
      simp [this]
  · simp only [Decl.finding, hr] at h
    simp [Decl.finding, hr, h]

/-- The run that reads every file keeps nothing: it reports every ignore it does not need. So
a stale ignore is reported, by that run, wherever that run is a configuration. -/
theorem all_read_keeps_nothing (d : Decl) :
    d.unused (fun _ => true) = !d.finding (fun _ => true) := by
  have hl : ∀ p, d.left (fun _ => true) p = false := by
    intro p
    simp only [Decl.left, List.any_eq_false]
    intro x hx
    obtain ⟨i, _, -, hb⟩ := mem_at (f := x.1) (b := x.2) hx
    simp [← hb]
  cases hr : d.rule <;> simp [Decl.unused, Decl.unusedBy, Decl.keepsBy, Decl.readsAll, hr, hl]

/-- Where no constrained file writes a name a crossing into the declaration needs, every
configuration finds the same for boundary, and keeps nothing: the keep reads the names, not
the presence of a file. -/
theorem boundary_agrees_without_names (d : Decl) (c₁ c₂ : Config) (hr : d.rule = .boundary)
    (h : ∀ f ∈ d.files, f.mayCross {} d.isField = false) :
    d.finding c₁ = d.finding c₂ ∧ d.unused c₁ = d.unused c₂ ∧ d.keepsBy {} c₁ = false := by
  have none : ∀ c (p : File → Bool), (∀ f, p f = true → f.mayCross {} d.isField = true) →
      d.read c p = false ∧ d.left c p = false := by
    intro c p hp
    have nf : ∀ x ∈ d.at c, p x.1 = false := by
      intro x hx
      obtain ⟨i, hi, hf, -⟩ := mem_at (f := x.1) (b := x.2) hx
      refine Bool.eq_false_iff.mpr fun hx' => ?_
      have := h x.1 (hf ▸ List.getElem_mem hi)
      simp [hp _ hx'] at this
    constructor <;>
      exact List.any_eq_false.mpr fun x hx => by simp [nf x hx]
  have r := fun c => (none c (File.crosses d.isField) (crosses_mayCross d.isField)).1
  have l := fun c => (none c (File.mayCross {} d.isField) fun _ h => h).2
  simp [Decl.unused, Decl.unusedBy, Decl.finding, Decl.keepsBy, Decl.crossed, hr, r, l]

/-! ## A limit, and the rejected rules -/

def decl (rule : Rule) (isField : Bool) (files : List File) : Decl := ⟨rule, isField, false, false, files⟩

/-- The limit #406 names. Two files under opposite constraints, such as gui and !gui, both
write the name, and neither crosses. Every real configuration reads one of them, so none has a
finding. But each keeps the ignore, as each sees the other file left out, and the run that
reads both is no configuration. The tool does not solve constraints, so
`all_read_keeps_nothing` is the whole promise. -/
theorem opposite_constraints_keep_stale :
    let d := decl .boundary false [⟨.written, .none, .none⟩, ⟨.written, .none, .none⟩]
    let gui : Config := (· == 0)
    let notGui : Config := (· == 1)
    d.finding gui = false ∧ d.unused gui = false ∧ d.finding notGui = false ∧
      d.unused notGui = false := by
  decide

/-- Each guard, dropped, breaks a claim. `read` reads the one constrained file, and `left`
leaves it out.
- Without the declaration's name, a crossing by name behind the constraint (#168) is called
  unused where the file is left out: `one_passes_every`.
- Without the type names, an unkeyed literal behind the constraint (#172), as T{1}:
  `one_passes_every`.
- Without the container names, Items{{1}} behind the constraint (#414): `one_passes_every`.
- Without `surplusBlindOnlyToExcluded`, an ignore of surplus the run that reads the file
  needs: `one_passes_every`.
- Keeping an ignore of another rule beside a name, a rule that reads no file, makes the runs
  disagree on it. -/
theorem each_guard_needed :
    let read : Config := fun _ => true
    let left : Config := fun _ => false
    let named := decl .boundary false [⟨.crosses, .none, .none⟩]
    let unkeyed := decl .boundary true [⟨.none, .crosses, .none⟩]
    let elided := decl .boundary true [⟨.none, .none, .crosses⟩]
    let surplus := decl .surplus false [⟨.none, .none, .none⟩]
    let other := decl .other false [⟨.written, .none, .none⟩]
    named.finding read ∧ named.unusedBy { name := false } left ∧
      unkeyed.finding read ∧ unkeyed.unusedBy { typeName := false } left ∧
      elided.finding read ∧ elided.unusedBy { container := false } left ∧
      surplus.finding read ∧ surplus.unusedBy { surplus := false } left ∧
      other.unused read ∧ !other.unusedBy { boundaryOnly := false } left := by
  decide

/-! ## The table the differential test reads -/

def Use.all : List Use := [.none, .written, .crosses]

/-- What one constrained file does with a declaration that is no field: its name only. -/
def File.ofName : List File := Use.all.map fun n => ⟨n, .none, .none⟩

/-- What one constrained file does with a field: one of its three names, used one way. -/
def File.ofField : List File :=
  File.ofName ++ [Use.written, .crosses].flatMap fun u => [⟨.none, u, .none⟩, ⟨.none, .none, u⟩]

def pairs (fs : List File) : List (List File) := fs.flatMap fun f₁ => fs.map fun f₂ => [f₁, f₂]

/-- Two constrained files, under the tags t1 and t2. boundary on a field: 2 · 49; on any
other declaration: 2 · 9; surplus: 2 · 9; another rule: 2 · 9. 152 rows. -/
def table : List Decl :=
  ([false, true].flatMap fun seen =>
    (pairs File.ofField).map (⟨.boundary, true, seen, false, ·⟩) ++
      (pairs File.ofName).map (⟨.boundary, false, seen, false, ·⟩) ++
      (pairs File.ofName).map (⟨.surplus, false, seen, false, ·⟩)) ++
  [false, true].flatMap fun fires => (pairs File.ofName).map (⟨.other, false, false, fires, ·⟩)

/-- The four configurations of two files, as the bits each reads. -/
def configs : List (Bool × Bool) := [(false, false), (true, false), (false, true), (true, true)]

def config : Bool × Bool → Config
  | (b₁, b₂) => fun i => if i == 0 then b₁ else if i == 1 then b₂ else false

end Declscope.UnusedIgnoreUnseen
