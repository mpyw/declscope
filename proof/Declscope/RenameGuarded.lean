/-!
# The rename keeps every name resolving where it did

The model of the retired spec `rename_guarded`. The Go code is the scope checks of `safeToRename` in
`internal/rename.go`.

Go resolves a name from the innermost scope out: the locals around the site, the imports of
its file, the package, then the predeclared names. A rename changes one package-level name,
so it can move a reference in two ways. A reference to the declaration can land on something
that binds the new name nearer to it. And a site that already wrote the new name can land on
the renamed declaration. The guard checks:

| Check | Go | Scopes it reads |
| --- | --- | --- |
| The new name is no package-level name, nor the old one | `Pkg.Scope().Lookup`, and `renameFix`'s own check | package |
| The new name is not predeclared | `types.Universe.Lookup` | predeclared |
| No file imports the new name | `renameBoundByImport` | every file's imports |
| The new name resolves to nothing at each ident of the declaration | `LookupParent` at each of `c.idents` | all four, from that site |

The retired spec had one reference and one other site. Here a package has any number of files and
sites. `guard_sound` proves the rename keeps every site resolving where it did, and declares
the new name once. `declaration_site_covers` is what the Go code relies on beside it: the
declaration's own ident is one of `c.idents`, so the lookup there already covers the package
and the predeclared names. The first two checks only repeat it. Dropping any scope from every
check breaks the rename (the rejected rules).

Out of scope: a method's name and an embedded field's are selected through types
(`RenameSelections`), and files the fix does not edit are `RenameReach`.
`TestRenameGuardedAgreesWithLean` holds the Go code to the model.
-/

namespace Declscope.RenameGuarded

variable {α : Type} [DecidableEq α]

/-- What the package binds, apart from the declaration being renamed. -/
structure Pkg (α : Type) where
  /-- The other package-level declarations. -/
  decls : List α
  /-- What each file's imports bind, by file. -/
  imports : List (List α)
  /-- The predeclared names. -/
  predeclared : List α
  deriving Repr

/-- A place in the source that writes a name. -/
structure Site (α : Type) where
  file : Nat
  /-- The names the locals, parameters, results and type parameters around it bind. -/
  locals : List α
  writes : α
  deriving DecidableEq, Repr

/-- What a name resolves to. A local or an import is told apart by its name, since the sites
compared are one site before and after the rename. -/
inductive Obj (α : Type) where
  | «local» (n : α)
  | «import» (n : α)
  /-- The declaration being renamed. -/
  | target
  | decl (n : α)
  | builtin (n : α)
  | none
  deriving DecidableEq, Repr

/-- Go's resolution at a site, when the declaration is called `name`. -/
def resolve (P : Pkg α) (name : α) (s : Site α) (n : α) : Obj α :=
  if n ∈ s.locals then .local n
  else if n ∈ P.imports[s.file]?.getD [] then .import n
  else if n = name then .target
  else if n ∈ P.decls then .decl n
  else if n ∈ P.predeclared then .builtin n
  else .none

/-- The site refers to the declaration: it is one of `c.idents`. -/
def refers (P : Pkg α) (old : α) (s : Site α) : Bool := resolve P old s s.writes == .target

/-- The fix rewrites every site that refers to the declaration. -/
def edit (P : Pkg α) (old new : α) (s : Site α) : Site α :=
  if refers P old s then { s with writes := new } else s

/-- The package compiles with the declaration called `name`: every site resolves, and the
name is bound once in the package and file blocks. -/
def compiles (P : Pkg α) (name : α) (sites : List (Site α)) : Bool :=
  sites.all (fun s => resolve P name s s.writes != .none) &&
    !P.decls.contains name && !P.imports.any (·.contains name)

/-- The rename is sound: every site resolves after it where it did before, and the new name
is bound once. -/
def sound (P : Pkg α) (old new : α) (sites : List (Site α)) : Bool :=
  sites.all (fun s => resolve P new (edit P old new s) (edit P old new s).writes ==
    resolve P old s s.writes) &&
    !P.decls.contains new && !P.imports.any (·.contains new)

/-- Which scopes the guard reads. The guard reads all four. -/
structure Rows where
  locals : Bool
  imports : Bool
  decls : Bool
  predeclared : Bool
  deriving DecidableEq, Repr

def Rows.all : Rows := ⟨true, true, true, true⟩

/-- `LookupParent(new)` at a site finds nothing, in the scopes the rows read. -/
def lookupFree (r : Rows) (P : Pkg α) (old new : α) (s : Site α) : Bool :=
  !(r.locals && s.locals.contains new) &&
    !(r.imports && (P.imports[s.file]?.getD []).contains new) && new != old &&
    !(r.decls && P.decls.contains new) && !(r.predeclared && P.predeclared.contains new)

