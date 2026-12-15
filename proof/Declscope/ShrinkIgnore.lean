/-!
# One ignore passes every build configuration of declscope shrink

The model of the retired spec `shrink_ignore`. The Go code is `judge`, `usedOutside`,
`neededWithoutConstrained` and `carrierRoots` in `internal/shrink/shrink.go`, with
`exclusions.qualifies` and `exclusions.writes` in `internal/shrink/exclusion.go`.

One exported declaration of an internal package carries //declscope:ignore overexported. A
repository runs shrink under several build configurations. A configuration builds some of the
files behind a build constraint, and leaves the others out, reading them for names only.

| Use from outside the package | In a file every configuration builds | In a constrained file the run builds | In a constrained file the run leaves out |
| --- | --- | --- | --- |
| named: `x.M` for a member, `pkg.T` for any other declaration | a use, seen in every configuration (`evidence.everywhere`) | a use | a use for a non-member (`qualifies`); none for a member |
| unnamed: an escape of a member's owner, or `pkg.F` of a function that hands out a type | a use | a use | a use for a non-member (`carrierRoots`); none for a member |
| an external test's `pkg.Name` | no use | no use | no use |

A member is a field or a method. Go uses one without writing its name, so a name in a file
the run leaves out is not enough, and the run reports it with its fix withheld. A run that
sees a use keeps the ignore of a member anyway when no file under no constraint names it and
a constrained file it builds reaches the package (`neededWithoutConstrained`): a run that
leaves that file out may report the member. Every other ignore that silences nothing is
reported unused.

The retired spec had one constrained file and two configurations. Here a declaration has any
number of constrained files, and a configuration is any choice of the files it builds.
`one_passes_every` holds for every pair of configurations. A type some struct embeds is left
out, as in the spec: shrink keeps its ignore as for a member, and reads `pkg.T` in a file it
leaves out as for any other declaration. `TestShrinkIgnoreAgreesWithLean` holds the Go code to
the model.
-/

namespace Declscope.ShrinkIgnore

inductive Kind where
  /-- A field or a method. -/
  | member
  | other
  deriving DecidableEq, Repr

/-- A file of another package behind a build constraint, and what it does with the
declaration. -/
structure File where
  named : Bool
  /-- For a member, an escape of its owner. For any other declaration, `pkg.F` of a function
  that returns it. -/
  unnamed : Bool
  /-- It is an external test of the package, and writes `pkg.Name`. -/
  extTest : Bool
  /-- It imports a path that reaches the package, and uses nothing of it. -/
  near : Bool
  deriving DecidableEq, Repr

def File.uses (f : File) : Bool := f.named || f.unnamed

/-- A file that uses the declaration reaches its package: a use is made through an import. -/
def File.reaches (f : File) : Bool := f.uses || f.extTest || f.near

structure Decl where
  kind : Kind
  /-- A file under no constraint names it. -/
  namedFree : Bool
  /-- A file under no constraint uses it without naming it. -/
  unnamedFree : Bool
  files : List File
  deriving DecidableEq, Repr

/-- A configuration: whether it builds the constrained file at each index. -/
abbrev Config := Nat → Bool

/-- Each constrained file, and whether the configuration builds it. -/
def Decl.at (d : Decl) (c : Config) : List (File × Bool) := d.files.mapIdx fun i f => (f, c i)

/-- A constrained file the configuration builds has the property. -/
def Decl.built (d : Decl) (c : Config) (p : File → Bool) : Bool := (d.at c).any fun x => x.2 && p x.1

/-- The guards a run reads. Each is on; a rejected rule turns one off. -/
structure Guards where
  /-- `exclusions.qualifies`: a left-out file's `pkg.Name` is a use of a non-member. -/
  qualifies : Bool := true
  /-- `carrierRoots` reads `exclusions.writes`: a left-out file's carrier holds a type. -/
  carriers : Bool := true
  /-- `neededWithoutConstrained` at all. -/
  keep : Bool := true
  /-- Its `usedImplicitly`: only a member is kept. -/
  implicit : Bool := true
  /-- Its `evidence.everywhere`: a name in a file under no constraint stops the keep. -/
  everywhere : Bool := true
  /-- Its `constrainedNear`: a constrained file the run builds reaches the package. -/
  near : Bool := true
  deriving DecidableEq, Repr

/-- What a run reads of a file it leaves out, for a declaration other than a member. -/
def File.readLeftOut (g : Guards) (f : File) : Bool := g.qualifies && f.named || g.carriers && f.unnamed

/-- The run sees a use from outside the package. -/
def Decl.seenBy (g : Guards) (d : Decl) (c : Config) : Bool :=
  d.namedFree || d.unnamedFree || (d.kind == .other && d.files.any (File.readLeftOut g)) ||
    d.built c File.uses

/-- The run keeps the ignore although it sees a use (`neededWithoutConstrained`). -/
def Decl.keepsBy (g : Guards) (d : Decl) (c : Config) : Bool :=
  g.keep && (!g.implicit || d.kind == .member) && (!g.everywhere || !d.namedFree) &&
    (!g.near || d.built c File.reaches)

