/-!
# The rename reaches every file that writes the name

The model of the retired spec `rename_reach`. The Go code is the file checks of `safeToRename` in
`internal/rename.go` and `unseen` in `internal/subject.go`.

`RenameGuarded` asks where each site resolves. That presumes the fix edits every site. The fix
edits only the files the pass collected, and a file can sit outside them:

| Kind | What the pass knows of it | Check |
| --- | --- | --- |
| `rewritten` | type-checked and edited | `Pkg.Scope().Lookup` for a declaration of the new name; `linknamed` for a directive |
| `uncollected` (generated, or left out by `filter`) | type-checked, never edited | `usedOutside` for a reference; `Pkg.Scope().Lookup`; `linknamed` |
| `unseenTest` (an in-package test the test variant sees) | nothing | `unseenFiles.all`: every rename waits for the test variant |
| `buildExcluded` (a `_GOOS` suffix or a `//go:build` line) | the identifiers it spells, and its directives | `unseenFiles.names` for either name; `unseenFiles.linknamed` |
| `nonGo` (assembly, C, a header, a `.syso`) | nothing | `unseenFiles.nonGo`: every rename is withheld |

A file is left right by the rename when it writes the old name only where the fix edits it,
declares no new name, and holds no `//go:linkname` or `//export` directive naming the old
name, which the fix never edits since it is a comment.

The retired spec had one other file. Here a package has any number of files of any kinds.
`guard_sound` proves the rename leaves every file right. `rows_exact` proves the check of each
file the pass reads, type-checked or excluded, withholds exactly when the rename would break
that file, so the build-excluded check is no broader than needed. A test file and a non-Go
file are read for nothing, so they withhold every rename. Dropping any check breaks the
rename (the rejected rules).

An excluded file is read for spellings, not resolved, so its `writesOld` and `declaresNew`
are the spellings the scan finds, and a local spelled like either name withholds too.
`TestRenameReachAgreesWithLean` holds the Go code to the model.
-/

namespace Declscope.RenameReach

inductive Kind where
  | rewritten
  | uncollected
  | unseenTest
  | buildExcluded
  | nonGo
  deriving DecidableEq, Repr

structure File where
  kind : Kind
  /-- It writes the old name: refers to the declaration, or, for a file nothing type-checks,
  spells it. -/
  writesOld : Bool
  /-- It declares the new name, or, for a file nothing type-checks, spells it. -/
  declaresNew : Bool
  /-- It holds a //go:linkname or //export directive naming the old name. -/
  linksOld : Bool
  deriving DecidableEq, Repr

/-- The file is still right once the fix edits the files it collected. -/
def File.sound (f : File) : Bool :=
  (!f.writesOld || f.kind == .rewritten) && !f.declaresNew && !f.linksOld

/-- The guard's check of one file. -/
def File.row (f : File) : Bool :=
  match f.kind with
  | .rewritten => !f.declaresNew && !f.linksOld
  | .uncollected => !f.writesOld && !f.declaresNew && !f.linksOld
  | .unseenTest => false
  | .buildExcluded => !f.writesOld && !f.declaresNew && !f.linksOld
  | .nonGo => false

def guard (fs : List File) : Bool := fs.all (·.row)

/-! ## Claims -/

theorem row_sound (f : File) (h : f.row = true) : f.sound = true := by
  rcases f with ⟨k, w, d, l⟩
  cases k <;> cases w <;> cases d <;> cases l <;> simp_all [File.row, File.sound]

/-- The guard leaves every file of the package right, for any number of files of any kinds. -/
theorem guard_sound (fs : List File) (h : guard fs = true) : ∀ f ∈ fs, f.sound = true :=
  fun f hf => row_sound f (List.all_eq_true.mp h f hf)

/-- Each file the pass reads, type-checked or excluded from the build, withholds the rename
exactly when the rename would break it. -/
theorem rows_exact (f : File) (h : f.kind ≠ .unseenTest ∧ f.kind ≠ .nonGo) :
    f.row = f.sound := by
  rcases f with ⟨k, w, d, l⟩
  cases k <;> cases w <;> cases d <;> cases l <;> simp_all [File.row, File.sound]

/-! ## Rejected rules -/

/-- `guard` with the check of one kind of file replaced. -/
def guardWith (k : Kind) (row : File → Bool) (fs : List File) : Bool :=
  fs.all fun f => if f.kind == k then row f else f.row

/-- Each check, dropped, offers a rename that breaks a file:
- a generated file that refers to the declaration (`usedOutside`) keeps the old name;
- a file of the pass that declares the new name (`Pkg.Scope().Lookup`) declares it twice;
- a directive in a file of the pass naming the old name (`linknamed`) names nothing;
- an unseen test file (`unseenFiles.all`) and a non-Go file (`unseenFiles.nonGo`) may write
  the old name, and nothing reads them;
- an excluded file that spells the old name or the new one (`unseenFiles.names`), or that
  holds a directive naming the old name (`unseenFiles.linknamed`). -/
theorem each_check_needed :
    let decl : File := ⟨.rewritten, true, false, false⟩
    let breaks (k : Kind) (row : File → Bool) (f : File) : Bool :=
      guardWith k row [decl, f] && !f.sound
    breaks .uncollected (fun f => !f.declaresNew && !f.linksOld) ⟨.uncollected, true, false, false⟩ ∧
      breaks .uncollected (fun f => !f.writesOld && !f.linksOld) ⟨.uncollected, false, true, false⟩ ∧
      breaks .rewritten (fun f => !f.declaresNew) ⟨.rewritten, true, false, true⟩ ∧
      breaks .unseenTest (fun _ => true) ⟨.unseenTest, true, false, false⟩ ∧
      breaks .nonGo (fun _ => true) ⟨.nonGo, true, false, false⟩ ∧
      breaks .buildExcluded (fun f => !f.declaresNew && !f.linksOld)
        ⟨.buildExcluded, true, false, false⟩ ∧
      breaks .buildExcluded (fun f => !f.writesOld && !f.linksOld)
        ⟨.buildExcluded, false, true, false⟩ ∧
      breaks .buildExcluded (fun f => !f.writesOld && !f.declaresNew)
        ⟨.buildExcluded, false, false, true⟩ := by
  decide

/-- Withholding every rename beside an excluded file, as for an unseen test file, would
withhold one that breaks nothing: every package with a `_GOOS` suffix would get no rename. -/
theorem wholesale_excluded_rule_rejected :
    let fs : List File := [⟨.rewritten, true, false, false⟩, ⟨.buildExcluded, false, false, false⟩]
    guard fs ∧ (fs.all (·.sound)) ∧ !guardWith .buildExcluded (fun _ => false) fs := by
  decide

/-! ## The table the differential test reads -/

def Kind.all : List Kind := [.rewritten, .uncollected, .unseenTest, .buildExcluded, .nonGo]

/-- The declaration's file, which refers to it and may hold a directive naming it, and one
other file of each kind with each mix of the three facts. -/
def table : List (List File) :=
  [false, true].flatMap fun l => Kind.all.flatMap fun k =>
  [false, true].flatMap fun w => [false, true].flatMap fun d => [false, true].map fun l' =>
  [⟨.rewritten, true, false, l⟩, ⟨k, w, d, l'⟩]

end Declscope.RenameReach