/-- The guard, reading the scopes the rows name. -/
def guardBy (r : Rows) (P : Pkg α) (old new : α) (sites : List (Site α)) : Bool :=
  new != old && !(r.decls && P.decls.contains new) &&
    !(r.predeclared && P.predeclared.contains new) &&
    !(r.imports && P.imports.any (·.contains new)) &&
    sites.all fun s => !refers P old s || lookupFree r P old new s

/-- The guard as implemented. -/
def guard (P : Pkg α) (old new : α) (sites : List (Site α)) : Bool :=
  guardBy .all P old new sites

/-! ## Claims -/

/-- Under the guard, a site that does not refer to the declaration resolves after the rename
where it did. A site that wrote the new name resolved to something nearer, since the new name
is bound nowhere else. -/
theorem other_site_kept (P : Pkg α) (old new : α) (s : Site α)
    (hr : resolve P old s s.writes ≠ .target) (hc : resolve P old s s.writes ≠ .none)
    (hd : new ∉ P.decls) (hp : new ∉ P.predeclared) :
    resolve P new s s.writes = resolve P old s s.writes := by
  unfold resolve at *
  by_cases h1 : s.writes ∈ s.locals
  · rw [ite_eq_left h1, ite_eq_left h1]
  rw [ite_eq_right h1] at hr hc ⊢
  rw [ite_eq_right h1]
  by_cases h2 : s.writes ∈ P.imports[s.file]?.getD []
  · rw [ite_eq_left h2, ite_eq_left h2]
  rw [ite_eq_right h2] at hr hc ⊢
  rw [ite_eq_right h2]
  have ho : s.writes ≠ old := by intro e; rw [ite_eq_left e] at hr; exact hr rfl
  rw [ite_eq_right ho] at hc ⊢
  by_cases hn : s.writes = new
  · rw [hn, ite_eq_right hd, ite_eq_right hp] at hc
    exact absurd rfl hc
  · rw [ite_eq_right hn]

theorem refers_iff (P : Pkg α) (old : α) (s : Site α) :
    refers P old s = true ↔
      s.writes = old ∧ old ∉ s.locals ∧ old ∉ P.imports[s.file]?.getD [] := by
  unfold refers resolve
  constructor
  · intro h
    by_cases h1 : s.writes ∈ s.locals <;> by_cases h2 : s.writes ∈ P.imports[s.file]?.getD [] <;>
      by_cases h3 : s.writes = old <;> by_cases h4 : s.writes ∈ P.decls <;>
      by_cases h5 : s.writes ∈ P.predeclared <;> simp_all
  · rintro ⟨hw, h1, h2⟩
    rw [hw]
    simp [h1, h2]