def Decl.unusedBy (g : Guards) (d : Decl) (c : Config) : Bool := d.seenBy g c && !d.keepsBy g c

/-- The run would report the declaration without the ignore. -/
def Decl.reported (d : Decl) (c : Config) : Bool := !d.seenBy {} c

/-- The run reports the ignore unused. -/
def Decl.unused (d : Decl) (c : Config) : Bool := d.unusedBy {} c

theorem readLeftOut_default : File.readLeftOut {} = File.uses := by
  funext f; simp [File.readLeftOut, File.uses]

theorem mem_at {d : Decl} {c : Config} {f : File} {b : Bool} (h : (f, b) ∈ d.at c) :
    f ∈ d.files := by
  obtain ⟨i, hi, he⟩ := List.mem_mapIdx.mp h
  simp only [Prod.mk.injEq] at he
  exact he.1 ▸ List.getElem_mem hi

/-- A file the run builds is a file of the declaration. -/
theorem built_files {d : Decl} {c : Config} {p : File → Bool} (h : d.built c p = true) :
    d.files.any p = true := by
  obtain ⟨⟨f, b⟩, hm, hb⟩ := List.any_eq_true.mp h
  simp only [Bool.and_eq_true] at hb
  exact List.any_eq_true.mpr ⟨f, mem_at hm, hb.2⟩

theorem built_mono {d : Decl} {c : Config} {p q : File → Bool} (hpq : ∀ f, p f = true → q f = true)
    (h : d.built c p = true) : d.built c q = true := by
  obtain ⟨x, hm, hb⟩ := List.any_eq_true.mp h
  simp only [Bool.and_eq_true] at hb
  exact List.any_eq_true.mpr ⟨x, hm, by simp [hb.1, hpq _ hb.2]⟩

theorem built_none (d : Decl) (p : File → Bool) : d.built (fun _ => false) p = false := by
  simp only [Decl.built, List.any_eq_false]
  intro x hx
  obtain ⟨i, _, he⟩ := List.mem_mapIdx.mp hx
  simp [← he]

theorem other_beq_member : (Kind.other == Kind.member) = false := rfl
theorem member_beq_other : (Kind.member == Kind.other) = false := rfl
attribute [simp] other_beq_member member_beq_other

theorem uses_reaches (f : File) (h : f.uses = true) : f.reaches = true := by
  simp [File.reaches, h]

/-! ## Claims -/

/-- One ignore passes every configuration wherever any of them needs it, for any number of
constrained files and any choice of the ones each builds. -/
theorem one_passes_every (d : Decl) (c₁ c₂ : Config) (h : d.reported c₁ = true) :
    d.unused c₂ = false := by
  have hf := built_files (d := d) (c := c₂) (p := File.uses)
  have hr := built_mono (d := d) (c := c₂) uses_reaches
  revert h hf hr
  simp only [Decl.reported, Decl.unused, Decl.unusedBy, Decl.seenBy, Decl.keepsBy,
    readLeftOut_default]
  cases d.kind <;> cases d.namedFree <;> cases d.unnamedFree <;> cases d.files.any File.uses <;>
    cases d.built c₁ File.uses <;> cases d.built c₂ File.uses <;>
    cases d.built c₂ File.reaches <;> simp

/-- A declaration other than a member is judged alike by every configuration: a file it
leaves out writes `pkg.Name` or a carrier's, and the run reads that much. -/
theorem other_judged_alike (d : Decl) (c₁ c₂ : Config) (h : d.kind = .other) :
    d.reported c₁ = d.reported c₂ ∧ d.unused c₁ = d.unused c₂ := by
  have h₁ := built_files (d := d) (c := c₁) (p := File.uses)
  have h₂ := built_files (d := d) (c := c₂) (p := File.uses)
  revert h₁ h₂
  simp only [Decl.reported, Decl.unused, Decl.unusedBy, Decl.seenBy, Decl.keepsBy,
    readLeftOut_default, h]
  cases d.namedFree <;> cases d.unnamedFree <;> cases d.files.any File.uses <;>
    cases d.built c₁ File.uses <;> cases d.built c₂ File.uses <;> simp

/-- A name a file under no constraint writes is a use every configuration sees. Then none
needs the ignore, and each reports it. -/
theorem free_name_reported_everywhere (d : Decl) (c : Config) (h : d.namedFree = true) :
    d.unused c = true := by
  simp [Decl.unused, Decl.unusedBy, Decl.seenBy, Decl.keepsBy, h]

