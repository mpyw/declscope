/-!
# `filter.only` and `filter.omit`, down the chain of config files

A port of how `File.Apply` in `internal/config/config.go` collects the filter of each file
of the chain, and of `Options.Skips`, `Options.CancelledAbove` and `Options.NearestOnly` in
`internal/options.go`. It replaces the retired specs `filter` and `filter_chain`.

Each file of the chain that states an `only` adds one group of patterns, and every file's
`omit` patterns join one list. A path is skipped when some group has no pattern it matches,
or when any omit pattern matches it. A file that states no `only` adds no group, so an
empty `only` places no restriction rather than matching nothing.

The model reads one path. A `Level` is one config file's two lists, reduced to whether the
path matches each pattern. Whether a pattern matches a path is `filterMatches` in
`internal/filter.go`, including anchoring each pattern to the directory of the file that
states it. The model takes it as given, and `TestFilterAgreesWithLean` writes the patterns
as real paths for it to match.

Dropped from the retired spec `filter`: "the order of the two lists is not observable". `Skips` asks two
questions of one path and skips the path if either says so, so no list reads what the
other left, and the order of the two questions cannot change the answer.

The filter report in `internal/collect.go` warns when a package reads no file and some file
is `CancelledAbove`. It names the file of `NearestOnly`. Which files a package considers is
the analyzer's own subject. This model is the per-file blame.
-/

namespace Declscope.Filter

/-- One config file's filter, read against one path: for each pattern of `only` and of
`omit`, whether the path matches it. -/
structure Level where
  only : List Bool
  omits : List Bool
  deriving DecidableEq, Repr

/-- A list matches a path when any of its patterns does: `filterMatches`. -/
def anyMatch (ms : List Bool) : Bool := ms.any id

/-- What the chain has collected: one only group per file that states an `only`,
outermost first, and every omit pattern. -/
structure Options where
  only : List (List Bool)
  omits : List Bool
  deriving DecidableEq, Repr

/-- How `File.Apply` adds one file's filter. -/
def Options.apply (o : Options) (l : Level) : Options :=
  { only := if l.only.isEmpty then o.only else o.only ++ [l.only],
    omits := o.omits ++ l.omits }

def resolveWith (step : Options → Level → Options) (chain : List Level) : Options :=
  chain.foldl step ⟨[], []⟩

/-- The options after every file of the chain, outermost first. -/
def resolve (chain : List Level) : Options := resolveWith Options.apply chain

/-- `Options.Skips`. -/
def Options.skips (o : Options) : Bool :=
  o.only.any (fun g => !anyMatch g) || anyMatch o.omits

/-- `Options.CancelledAbove`: the nearest only group admits the path, no omit removes it,
and the path is skipped anyway. -/
def Options.cancelledAbove (o : Options) : Bool :=
  match o.only.getLast? with
  | none => false
  | some g => anyMatch g && !anyMatch o.omits && o.skips

def Level.statesOnly (l : Level) : Bool := !l.only.isEmpty

/-- One file's verdict on the path, as if no other file existed. -/
def Level.keeps (l : Level) : Bool := (!l.statesOnly || anyMatch l.only) && !anyMatch l.omits

private theorem resolve_only (c : List Level) (o : Options) :
    (c.foldl Options.apply o).only = o.only ++ (c.filter Level.statesOnly).map (·.only) := by
  induction c generalizing o with
  | nil => simp
  | cons l rest ih =>
    rw [List.foldl_cons, ih]
    cases h : l.only.isEmpty <;>
      simp [Options.apply, Level.statesOnly, h]

private theorem resolve_omit (c : List Level) (o : Options) :
    (c.foldl Options.apply o).omits = o.omits ++ c.flatMap (·.omits) := by
  induction c generalizing o with
  | nil => simp
  | cons l rest ih =>
    rw [List.foldl_cons, ih]
    simp [Options.apply]

private theorem anyMatch_flatMap (c : List Level) :
    anyMatch (c.flatMap (·.omits)) = c.any fun l => anyMatch l.omits := by
  induction c with
  | nil => rfl
  | cons l rest ih =>
    simp only [List.flatMap_cons, List.any_cons, anyMatch, List.any_append] at ih ⊢
    rw [ih]

private theorem skips_resolve (c : List Level) :
    (resolve c).skips =
      ((c.filter Level.statesOnly).any (fun l => !anyMatch l.only) ||
        c.any fun l => anyMatch l.omits) := by
  simp only [Options.skips, resolve, resolveWith, resolve_only, resolve_omit,
    List.nil_append, anyMatch_flatMap, List.any_map]
  rfl

/-- `only` intersects and `omit` unions down the chain: the chain keeps a path exactly
when every file of it, alone, would keep it. So a nested file can narrow what is read and
never widen it, a file that states neither list changes nothing, and the order of the files
does not matter. -/
theorem chain_is_each_level (c : List Level) : (resolve c).skips = !c.all Level.keeps := by
  rw [skips_resolve]
  induction c with
  | nil => rfl
  | cons l rest ih =>
    rw [List.filter_cons]
    cases hs : l.statesOnly <;>
      cases ho : anyMatch l.omits <;> cases hm : anyMatch l.only <;>
      simp_all [Level.keeps]