/-- The guard makes the rename sound, for any number of files and sites: each reference to the
declaration still reaches it, every other site resolves where it did, and the new name is bound
once. -/
theorem guard_sound (P : Pkg α) (old new : α) (sites : List (Site α))
    (hc : compiles P old sites = true) (hg : guard P old new sites = true) :
    sound P old new sites = true ∧ compiles P new (sites.map (edit P old new)) = true := by
  simp [guard, guardBy, Rows.all, lookupFree] at hg
  obtain ⟨⟨⟨⟨-, hd⟩, hp⟩, hi⟩, hs⟩ := hg
  simp [compiles] at hc
  obtain ⟨⟨hres, -⟩, -⟩ := hc
  have keep : ∀ s ∈ sites, resolve P new (edit P old new s) (edit P old new s).writes =
      resolve P old s s.writes := by
    intro s hm
    unfold edit
    cases hrf : refers P old s
    · simp only [Bool.false_eq_true, ite_false]
      refine other_site_kept P old new s (fun ht => ?_) (hres s hm) hd hp
      simp [refers, ht] at hrf
    · simp only [ite_true]
      obtain ⟨hw, hl, hi'⟩ := (refers_iff P old s).mp hrf
      rcases hs s hm with h | h
      · simp [hrf] at h
      · obtain ⟨⟨⟨⟨hnl, hni⟩, -⟩, -⟩, -⟩ := h
        rw [hw]
        simp [resolve, hnl, hni, hl, hi']
  refine ⟨?_, ?_⟩
  · simp only [sound]
    simp [hd]
    exact ⟨keep, hi⟩
  · simp [compiles]
    refine ⟨⟨fun s hm => ?_, hd⟩, hi⟩
    rw [keep s hm]
    exact hres s hm

/-- The guard without `Pkg.Scope().Lookup` and `types.Universe.Lookup`: the name differs from
the old one, no file imports it, and the lookup at each ident finds nothing. -/
def guardLookupOnly (P : Pkg α) (old new : α) (sites : List (Site α)) : Bool :=
  new != old && !P.imports.any (·.contains new) &&
    sites.all fun s => !refers P old s || lookupFree .all P old new s

/-- The declaration's own ident is a site that refers to it, in file scope. The lookup there
already finds a package-level or predeclared new name, so the guard without its first two
checks is the guard. -/
theorem declaration_site_covers (P : Pkg α) (old new : α) (sites : List (Site α)) (f : Nat)
    (hc : compiles P old sites = true) (hm : ⟨f, [], old⟩ ∈ sites) :
    guardLookupOnly P old new sites = guard P old new sites := by
  simp [compiles] at hc
  have hni : old ∉ P.imports[f]?.getD [] := by
    cases e : P.imports[f]? with
    | none => simp
    | some l => simpa using hc.2 l (List.mem_of_getElem? e)
  have hrf : refers P old ⟨f, [], old⟩ = true := (refers_iff P old _).mpr ⟨rfl, by simp, hni⟩
  rw [Bool.eq_iff_iff]
  simp [guardLookupOnly, guard, guardBy, Rows.all, lookupFree]
  intro hs _
  have hd := hs _ hm
  simp [hrf] at hd
  exact ⟨fun hno => ⟨⟨hno, hd.1.2⟩, hd.2⟩, fun h => h.1.1⟩

/-! ## Rejected rules -/

/-- Three names: the declaration's, the one it is renamed to, and one more. -/
inductive Name where
  | old
  | new
  | other
  deriving DecidableEq, Repr

open Name

/-- A local of the new name around a reference. Without the locals, the guard offers the
rename, and the reference lands on the local: `return count + fooCount` with a parameter
`fooCount` becomes `fooCount + fooCount`, which compiles. -/
theorem local_row_rejected :
    let P : Pkg Name := ⟨[], [[], []], []⟩
    let sites := [⟨0, [], old⟩, ⟨1, [new], old⟩, ⟨1, [new], new⟩]
    compiles P old sites ∧ guard P old new sites = false ∧
      guardBy ⟨false, true, true, true⟩ P old new sites ∧ sound P old new sites = false := by
  decide

/-- A file that imports the new name and writes nothing of the declaration. No lookup at a
reference passes through it, so only `renameBoundByImport` sees it. Without it, the new name
is declared in the package block and the file block. -/
theorem import_row_rejected :
    let P : Pkg Name := ⟨[], [[], [new]], []⟩
    let sites := [⟨0, [], old⟩, ⟨1, [], new⟩]
    compiles P old sites ∧ guard P old new sites = false ∧
      guardBy ⟨true, false, true, true⟩ P old new sites ∧ sound P old new sites = false := by
  decide

/-- Another declaration of the new name. Without the package's names, it would be declared
twice. -/
theorem decls_row_rejected :
    let P : Pkg Name := ⟨[new], [[]], []⟩
    let sites := [⟨0, [], old⟩]
    compiles P old sites ∧ guard P old new sites = false ∧
      guardBy ⟨true, true, false, true⟩ P old new sites ∧ sound P old new sites = false := by
  decide

/-- A predeclared new name and a site that uses it. A package-level name may shadow a
predeclared one, so the reference still resolves. Without the predeclared names, the other
site lands on the declaration: `var len = 3` compiles and breaks `len(s)`. -/
theorem predeclared_row_rejected :
    let P : Pkg Name := ⟨[], [[], []], [new]⟩
    let sites := [⟨0, [], old⟩, ⟨1, [], new⟩]
    compiles P old sites ∧ guard P old new sites = false ∧
      guardBy ⟨true, true, true, false⟩ P old new sites ∧ sound P old new sites = false := by
  decide

/-! ## The table the differential test reads -/

/-- A reference to the declaration, other than its own ident: its file and its locals. -/
abbrev Ref := Option (Nat × List Name)

def subsets : List Name → List (List Name)
  | [] => [[]]
  | n :: ns => (subsets ns).flatMap fun s => [s, n :: s]

/-- One package. The declaration is in file 0. The new name is predeclared or not. -/
structure Row where
  newPredeclared : Bool
  decls : List Name
  imports : List (List Name)
  ref : Ref
  deriving DecidableEq, Repr

def Row.pkg (r : Row) : Pkg Name :=
  ⟨r.decls, r.imports, if r.newPredeclared then [new] else []⟩

/-- The sites the guard reads: the declaration's ident and the reference. -/
def Row.sites (r : Row) : List (Site Name) :=
  [⟨0, [], old⟩] ++ (r.ref.map fun (f, ls) => ⟨f, ls, old⟩).toList

/-- Go rejects a name bound in the package block and a file block. -/
def Row.valid (r : Row) : Bool :=
  r.imports.all fun f => f.all fun n => n != old && !r.decls.contains n

def Row.verdict (r : Row) : Bool := guard r.pkg old new r.sites

/-- Two files, each importing a subset of `new` and `other`, a subset of them declared, and a
reference in either file under a subset of the three names as locals, or none. -/
def Row.all : List Row :=
  let two := subsets [new, other]
  ([false, true].flatMap fun p => two.flatMap fun d => two.flatMap fun i0 =>
    two.flatMap fun i1 =>
      ([none] ++ [0, 1].flatMap fun f => (subsets [old, new, other]).map fun ls => some (f, ls)).map
        fun ref => { newPredeclared := p, decls := d, imports := [i0, i1], ref })
    |>.filter (·.valid)

end Declscope.RenameGuarded
