import Declscope.Scope

/-!
# The unused rule on an ignore directive

The model of the retired spec `unused_ignore`. The Go code is `reportUnusedIgnores` and
`silencedByFileIgnore` in `internal/ignore.go`.

An ignore is unused when it silenced nothing. The report that says so is itself a report of
the unused rule, so another ignore that covers that rule can answer it, and has then done a
job:

| Level | Answers another ignore's report |
| --- | --- |
| declaration | an ignore of the same comment group that names `unused`. A bare //declscope:ignore does not |
| file | a file-level ignore that covers `unused`, named or bare, for any ignore of its file |

No ignore answers its own report. The answers are settled over the ignores that silenced
nothing before any of them counts, so the order of the ignores does not matter.

An ignore is judged with what is around it (`Around`). The verdict reads `rules.unused` only
through whether it reports: loose and strict agree by the type of `reported`.

Out of scope, as in the spec: an ignore that names a module-wide rule, or that may answer one,
which `declscope shrink` judges; and an ignore that may silence a crossing in a file the
pass cannot read. `TestUnusedIgnoreAgreesWithLean` holds the Go code to the model.
-/

namespace Declscope.UnusedIgnore

/-- What an ignore's rule list says of the unused rule. -/
inductive Names where
  /-- It names only other rules. -/
  | otherRules
  | unused
  /-- A bare //declscope:ignore, which covers every rule. -/
  | bare
  deriving DecidableEq, Repr, Inhabited

def Names.covers : Names → Bool
  | .otherRules => false
  | _ => true

structure Ignore where
  names : Names
  /-- It silenced a finding that is not an unused-ignore report. -/
  silenced : Bool
  deriving DecidableEq, Repr, Inhabited

inductive Level where
  | decl
  | file
  deriving DecidableEq, Repr

/-- The other ignores an ignore is judged with: those of its comment group, the file-level
ignores of its file, and every ignore of its file. Each list leaves the judged ignore out. -/
structure Around where
  siblings : List Ignore
  fileLevel : List Ignore
  others : List Ignore
  deriving DecidableEq, Repr

/-- The ignore answers another's report: one that silenced nothing. -/
def answers (l : Level) (i : Ignore) (a : Around) : Bool :=
  match l with
  | .decl => i.names == .unused && a.siblings.any (!·.silenced)
  | .file => i.names.covers && a.others.any (!·.silenced)

/-- Another ignore answers this one's report. -/
def answered (l : Level) (a : Around) : Bool :=
  (l == .decl && a.siblings.any (·.names == .unused)) || a.fileLevel.any (·.names.covers)

/-- The unused report on the ignore surfaces. `on` is whether `rules.unused` reports. -/
def reported (on : Bool) (l : Level) (i : Ignore) (a : Around) : Bool :=
  on && !i.silenced && !answers l i a && !answered l a

/-! ## Claims -/

/-- An ignore with no other ignore around that covers the unused rule or silenced nothing is
reported exactly when it silenced nothing, whatever it names, `unused` or every rule. -/
theorem never_exempts_itself (on : Bool) (l : Level) (i : Ignore) (a : Around)
    (hs : ∀ j ∈ a.siblings, j ∈ a.others) (hf : ∀ j ∈ a.fileLevel, j ∈ a.others)
    (h : ∀ j ∈ a.others, j.silenced = true ∧ j.names = .otherRules) :
    reported on l i a = (on && !i.silenced) := by
  have hans : answers l i a = false := by
    cases l <;> simp only [answers, Bool.and_eq_false_iff, List.any_eq_false] <;> right <;>
      intro j hj <;> simp [(h j (by first | exact hs j hj | exact hj)).1]
  have hed : answered l a = false := by
    simp only [answered, Bool.or_eq_false_iff, Bool.and_eq_false_iff, List.any_eq_false]
    refine ⟨Or.inr fun j hj => ?_, fun j hj => ?_⟩
    · simp [(h j (hs j hj)).2]
    · simp [(h j (hf j hj)).2, Names.covers]
  simp [reported, hans, hed]

