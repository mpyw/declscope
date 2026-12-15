/-!
# The chain of config files

A port of `File.Apply` in `internal/config/config.go`, applied in turn to every file of the
chain that `resolve` builds: each `.declscope.yaml` from the module root down to the
package, outermost first. It replaces the retired spec `config_inherit`, whose prose explains why
a nearer file overrides only the keys it states.

**Value keys.** Every key except `rules.naming.vocabulary` and `filter` holds one value:
`defaults.unexported`, `rules.naming.qualify`, `exported` and `fix`, `rules.boundary`,
`surplus` and `unused`, and `baseline`. `Apply` sets the value where the file states it and
leaves it alone where the file does not. `pick` is that rule for one key, over a chain of
any length.

**Vocabulary** merges per namespace. A namespace whose list is empty or null states
nothing, so the namespace keeps the words from above (#435). A key is read as the namespace
it names (`namespace.Key`, #437). Here the namespaces are already keys, and
`TestVocabularyAgreesWithLean` writes each one in several spellings.

**Filter** composes in a different way, and `Filter.lean` is its model.

What the model leaves out:

- Parsing. An unknown key, an unknown value, and two keys in one file that name one
  namespace are errors before `Apply` merges anything.
- Which files are in the chain. `FindChain` stops at a module root.
- Where a `baseline` path is resolved. The value is the path as written.

`TestValuesAgreeWithLean` and `TestVocabularyAgreesWithLean` hold `resolve` to the model,
through real files on disk, for every chain of up to three files in the tables below.
-/

namespace Declscope.Config

/-- One value key down the chain, outermost first. A file that states the key sets it, and
a file that does not leaves it. `d` is the built-in default. -/
def pick {α : Type} (chain : List (Option α)) (d : α) : α :=
  chain.foldl (fun acc s => s.getD acc) d

private theorem pick_append {α : Type} (a b : List (Option α)) (d : α) :
    pick (a ++ b) d = pick b (pick a d) := by
  simp [pick, List.foldl_append]

private theorem pick_unstated {α : Type} (c : List (Option α)) (d : α)
    (h : ∀ x ∈ c, x = none) : pick c d = d := by
  induction c generalizing d with
  | nil => rfl
  | cons x rest ih =>
    have hx : x = none := h x (by simp)
    subst hx
    exact ih d fun y hy => h y (by simp [hy])

/-- The nearest file that states a key decides it alone. The files above it and the
default are not read. This holds for a chain of any length. -/
theorem nearest_stating_file_wins {α : Type} (above nearer : List (Option α)) (v d : α)
    (h : ∀ x ∈ nearer, x = none) : pick (above ++ some v :: nearer) d = v := by
  rw [pick_append]
  exact pick_unstated nearer v h

/-- A file that does not state a key changes nothing: the result is the one for the chain
without that file, wherever the file sits. -/
theorem unstated_file_transparent {α : Type} (above nearer : List (Option α)) (d : α) :
    pick (above ++ none :: nearer) d = pick (above ++ nearer) d := by
  simp [pick]

/-! ## Vocabulary -/

/-- One file's entry for one namespace: absent, or the list as written. The list is empty
for `[]`, `~` and a bare key alike, since YAML decodes all three to an empty slice. -/
abbrev Entry (W : Type) := Option (List W)

/-- What an entry states: a list with at least one word, or nothing. -/
def Entry.stated {W : Type} : Entry W → Option (List W)
  | some (w :: ws) => some (w :: ws)
  | _ => none

/-- How `Apply` merges one file's vocabulary into the words so far. -/
def mergeFile {N W : Type} (words : N → List W) (file : N → Entry W) : N → List W :=
  fun n => match file n with
    | some (w :: ws) => w :: ws
    | _ => words n

/-- The vocabulary after every file of the chain, outermost first. -/
def vocabulary {N W : Type} (chain : List (N → Entry W)) : N → List W :=
  chain.foldl mergeFile fun _ => []

/-- The vocabulary merges per namespace. A namespace's words are the value of one key,
whose files state what their entries for that namespace state. So `pick`'s two theorems
hold for each namespace: the nearest file with words for it wins, and an absent, empty or
null entry changes nothing. No namespace reads another's entries. -/
theorem vocabulary_per_namespace {N W : Type} (chain : List (N → Entry W)) (n : N) :
    vocabulary chain n = pick (chain.map fun f => (f n).stated) [] := by
  suffices h : ∀ init : N → List W,
      (chain.foldl mergeFile init) n = pick (chain.map fun f => (f n).stated) (init n) from
    h _
  induction chain with
  | nil => intro init; rfl
  | cons f rest ih =>
    intro init
    simp only [List.foldl_cons, List.map_cons, pick] at ih ⊢
    rw [ih]
    congr 1
    simp only [mergeFile]
    split <;> simp_all [Entry.stated]

/-! ## Rejected rules -/

/-- Two values and the built-in default, enough to tell every rule here apart. -/
inductive Value where
  | builtin
  | first
  | second
  deriving DecidableEq, Repr

/-- The lookup that the retired spec `config_inherit` rejected: it stops at the nearest file, so a
key that file does not state falls back to the default. -/
def nearestFile {α : Type} (chain : List (Option α)) (d : α) : α :=
  match chain.getLast? with
  | some (some v) => v
  | _ => d

/-- A nested file that states nothing hides the value the root states. -/
theorem nearest_file_rule_rejected :
    nearestFile [some Value.first, none] .builtin = .builtin ∧
      nearestFile [some Value.first] .builtin = .first := by decide

inductive Word where
  | w1
  | w2
  deriving DecidableEq, Repr

/-- A nearer vocabulary that replaced the whole map, over two namespaces. -/
def replaceFile {W : Type} (words : Bool → List W) (file : Bool → Entry W) : Bool → List W :=
  if (file true).isSome || (file false).isSome then fun n => (file n).getD [] else words

/-- The root gives namespace `true` a word, and a nested file gives namespace `false`
one. -/
def rootStatesTrue : Bool → Entry Word := fun n => if n then some [.w1] else none
def nestedStatesFalse : Bool → Entry Word := fun n => if n then none else some [.w2]

/-- The replacing rule loses the root's word. -/
theorem replaced_map_rule_rejected :
    [rootStatesTrue, nestedStatesFalse].foldl replaceFile (fun _ => []) true = [] ∧
      vocabulary [rootStatesTrue, nestedStatesFalse] true = [.w1] := by decide

/-- The rule before #435: an empty or null list clears the namespace's words. -/
def clearingFile {N W : Type} (words : N → List W) (file : N → Entry W) : N → List W :=
  fun n => (file n).getD (words n)

def nestedEmptiesTrue : Bool → Entry Word := fun n => if n then some [] else none

/-- A nested `user_id: []` drops the root's words under the clearing rule. -/
theorem empty_clears_rule_rejected :
    [rootStatesTrue, nestedEmptiesTrue].foldl clearingFile (fun _ => []) true = [] ∧
      vocabulary [rootStatesTrue, nestedEmptiesTrue] true = [.w1] := by decide

/-! ## The tables the differential tests read -/

/-- Every list of exactly `n` items drawn from `xs`. -/
def exactly {β : Type} (xs : List β) : Nat → List (List β)
  | 0 => [[]]
  | n + 1 => xs.flatMap fun x => (exactly xs n).map (x :: ·)

/-- Every chain of up to three files for one value key: 1 + 3 + 9 + 27 = 40 of them. -/
def valueTable : List (List (Option Value)) :=
  (List.range 4).flatMap (exactly [none, some .first, some .second])

/-- The two namespaces of the vocabulary table. -/
inductive Ns where
  | a
  | b
  deriving DecidableEq, Repr

/-- One file's vocabulary in the table: an entry for each of the two namespaces. -/
structure VocabFile where
  a : Entry Word
  b : Entry Word
  deriving DecidableEq, Repr

def VocabFile.at (f : VocabFile) : Ns → Entry Word
  | .a => f.a
  | .b => f.b

/-- Absent, empty, one word, and two words with the other first. -/
def entries : List (Entry Word) := [none, some [], some [.w1], some [.w2, .w1]]

def vocabFiles : List VocabFile :=
  entries.flatMap fun a => entries.map fun b => { a, b }

/-- Every chain of up to three files: 1 + 16 + 256 + 4096 = 4369 of them. -/
def vocabTable : List (List VocabFile) :=
  (List.range 4).flatMap (exactly vocabFiles)

end Declscope.Config