/-- Where no constrained file reaches the package, every configuration finds the same. -/
theorem unreached_judged_alike (d : Decl) (c₁ c₂ : Config)
    (h : ∀ f ∈ d.files, f.reaches = false) :
    d.reported c₁ = d.reported c₂ ∧ d.unused c₁ = d.unused c₂ := by
  have none : ∀ c (p : File → Bool), (∀ f, p f = true → f.reaches = true) → d.built c p = false :=
    fun c p hp => Bool.eq_false_iff.mpr fun hb => by
      obtain ⟨f, hm, hf⟩ := List.any_eq_true.mp (built_files hb)
      have := hp f hf
      rw [h f hm] at this
      exact Bool.false_ne_true this
  simp only [Decl.reported, Decl.unused, Decl.unusedBy, Decl.seenBy, Decl.keepsBy,
    none c₁ File.uses uses_reaches, none c₂ File.uses uses_reaches,
    none c₁ File.reaches (fun _ h => h), none c₂ File.reaches (fun _ h => h)]
  simp

/-- The run that builds no constrained file keeps nothing: it reports every ignore it does not
need. So a stale ignore is reported, by that run, wherever that run is a configuration. -/
theorem none_built_keeps_nothing (d : Decl) :
    d.unused (fun _ => false) = !d.reported (fun _ => false) := by
  simp [Decl.unused, Decl.unusedBy, Decl.reported, Decl.keepsBy, built_none]

/-! ## A limit, and the rejected rules -/

def member (files : List File) : Decl := ⟨.member, false, false, files⟩
def otherDecl (files : List File) : Decl := ⟨.other, false, false, files⟩
def nameFile : File := ⟨true, false, false, false⟩
def unnamedFile : File := ⟨false, true, false, false⟩
def awayFile : File := ⟨false, false, false, false⟩

/-- The limit #406 names. Two files under opposite constraints, such as gui and !gui, both use
a member. Every real configuration builds one of them, so none needs the ignore. But each
keeps it, as each sees the other file left out, and the run that builds neither is no
configuration. The tool does not solve constraints, so `none_built_keeps_nothing` is the
whole promise. -/
theorem opposite_constraints_keep_stale :
    let d := member [nameFile, nameFile]
    let gui : Config := (· == 0)
    let notGui : Config := (· == 1)
    d.reported gui = false ∧ d.unused gui = false ∧
      d.reported notGui = false ∧ d.unused notGui = false := by
  decide

/-- Each guard, dropped, breaks a claim. `built` builds the one constrained file, and `left`
leaves it out.
- With no keep, a member used only behind the constraint (#165) is called unused where the
  file is built, and reported where it is left out: `one_passes_every`.
- Without `exclusions.qualifies` or the carriers `carrierRoots` reads, a declaration other than
  a member used only behind the constraint is reported where the file is left out:
  `one_passes_every`.
- Keeping a declaration other than a member: `other_judged_alike`.
- Keeping beside a name a file under no constraint writes: `free_name_reported_everywhere`.
- Keeping where no constrained file reaches the package: `unreached_judged_alike`. -/
theorem each_guard_needed :
    let built : Config := fun _ => true
    let left : Config := fun _ => false
    (member [nameFile]).unusedBy { keep := false } built = true ∧ (member [nameFile]).reported left ∧
      (otherDecl [nameFile]).unused built = true ∧ (otherDecl [nameFile]).seenBy { qualifies := false } left = false ∧
      (otherDecl [unnamedFile]).unused built = true ∧ (otherDecl [unnamedFile]).seenBy { carriers := false } left = false ∧
      (otherDecl [nameFile]).unusedBy { implicit := false } built = false ∧ (otherDecl [nameFile]).unused left = true ∧
      (⟨.member, true, false, [nameFile]⟩ : Decl).unusedBy { everywhere := false } built = false ∧
      (⟨.member, false, true, [awayFile]⟩ : Decl).unusedBy { near := false } built = false ∧
      (⟨.member, false, true, [awayFile]⟩ : Decl).unused left = true := by
  decide

/-! ## The table the differential test reads -/

/-- What one constrained file does with the declaration: nothing, reach its package, name it,
use it without its name, or name it from an external test. The run reads a name and an
unnamed use alike, so the table holds one fact per file. -/
def File.all : List File :=
  [awayFile, ⟨false, false, false, true⟩, nameFile, unnamedFile, ⟨false, false, true, false⟩]

/-- Two constrained files, under the tags t1 and t2. Where a file under no constraint names
the declaration, every run calls the ignore unused (`free_name_reported_everywhere`), so only
the first file varies there: 2 · 2 · (25 + 5) = 120 rows. -/
def table : List Decl :=
  [Kind.member, .other].flatMap fun kind => [false, true].flatMap fun unnamedFree =>
  (File.all.flatMap fun f₁ => File.all.map fun f₂ => (⟨kind, false, unnamedFree, [f₁, f₂]⟩ : Decl)) ++
    File.all.map fun f₁ => ⟨kind, true, unnamedFree, [f₁, awayFile]⟩

/-- The four configurations of two files, as the bits each builds. -/
def configs : List (Bool × Bool) := [(false, false), (true, false), (false, true), (true, true)]

def config : Bool × Bool → Config
  | (b₁, b₂) => fun i => if i == 0 then b₁ else if i == 1 then b₂ else false

end Declscope.ShrinkIgnore