/-- One more omit pattern never admits a path. -/
theorem another_omit_never_admits (l : Level) (p : Bool) :
    ({ l with omits := p :: l.omits } : Level).keeps = true → l.keeps = true := by
  cases p <;> simp_all [Level.keeps, Level.statesOnly, anyMatch]

/-- One more only pattern never rejects a path, once the file states an `only`. A file
that states none keeps every path, and its first pattern can reject one. -/
theorem another_only_never_rejects (l : Level) (p : Bool) (h : l.only ≠ []) :
    l.keeps = true → ({ l with only := p :: l.only } : Level).keeps = true := by
  cases p <;> simp_all [Level.keeps, Level.statesOnly, anyMatch]

/-- The filter report blames an only above, and only where one is the cause. A path is
`CancelledAbove` exactly when the nearest file that states an `only` admits it, no file's
`omit` matches it, and some file above that states an `only` rejects it. A path an omit
removes is never blamed on an only. -/
theorem cancelled_blames_an_only_above (c : List Level) :
    (resolve c).cancelledAbove = true ↔
      ∃ above nearest, c.filter Level.statesOnly = above ++ [nearest] ∧
        anyMatch nearest.only = true ∧ (c.any fun l => anyMatch l.omits) = false ∧
        (above.any fun l => !anyMatch l.only) = true := by
  have hsk := skips_resolve c
  simp only [Options.cancelledAbove, resolve, resolveWith] at hsk ⊢
  rw [resolve_only, resolve_omit]
  simp only [List.nil_append, anyMatch_flatMap]
  rw [hsk]
  rcases List.eq_nil_or_concat (c.filter Level.statesOnly) with h | ⟨above, nearest, h⟩
  · simp [h]
  · rw [List.concat_eq_append] at h
    rw [h]
    constructor
    · intro hc
      refine ⟨above, nearest, rfl, ?_⟩
      cases hn : anyMatch nearest.only <;> cases ho : c.any (fun l => anyMatch l.omits) <;>
        simp_all
    · rintro ⟨a, n, he, hn, ho, ha⟩
      obtain ⟨rfl, hn1⟩ := List.append_inj' he rfl
      cases hn1
      simp_all

/-! ## Rejected rules -/

/-- An empty `only` read as matching nothing: every file adds a group. -/
def Options.applyEveryOnly (o : Options) (l : Level) : Options :=
  { only := o.only ++ [l.only], omits := o.omits ++ l.omits }

def statesNothing : Level := ⟨[], []⟩

/-- Under that rule, a config file that states only an omit, or nothing at all, reads no
path, while alone it keeps every path that no omit matches. -/
theorem empty_only_rule_rejected :
    (resolveWith Options.applyEveryOnly [statesNothing]).skips = true ∧
      statesNothing.keeps = true := by decide

/-- A nearer `only` that replaced the one above, as a value key does. -/
def Options.applyReplacing (o : Options) (l : Level) : Options :=
  { only := if l.only.isEmpty then o.only else [l.only], omits := o.omits ++ l.omits }

/-- The root's `only` does not match the path, and a nested file's does. -/
def rootDrops : Level := ⟨[false], []⟩
def nestedAdmits : Level := ⟨[true], []⟩

/-- Under that rule, a nested file widens what the root allowed. -/
theorem replacing_only_rule_rejected :
    (resolveWith Options.applyReplacing [rootDrops, nestedAdmits]).skips = false ∧
      rootDrops.keeps = false := by decide

/-! ## The table the differential test reads -/

/-- Every list of up to `n` patterns, by whether the path matches each. -/
def patternLists : Nat → List (List Bool)
  | 0 => [[]]
  | n + 1 => [[]] ++ [false, true].flatMap fun b => (patternLists n).map (b :: ·)

def levelsUpTo (n : Nat) : List Level :=
  (patternLists n).flatMap fun only => (patternLists n).map fun omits => { only, omits }

/-- Chains of up to two files with up to two patterns per list (1 + 49 + 2401), and chains
of three files with up to one (729): 3180 in all. Three files tell the nearest file from
the nearest file that states an `only`. Two patterns tell "any" from "the first" and
"every". -/
def table : List (List Level) :=
  [[]] ++ (levelsUpTo 2).map ([·]) ++
    (levelsUpTo 2).flatMap (fun a => (levelsUpTo 2).map fun b => [a, b]) ++
    (levelsUpTo 1).flatMap fun a => (levelsUpTo 1).flatMap fun b =>
      (levelsUpTo 1).map fun c => [a, b, c]

/-- The index in the chain of the nearest file that states an `only`, which
`Options.NearestOnly` names. -/
def nearestOnly (c : List Level) : Option Nat :=
  (c.zipIdx.filter fun (l, _) => l.statesOnly).getLast?.map (·.2)

end Declscope.Filter