/-- One more ignore never makes another one reported: it can only answer it, or be answered
by it. So writing //declscope:ignore unused beside a report never adds one. -/
theorem another_ignore_never_reports_one (on : Bool) (l : Level) (i : Ignore) (a a' : Around)
    (hs : ∀ j ∈ a.siblings, j ∈ a'.siblings) (hf : ∀ j ∈ a.fileLevel, j ∈ a'.fileLevel)
    (ho : ∀ j ∈ a.others, j ∈ a'.others) (h : reported on l i a' = true) :
    reported on l i a = true := by
  have mono : ∀ (p : Ignore → Bool) (xs ys : List Ignore), (∀ j ∈ xs, j ∈ ys) →
      ys.any p = false → xs.any p = false := by
    intro p xs ys hxy hy
    exact List.any_eq_false.mpr fun j hj => List.any_eq_false.mp hy j (hxy j hj)
  simp only [reported, answers, answered, Bool.and_eq_true, Bool.not_eq_true'] at h ⊢
  obtain ⟨⟨⟨hon, hsil⟩, hans⟩, hed⟩ := h
  refine ⟨⟨⟨hon, hsil⟩, ?_⟩, ?_⟩
  · cases l <;> simp only [Bool.and_eq_false_iff] at hans ⊢
    · rcases hans with h' | h'
      · exact Or.inl h'
      · exact Or.inr (mono _ _ _ hs h')
    · rcases hans with h' | h'
      · exact Or.inl h'
      · exact Or.inr (mono _ _ _ ho h')
  · simp only [Bool.or_eq_false_iff, Bool.and_eq_false_iff] at hed ⊢
    refine ⟨?_, mono _ _ _ hf hed.2⟩
    rcases hed.1 with h' | h'
    · exact Or.inl h'
    · exact Or.inr (mono _ _ _ hs h')

/-! ## Rejected rules -/

/-- An ignore naming unused, alone on a declaration, silencing nothing. -/
def loneUnused : Ignore := ⟨.unused, false⟩

/-- If an ignore could answer its own report, the one ignore the report exists to catch
would never be called unused. -/
theorem self_answer_rule_rejected :
    reported true .decl loneUnused ⟨[], [], []⟩ = true ∧
      reported true .decl loneUnused ⟨[loneUnused], [], [loneUnused]⟩ = false := by
  decide

/-- The rule where a bare ignore answers at the declaration level too. -/
def reportedIfBareAnswers (i : Ignore) (a : Around) : Bool :=
  !i.silenced && !(i.names.covers && a.siblings.any (!·.silenced)) &&
    !a.siblings.any (·.names.covers)

def bare : Ignore := ⟨.bare, false⟩
def leftover : Ignore := ⟨.otherRules, false⟩

/-- A bare ignore and a leftover ignore of another rule on one declaration, both silencing
nothing, are both reported. If a bare ignore answered there, they would exempt each other:
the bare one by answering, the other by being answered. -/
theorem bare_answer_rule_rejected :
    reported true .decl bare ⟨[leftover], [], [leftover]⟩ = true ∧
      reported true .decl leftover ⟨[bare], [], [bare]⟩ = true ∧
      reportedIfBareAnswers bare ⟨[leftover], [], []⟩ = false ∧
      reportedIfBareAnswers leftover ⟨[bare], [], []⟩ = false := by
  decide

/-- One comment group judged one ignore at a time, in order. An ignore that answers is
marked used at once, so a later ignore it would have reported is skipped. Returns which
ignores are reported. -/
def sequential (g : List Ignore) : List Bool :=
  let idx := List.range g.length
  let step := fun (st : List Bool × List Bool) (i : Nat) =>
    if st.1.getD i true then st
    else
      let answerers := idx.filter fun j => j != i && (g.getD j default).names == .unused
      if answerers.isEmpty then (st.1, st.2.set i true)
      else (answerers.foldl (fun u j => u.set j true) st.1, st.2)
  (idx.foldl step (g.map (·.silenced), g.map fun _ => false)).2

/-- Judged one at a time, two ignores that silenced nothing get different verdicts in the
two orders: the one naming unused is reported only when it comes first. Settled first,
neither is. -/
theorem sequential_rule_rejected :
    sequential [⟨.otherRules, false⟩, ⟨.unused, false⟩] = [false, false] ∧
      sequential [⟨.unused, false⟩, ⟨.otherRules, false⟩] = [true, false] ∧
      reported true .decl ⟨.unused, false⟩ ⟨[leftover], [], [leftover]⟩ = false ∧
      reported true .decl leftover ⟨[⟨.unused, false⟩], [], [⟨.unused, false⟩]⟩ = false := by
  decide

/-! ## The table the differential test reads -/

/-- A file's ignores: its file-level ones, and those of each comment group on a
declaration. -/
structure File where
  fileLevel : List Ignore
  groups : List (List Ignore)
  deriving DecidableEq, Repr

def File.fileVerdicts (F : File) : List Bool :=
  (List.range F.fileLevel.length).map fun k =>
    let rest := F.fileLevel.eraseIdx k
    reported true .file (F.fileLevel.getD k default) ⟨[], rest, rest ++ F.groups.flatten⟩

def File.groupVerdicts (F : File) : List (List Bool) :=
  (List.range F.groups.length).map fun g =>
    let group := F.groups.getD g []
    let otherGroups := (F.groups.eraseIdx g).flatten
    (List.range group.length).map fun k =>
      let rest := group.eraseIdx k
      reported true .decl (group.getD k default)
        ⟨rest, F.fileLevel, F.fileLevel ++ rest ++ otherGroups⟩

def Ignore.all : List Ignore :=
  [Names.otherRules, .unused, .bare].flatMap fun names => [false, true].map fun silenced =>
  { names, silenced }

def upToTwo : List (List Ignore) :=
  [[]] ++ Ignore.all.map (fun i => [i]) ++
    Ignore.all.flatMap fun a => Ignore.all.map fun b => [a, b]

/-- Up to two file-level ignores, up to two in one comment group, and up to one in another:
43 · 43 · 7 = 12943 files. -/
def File.all : List File :=
  upToTwo.flatMap fun fileLevel => upToTwo.flatMap fun g₁ =>
  ([[]] ++ Ignore.all.map fun i => [i]).map fun g₂ =>
  { fileLevel, groups := [g₁, g₂] }

end Declscope.UnusedIgnore
