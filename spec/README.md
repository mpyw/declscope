# Formal specs

Machine-checked statements about the rules, written in [FSL](https://github.com/ymm-oss/fsl)
and verified with `fslc`. They are documentation that cannot drift: the claims below
are the ones `fslc verify` actually proves, over **every** configuration, not a
sample of them.

They check the **design**, not the implementation. A counterexample here means the
rules contradict each other; confirming that the Go code agrees takes a run against
the binary.

## What is proved

> [!NOTE]
> **Member** in these specs means a name written inside a type's declaration: a
> struct field, and an interface's method name. **Method** means a method with a
> receiver, which is an ordinary top-level declaration however much it reads like
> a member. The two are governed differently, and most of `knobs.fsl` is about
> keeping them apart.

| Spec | Claim | Scope covered |
| --- | --- | --- |
| `naming_rules.fsl` | `qualify` fires only where the name carries its namespace nowhere. A name carrying it inside — `statementReducer` in `reducer.go` — is silent even under `always` | Every combination of `rules.naming.qualify`, `rules.naming.exported`, the namespace count with and without the test files, whether the declaration is in a test file, kind (a package-level declaration, a function the toolchain finds by its name, a member, a method written beside its type, a method filed away from it), exportedness, core membership, prefixability and where the name carries the namespace. An inflection or a `rules.naming.vocabulary` word counts as carrying it |
| `naming_rules.fsl` | Each naming key bites, and a method filed away from its type is reported. Each silence is witnessed with every other reason for silence pinned: exportedness, the core, a member, a method written beside its type, `func main` and a test function, an unprefixable namespace, `ondemand` with one namespace, `never`, and a name that carries the namespace | As above |
| `naming_rules.fsl` | The core namespace is outside the rule, whatever is configured | As above |
| `naming_rules.fsl` | `rules.naming.fix` changes neither the report nor `fixable()`, which is what `declscope inspect` reports as `names[].fixable`. With it off, which is the default, the report stands and no fix is offered | As above, plus whether the rename guard passes and `rules.naming.fix` |
| `naming_rules.fsl` | `rules.naming.exported` does not change when a mode requires the namespace. It and the namespace count are independent gates | As above |
| `naming_rules.fsl` | Under `ondemand`, a declaration in a non-test file does not read the test files, and one in a `_test.go` file does not read the count without them. So an external test package, whose count without test files is zero, is checked, and adding `helpers_test.go` asks nothing of `user.go` | As above |
| `naming_rules.fsl` | The settings only widen. Whatever `never` reports, `ondemand` reports, and whatever `ondemand` reports, `always` reports. Turning `rules.naming.exported` on removes no report | As above |
| `boundary_off.fsl` | `rules.boundary: off` changes neither the `qualify` verdict nor the `surplus` verdict, for every input. `rules.surplus: off` changes neither the `boundary` verdict nor the `qualify` verdict. Witnesses show `qualify` and `surplus` firing with boundary off, `qualify` firing under either value of `rules.surplus`, and `surplus` firing with the naming rule off | Every combination of the two switches, the resolved scope, where the declaration is referenced from (nowhere, its own namespace, another namespace), the naming mode and its inputs, and the two surplus inputs |
| `boundary_off.fsl` | Not proved here: that each switch silences its own rule. The spec has it only as the guard of the report, and a property over it would restate that guard. The `boundaryoff` fixture in `testdata/src` checks it for `rules.boundary` | As above |
| `filter.fsl` | `filter.only` narrows and `filter.omit` subtracts. Either list admits or rejects on any one of its patterns, an empty `only` places no restriction, and `omit` still bites inside `only` | Every combination of which of three patterns each list holds and which of them the file matches |
| `filter.fsl` | The order of the two lists is not observable: narrowing then subtracting, as the code does, and subtracting then narrowing, run as a second pipeline stage by stage, decide every file alike. Each stage keeps a subset of what it is handed. Both orders share the per-file rule, so this does not check that rule. The witnesses and the row below do | As above |
| `filter.fsl` | Adding a pattern moves the decision one way only: one more `omit` pattern never admits a file, and one more pattern in a non-empty `only` never rejects one | As above, with each of the three patterns added in turn |
| `config_inherit.fsl` | A config file states some keys and leaves the rest alone: the nearest file that states a key wins, and a key no nearer file states still comes from the root. A level that does not state the key is transparent: removing it never changes the result. Once the nearest level states the key, the levels above it are not read. The value agrees with the level named as its source | Every combination of what three levels state about one value key, and of what two levels state about two vocabulary namespaces |
| `config_inherit.fsl` | `vocabulary` merges per namespace rather than the nearer map replacing the other, each namespace a nearer file leaves unstated keeps the value from above, and neither namespace can take the other's value: one namespace's result does not read the other's inputs. Both namespaces take the same type, so a rule that crossed them could be written | As above |
| `filter_chain.fsl` | `only` intersects and `omit` unions down the chain, so **a config file can only ever shrink what is read** and an `omit` at the root holds everywhere below it | Every combination of which lists two levels state and which of two files matches each of the four |
| `filter_chain.fsl` | Where the filter report fires, the nearest config states an `only`, and some file that level alone would keep is dropped by the `only` above alone and not by its `omit`. So the report never blames an `only` above for what an `omit` did. Witnesses show it fires when that cancellation leaves nothing to read, and stays quiet where a package reads nothing on purpose or still reads another file | As above. With two levels, the nearest config and the nearest one that states an `only` give the same verdicts, so the spec does not tell them apart |
| `boundary_fix.fsl` | Inserting `//declscope:shared` always removes the boundary crossing, and the inserted directive binds | Every combination of `defaults.unexported`, kind (package-level, member, method with a receiver), exportedness, where the declaration is referenced from (nowhere, its own namespace, another namespace), and the declaration, block, type and file directives |
| `boundary_fix.fsl` | Every directive that bound the declaration before the fix still binds it after, and the author's own directive is never overwritten. This is why the fix is withheld wherever any level stated a scope. Binding is judged by a test of its own: deleting the directive would change the scope under some `defaults.unexported`. It is judged on the one declaration, not on everything the outer directive reaches | As above |
| `fix_members.fsl` | Two directive insertions in one run never converge: no directive `-fix` writes binds nothing, and whichever of the two it writes settles the crossing | Every combination of `defaults.unexported`, the exportedness of a type and one of its members, where each is referenced from (nowhere, its own namespace, another namespace), whether the baseline absorbs the type's boundary finding, and the declaration, type and file directives. Two variants: whether the package has a test file, and whether the type's crossing is written only in one, which the non-test variant does not see. The block level is left out: it is a stated scope like the type's, and withholds both fixes alike |
| `fix_members.fsl` | The narrower fix is subsumed, not disabled: a member whose type does not cross, or whose type's finding the baseline absorbs so that no fix is written on the type, still carries its own directive. The non-test variant does not fix a member whose type the test variant may widen, and the test variant still fixes the member where it does not widen the type | As above |
| `knobs.fsl` | `defaults.unexported` and every directive level demonstrably change an outcome, for each kind of declaration the level reaches | Every combination of `defaults.unexported`, kind (package-level, member, method with a receiver), exportedness, where the declaration is referenced from (nowhere, its own namespace, another namespace), and the declaration, block, type and file directives |
| `knobs.fsl` | The scope does not read an input that does not reach the declaration. The containing type's directive is read only for a member, and the block's directive never for a method. An exported declaration never reads `defaults.unexported` | As above |
| `knobs.fsl` | The nearest level that states a scope decides it alone: the farther levels and `defaults.unexported` go unread. For a member, the type's directive hides the block behind it | As above |
| `knobs.fsl` | Setting any directive level, or `defaults.unexported`, to private never removes a boundary report | As above |
| `knobs.fsl` | An exported declaration is reported only where a directive narrowed it, for every kind. A directive narrows it anyway, including a type's directive reaching an exported member | As above |
| `knobs.fsl` | A private scope is reported only for a reference from another namespace. That `reportBoundary` reads `boundaryFires` is not claimed separately: it is the definition | As above |
| `unused_modes.fsl` | Under `rules.unused: loose`, a scope directive is used when anything in its reach binds to it, and reported when nothing does. Binding is quantified over configurations *and* over enclosing directives. The `loose` verdict does not read `defaults.unexported` (`LooseIgnoresTheDefault`), and `//declscope:shared` under an enclosing `private` binds. Shadowing one more declaration never turns a reported directive into a used one (`ShadowingNeverMakesItUsed`) | Every combination of `rules.unused`, stated scope, next level out, `defaults.unexported`, target presence and exportedness, and two enclosed declarations by exportedness, shadowing and the scope the shadowing directive names. Also the five reasons the fix is withheld: a crossing, seen or named by a build-excluded file, that `boundary` reports under `private`; a widened owner; what `surplus` judges under `shared`; an outer directive that keeps its report; and unread in-package tests, which withhold every fix |
| `unused_modes.fsl` | Under `strict` a scope directive is also reported when everything it reaches, shadowed or not, would have the scope it names without it under the configuration in force. `strict` reads `defaults.unexported` (`StrictReadsTheDefault`) and keeps every `loose` report (`StrictReportsWhatLooseReports`). `off` reports nothing | As above |
| `unused_modes.fsl` | The fix that deletes the directive leaves every declaration's scope where it was, resolved again over the levels as written (`FixKeepsEveryScope`). Every nearer directive is reported after the fix exactly when it was before (`FixKeepsTheNearerJudgment`). The fix runs only where no taker had a boundary report (`FixMovesNoBoundaryReport`). A crossing under `//declscope:shared` or with `boundary: off`, and a `//declscope:private` that `surplus` depends on, change no report and do not withhold it | As above |
| `unused_ignore.fsl` | No ignore answers the report that it is itself unused, whatever it names, `unused` and bare included. An ignore answers another's report and is then used: on a declaration only when it names `unused`, at the file level also when bare. Two ignores that answer each other are both used. Swapping the two ignores swaps their verdicts, so no answer is taken one way only. A file-level ignore covering `unused` also answers the report of an ignore on a declaration in its file. `loose` and `strict` judge every ignore alike, and `off` reports nothing, the file-level ignore included. Not modeled: a second ignore naming the same rules on one binding or one file, which is the `directive` rule's duplicate and is dropped (#211, #242), and an ignore naming a module-wide rule or answering one's report, which `shrink_ignore.fsl` covers | Every combination of `rules.unused`, the level, what two ignores at that level name and silence, short of two bare ones, and a file-level ignore beside two on a declaration |
| `unused_ignore_unseen.fsl` | Over a run that reads a constrained file and one that leaves it out (#168, #172, #414), one ignore on a declaration passes both wherever either needs it. The run that leaves the file out keeps a `boundary` ignore whose declaration that file names. For a field, it also keeps one where that file writes a type name an unkeyed literal fills the field through: its struct, an alias, a defined type, a named pointer, a constraint, or a slice, array or map type that holds it. Such a literal crosses into the field by position. A type name keeps nothing for a declaration other than a field. Where the file writes no name of the package, both runs find the same for `boundary` and for `surplus`. An ignore of a rule judged on the declaration is judged alike in both | Every combination of the rule the ignore names, a crossing every run sees, a crossing only the constrained file makes by name or by position, whether that file names the declaration, a field's type or a container of it, and whether the other rule's finding fires |
| `rename_guarded.fsl` | The guard `safeToRename` applies — every scope Go resolves through — makes the rename sound, and dropping any one of the four checks breaks it. The reference resolves after the rename where it resolved before, and a local, import or declaration that binds an unrelated name does not withhold the rename | Every binding environment at the reference site |
| `rename_reach.fsl` | Nothing the fix leaves unedited still writes the old name, and the new name is never left declared twice — over every reason a file of the package can sit outside what the fix edits, and the one place in any Go file the fix does not reach: a `//go:linkname` or `//export` directive naming the old name as text | Generated files and files left out by `filter`, unseen in-package tests, build-excluded files, and non-Go source files (`.s`, `.c`, `.h`, `.syso`, for any GOARCH), against both names, and a directive naming the old name, another name or none, in a file of the pass or in the other file |
| `rename_reach.fsl` | The build-excluded guard is no broader than it needs to be: a rename beside an excluded file that writes neither name is still offered, and so is one beside a directive naming another name, in a file of the pass or in a build-excluded file. A non-Go file withholds every rename, since nothing reads it | As above |
| `rename_selections.fsl` | Renaming a method, or a type that is embedded, keeps every selector selecting what it did and every type assertion answering what it did, and declares no name twice on a type. `selectionsFree` proves it, and dropping any of its checks breaks it | Every depth of the renamed member, of a member already named the new name and of one sharing the old name, whether each is a method, and whether an interface of the package asks for either name |
| `rename_selections.fsl` | The guard is no broader than it needs to be: a type embedded one level up, one whose old name is hidden today, one that uncovers a deeper method no interface asks for, and one beside an interface asking for its new name are each still renamed | As above |
| `rename_reserved.fsl` | Two renames in one run never take the same name: each checks its target against the names earlier fixes claimed, and claims its own. Dropping either breaks it | Every pair of rename targets, in either order |
| `rename_reserved.fsl` | Both fixes apply when their targets differ, and the second is withheld when they share one | As above |
| `surplus_strict.fsl` | Neither `surplus` finding is made of a declaration that another namespace reaches. The reach is an input that no guard reads. Configuration ties it to the paths the rule counts (those `reachesOutside` tests, less exportedness, which `strict` never judges) or to a file the pass does not read | Every combination of `rules.surplus`, why the declaration has its scope (the enclosing directive, its own, exportedness, `defaults.unexported`, no enclosing directive), the level the directive is written at, the reach path, the shape of the entry (`main` in package `main` included), what else the directive reaches, and whether the pass read every file |
| `surplus_strict.fsl` | `strict` reports a superset of `loose`: each finding the rules make under `loose`, they also make under `strict` on the same inputs. Witnesses show that `strict` never lands on the declaration `loose` already covers, and that it reports only where an enclosing directive widened the declaration, at the file, block and type level alike. They also show it never reports a type whose narrowing would narrow a reached member, or `main` in package `main` | As above |
| `surplus_strict.fsl` | The inserted `//declscope:private` changes the scope in force, so `unused` reports it under neither mode. `strict` run again over the fixed code reports nothing on the declaration. The fix starts no boundary report on the declaration and never makes `loose` fire. Witnesses show that the fix is withheld, and the report is not, where it would leave the enclosing directive or a member's own `//declscope:private` binding nothing. Under a directive that already binds nothing, the fix is withheld only where it would reword that directive's `unused` report | As above |
| `type_fix_members.fsl` | A type's boundary fix converges in one pass with the edits it makes to the members. It leaves no boundary report on a member it was written for and narrows no member another namespace spells. Where the type's fix is withheld, the type's boundary report is still made. Witnesses show that the fix never writes over a member's own directive, and that it narrows a member `strict` would report | Every combination of `rules.unused`, `rules.surplus`, whether the pass read every file, whether an ignore or the baseline answers the type's report, and of a member's exportedness, own directive, reach path, entry and `surplus` ignore, plus a sibling member's exportedness and own directive |
| `type_fix_members.fsl` | A member's own fix binds under either `unused` mode, so it is never written beside the type's. Where widening the type would leave an authored directive binding nothing, witnesses show the type's fix withheld, its report kept, and a member that crosses taking its own fix. The type's directive and a narrowed member's always bind in this model, so no property states it | As above |
| `shrink.fsl` | `declscope shrink` (#112) never unexports a declaration that anything outside its package uses, by any path: a spelled use, an external test, a static interface satisfaction, an importer no loaded package shows, a value of its type that the exported API of an importable package hands out, a use through reflection, or a write through a type parameter. Nor does it unexport one whose rename something inside the package would break | Every combination of the kind of declaration, where it sits, what the loaded code shows about a use from another package, the doubts the tool can raise but not settle, and the four things inside the package that stop a rename: a build-excluded file of the package, a reference the rename cannot rewrite (a generated file, an example function, or `-ldflags -X` on a string var), the rename guard, and an exported declaration that keeps its name and hands the type out |
| `shrink.fsl` | The report and the fix are held to different standards. The report may be wrong where a use is possible but not provable, and each such doubt withholds the fix and leaves the report: a name a build-excluded file of another package writes, a literal or conversion through a type parameter whose type set cannot be computed (#309), or a nested module that builds a copy of other source that imports the range, or whose build list cannot be read. An escape into an interface is a use, and silences the report. Wherever `run.skip` or `module.Range` cannot vouch for every importer, nothing is said at all: outside `internal/` or under an `internal/` above the module, in package main, in a package with non-Go files or cgo, where a module the build reads could not be loaded or is read from elsewhere, or after a load error. These silences hold by definition, since a report needs the range: the spec shows each placement maps to silence, not which code conditions map to each placement | As above |
| `shrink.fsl` | One pass converges: an unexported declaration is out of the rule, and no report starts after the fix | As above |
| `shrink.fsl` | The report reads only uses. A doubt, an unproven use, or anything inside the package that stops the rename never changes either report. Each is a parameter of the report's definition, and the report with it set equals the report without it | As above |
| `shrink.fsl` | Monotonicity: adding a use the tool can see never makes a report appear. The uses are a use from outside, a non-test use beside an external test, an exposure, a static satisfaction and an escape | As above |
| `shrink_ignore.fsl` | Over a run that reads a constrained file and one that leaves it out (#165, #171), one `//declscope:ignore overexported` passes both wherever either needs it. The run that reads the file judges the ignore alike whether a constrained file spells the declaration or makes an escape, satisfaction, exposure or pairing. The two runs judge the ignore alike for a declaration other than a field, method or embedded type, for one an unconstrained file or linkname spells, and where no constrained file reaches its package. A name a constrained external test writes is a use in neither run | Every combination of the kind of declaration, a spelled use from an unconstrained file, a spelled use from a constrained one, a satisfaction, escape, exposure or pairing made by code every configuration reads or by code behind the constraint, a constrained file calling an API that hands the declaration out, a constrained external test spelling it, and whether a constrained file reaches the package |
| `shrink_settle.fsl` | Settling which types keep their names ends. Every type kept this way has a carrier that keeps its name, and a declaration unexported in the same run keeps nothing | Every combination of three declarations, which of them are judged fixable, and what carries what, self-edges included |
| `shrink_settle.fsl` | One run of `-fix` settles the package. The spec applies the first run's fixes and settles again. The second run holds every type and const value the first withheld, and fixes nothing. Stopping the first run early, so that it leaves a carried type or one value of a held set fixable, fails this | As above, plus which declarations are values of one const set (#179) and whether its type is used |
| `shrink_claim.fsl` | Claiming new names once the types settle ends: every round adds a loser or releases one for good. A ghost counter shows that no loser is released twice | Every combination of three fixes, which of them judging leaves fixable, which pairs lower to one name, and every fix set settling can leave standing |
| `shrink_claim.fsl` | The spec applies the fixes that stand and claims again. No two applied fixes give one name to two declarations. A loser that was never released finds its name taken by an applied fix, so the second run reads its report the same and gives it no fix. A released loser that lost again may be fixed by the second run | As above |

No spec models `surplus` on its own terms beyond `surplus_strict.fsl`. The Go
tests pin the rest:

- An exported declaration keeps the directive it depends on (`TestSurplus`).
- Each reach path keeps a directive alone: `TestSurplusUsedOutside`,
  `TestSurplusSatisfies`, `TestSurplusCarrier`, `TestSurplusConversion`,
  `TestSurplusLinkname`, and `TestSurplusCountsAGuessAsReach` in `internal`.
- A pass that does not read every file reports nothing:
  `TestSurplusSeesAllFiles`, `TestSurplusOpaqueSource` and
  `TestSurplusExcludedOwnFile`.
- A build-excluded file of another package does not count as unread
  (`TestSurplusExcludedGenerator`, #253).
- `rules.surplus: off` reports nothing (`TestSurplusOff`).
- The directive-level report offers no fix (`c.go` in
  `TestSuggestedFixUnusedStrictSurplus`, which has no golden file).

## What a rename guard must check

Each condition below is one that
[Withheld renames](../README.md#withheld-renames) lists.
`rename_guarded.fsl` models Go's resolution order: local, then file (imports),
then package, then the universe of predeclared names. It asks whether a rename
leaves every reference pointing where it did. A copy of it with a weaker guard
shows what each condition catches. Each row was run under `--engine induction`:

| Guard | Result | What the counterexample finds |
| --- | --- | --- |
| Package scope only | `violated` (`RenameKeepsReferenceOnTarget`) | A local variable at the reference site binds the new name. It **compiles, and silently changes behavior** |
| + local scope | `violated` (`RenameKeepsReferenceOnTarget`) | An import in some file binds the new name |
| + file scope | `violated` (`RenameCapturesNothingElsewhere`) | The new name is predeclared (`len`, `error`, …) |
| + universe (the guard `safeToRename` applies) | `proved` | — |

The predeclared case is the indirect one. A package-level name may shadow the
universe, so the reference being renamed still resolves correctly. The harm
lands on every *other* reference that wanted the builtin. That shows up only
because the spec also asks whether the rename captures references it was never
meant to touch.

Three causes are outside *this* model, because they concern the set of
references, names resolved through types, and the set of fixes rather than scope
resolution. `rename_reach.fsl` covers the first — which files the fix actually
edits, and what it has to establish about the ones it does not, non-Go files and
directive text included. `rename_selections.fsl` covers the second: a method's
name and an embedded field's are selected through types, so no scope lookup sees
them, and a rename there can compile into a different selection or a different
method set. `rename_reserved.fsl` covers the third: a fix that checks its
target against the pre-fix names only lets two fixes take one name.

None of them models what the program reads at run time. A type's name is also
read through reflection, so a rename that keeps every reference in place can
still change `%T` or an XML element name (#405). The guard for that is not
modelled. [Why the rename fix withholds](../design/implementation.md#why-the-rename-fix-withholds)
records it.

That split is worth stating plainly, because the reach half went unmodelled at
first and the one defect that could break a build lived exactly there: a file
excluded by a `_GOOS` suffix or a `//go:build` line was in none of the guard's
rows, so `-fix` rewrote the configuration it could see and left the other one
calling a name that no longer existed.

Convergence is not the renames' alone. The directive fix converges its own way,
and `fix_members.fsl` proves the guard for it: a directive written on a type
reaches the type's members, so a member fixed in the same run was left carrying
a directive that bound nothing. That one is in the proved list rather than here,
because the implementation holds the guard.

## Running them

`fslc verify` is a bounded model checker: it holds the whole reachable state space
for the depth it is given. Each spec is therefore kept to the variables its own
properties read. A single spec over the full product of the configuration is one
action with eighteen parameters, which is several million action instances per
step and needs gigabytes for the same claims these prove in single-digit
megabytes.

```console
./spec/verify.sh     # what CI runs: twenty-one proved
```

Or one at a time:

```console
fslc check  naming_rules.fsl
fslc verify naming_rules.fsl      --depth 5
fslc verify boundary_off.fsl     --depth 2
fslc verify config_inherit.fsl   --depth 2
fslc verify filter.fsl           --depth 4
fslc verify filter_chain.fsl     --depth 2
fslc verify boundary_fix.fsl     --depth 4
fslc verify fix_members.fsl      --depth 4
fslc verify knobs.fsl            --depth 4
fslc verify rename_guarded.fsl   --depth 4
fslc verify rename_reach.fsl     --depth 3
fslc verify rename_selections.fsl --depth 3
fslc verify rename_reserved.fsl  --depth 3
fslc verify surplus_strict.fsl  --depth 5
fslc verify type_fix_members.fsl --depth 4
fslc verify unused_ignore.fsl   --depth 2
fslc verify unused_ignore_unseen.fsl --depth 3
fslc verify unused_modes.fsl    --depth 5
fslc verify shrink.fsl          --depth 6
fslc verify shrink_settle.fsl   --depth 8
fslc verify shrink_claim.fsl    --depth 8
fslc verify shrink_ignore.fsl   --depth 3
```

`knobs.fsl` and `unused_ignore.fsl` configure once and then
have only the actions that record a report, so their reachables are witnessed at
step 1 or 2; the others add a fix action and witness at step 2.
`filter.fsl` decides in one step and then runs the other order in two, so it
witnesses by step 4.
`surplus_strict.fsl` configures in three steps, so that no one action carries the
product of every parameter, reports and fixes, so it witnesses by step 5. `type_fix_members.fsl`
configures in two steps and witnesses at step 3; it runs to depth 4 so that
the bounded check also holds a run that writes both the type's fix and the
member's. `unused_modes.fsl`
configures in three steps for the same reason, judges, and fixes, so it witnesses
by step 5. `shrink.fsl` configures in three steps, reports, and fixes, so it
witnesses by step 5. `shrink_settle.fsl` witnesses its second run at step 8,
the depth it runs to. `shrink_ignore.fsl` and `unused_ignore_unseen.fsl`
configure once and judge the two runs one after the other, so they witness at
step 3. `rename_selections.fsl` configures the members and the interfaces in two
steps and renames, so it witnesses at step 3, and `rename_reserved.fsl` applies
two fixes after configuring, so it too witnesses at step 3. The deadlock warning a bounded
run prints is the shape of the model, not a failure, and `rename_guarded.fsl`
also reports a vacuous antecedent — which is the guard working, and is stated as
`NothingResolvedNewName` rather than left as a warning. `rename_selections.fsl`
reports one the same way, stated as `NothingSelectedNewName`.

All twenty-one are `proved` under `--engine induction`, which is what
`verify.sh` and CI assert. Bounded verification alone would let an invariant be
true to a depth without being inductive, and reading the exit code alone would
not tell a violation from a parse error, since `fslc` exits non-zero for both.
`verify.sh` reads the JSON verdict, and checks that `knobs.fsl` and
`boundary_fix.fsl` still share one scope model.

Each `leadsTo` carries a `decreases` measure, with `helpful` naming the fair
action that makes the progress. Without a measure, induction proves the
invariants for all depths but checks a `leadsTo` only to `--depth`, and the spec
is still reported `proved`. `verify.sh` therefore also requires every `leadsTo`
to be proved by ranking.

## Negative controls

A spec that passes whether or not the code is correct proves nothing. These were
built by writing the wrong design and checking that the spec rejects it. Each row
is a semantics that contradicts the documented one; each was run:

| Wrong design | Result |
| --- | --- |
| The containing type's directive reaches every kind, not only its members | `violated` (`TypeDirectiveReachesOnlyMembers`) |
| A `var`/`const`/`type` block's directive reaches a method | `violated` (`BlockDirectiveNeverReachesAMethod`) |
| The block level is dropped | `reachable_failed` |
| The file level outranks the declaration's own directive | `violated` (`DeclarationDirectiveDecidesAlone`) |
| On a member, the block's directive outranks the type's | `violated` (`TypeDirectiveDecidesAloneOnAMember`) |
| `defaults.unexported` outranks the file level on an unexported declaration | `violated` (`FileDirectiveDecidesAlone`) |
| An exported declaration reads `defaults.unexported` | `violated` (`ExportedIgnoresTheDefault`, `ExportedFiresOnlyWhenStated`) |
| A declaration's directive and its block's cancel out when they agree, so a private stated on the declaration can remove a report | `violated` (`DeclarationDirectiveDecidesAlone`; `PrivateNeverRemovesAReport` alone) |
| The file level reaches package-level declarations only, not members or methods | `reachable_failed` (`FileDirBitesOnMember`). In `boundary_fix.fsl`, the scope-model diff in `verify.sh` |
| A method ignores `defaults.unexported` and is always private | `reachable_failed` (`ConfigSilencesMethod`). In `boundary_fix.fsl`, the scope-model diff in `verify.sh` |
| A method's own directive is ignored | `reachable_failed` (`DeclDirBitesOnMethod`) |
| Exportedness is an exemption rather than a default, so a directive cannot narrow an exported declaration | `reachable_failed` |
| A boundary is reported without a cross-namespace reference: from its own namespace, or with no reference at all | `reachable_failed` (`PrivateSilentInsideItsNamespace`, `PrivateSilentWithoutReference`) |
| A boundary is reported for a scope that is not private | `violated` (`PrivateNeverRemovesAReport`) |
| `rules.naming.exported` is ignored and exported names are always named | `reachable_failed` |
| `rules.naming.exported` also gates on the namespace count | `reachable_failed` |
| The naming rule reaches members | `reachable_failed` |
| The naming rule reaches a method written beside its type | `reachable_failed` (`ColocatedMethodNeverNamed`) |
| The naming rule skips a method filed away from its type | `reachable_failed` (`ForeignMethodNamed`) |
| The naming rule reaches `func main` and test functions | `reachable_failed` (`ToolchainNameSilentUnderAlways`, `TestFunctionSilentUnderExportedNames`) |
| Containment is narrowed back to a prefix requirement | `reachable_failed` (`InsideSilentUnderAlways`) |
| The core namespace is named like any other | `reachable_failed` |
| A prefix fix does not record itself | `reachable_failed` |
| `fair` is dropped from a fix action | `violated` (`leadsTo`); under induction, `unknown_cti` (`progress_action_not_fair`) |
| A fix is offered where no violation exists, or over the author's own directive | `violated` |
| A scope directive stops at the first thing in its reach, or at the last | `reachable_failed` (`UsedViaFirstEnclosedOnly`, `UsedViaTargetOnly`) |
| The binding test reads `defaults.unexported` instead of quantifying over it | `violated` (`LooseIgnoresTheDefault`) |
| The binding test asks only whether the name is exported, ignoring an enclosing directive | `reachable_failed` (`ExportedSharedBindsUnderPrivateOuter`, `RestatingReportedUnderLoose`) |
| A `var`/`const`/`type` block's directive does not reach the members of a type it holds | `reachable_failed` |
| `boundary_fix.fsl` stops reading `blockDirective`, or stops discriminating exportedness | the scope-model diff in `verify.sh` fails |
| `fair` is dropped from `fixBoundary` | `violated` (`leadsTo`); under induction, `unknown_cti` (`progress_action_not_fair`) |
| A scope directive ignores a nearer directive that shadows it | `reachable_failed` (`ShadowedDisagreementKeepsIt`) |
| A shadowed declaration counts as bound, as if the nearer directive depended on this one | `violated` (`ShadowingNeverMakesItUsed`) |
| An enclosed declaration never binds while a directive encloses the one that names its scope | `reachable_failed` (`UsedViaFirstEnclosedOnly`, `UsedViaSecondOnly`) |
| Any one of the four scope checks in `safeToRename` is dropped (four controls, on `rename_guarded.fsl`) | `violated`: `RenameKeepsReferenceOnTarget` without the package, import or local row, `RenameCapturesNothingElsewhere` without the universe row |
| The build-excluded file is not consulted, so a rename disturbs a name only another configuration writes | `violated` |
| An unseen in-package test file does not withhold the rename | `violated` |
| A non-Go source file does not withhold the rename | `violated` (`NoStaleSpelling`) |
| A `//go:linkname` or `//export` naming the old name does not withhold the rename | `violated` (`NoStaleText`) |
| Any `//go:linkname` or `//export` withholds the rename, whatever name it writes | `reachable_failed` (`RenameBesideOtherDirective`) |
| The selector guard is dropped, so the new name may already select a member | `violated` (`RewrittenSiteSelectsTheMember`) |
| The selector guard asks the method's receiver only, not the types promoting it | `violated` (`RewrittenSiteSelectsTheMember`) |
| The selector guard asks only where the old name selects the member today, not where it is hidden | `violated` (`WrittenNewNameUnchanged`) |
| A method is renamed although an interface of the package asks for its old name, or for its new name | `violated` (`AssertionsUnchanged`), each |
| An embedded type is renamed although an interface asks for its old name, which a deeper method may then answer, as before this spec | `violated` (`AssertionsUnchanged`) |
| An interface asking for its new name withholds the rename of an embedded type | `reachable_failed` (`RenameEmbeddedDespiteAskedNewName`) |
| A fix does not check its target against the names earlier fixes claimed (on `rename_reserved.fsl`) | `violated` (`NamesStayDistinct`) |
| A fix does not claim its target, or claims its old name instead | `violated` (`RenamedNameIsReserved`; `NamesStayDistinct` without the helper invariants) |
| Both directive insertions fire, so a member is fixed under a type fixed in the same run | `violated` (`InsertedMemberDirectiveBinds`) |
| The narrower insertion wins, so the type's fix is dropped instead of the member's | `reachable_failed` (`OnlyTheWiderFixIsWritten`) |
| The member's fix is dropped wherever the type crosses, even when the baseline absorbs the type's finding and no fix is written on it | `reachable_failed` (`MemberFixedWhereTypeIsBaselined`) |
| The type's fix is written although the baseline absorbs its finding | `violated` (`TypeFixRecordsItsGuard`) |
| `strict` reports without checking reach | `violated` (`NeverReportsReachable`) |
| `strict` ignores one reach path: `Spelled`, `Satisfied`, `Carried`, `Converted`, `Guessed` or `Linknamed` (six controls, one path each) | `violated` (`NeverReportsReachable`) |
| `strict` reports in a pass that does not read every file | `violated` (`NeverReportsReachable`) |
| `loose` counts only exportedness as keeping the directive alive, not reach | `violated` (`NeverReportsReachable`) |
| `strict` reports `main` in package `main` | `reachable_failed` (`SilentOnMain`) |
| `strict` also reports where `loose` already reports the directive | `violated` (`FixNeverFiresLoose`) |
| `strict` reports under `loose` | `reachable_failed` (`LooseLeavesTheDeclaration`) |
| Under `strict`, `loose` stays quiet on a directive that restates its enclosing one | `violated` (`StrictKeepsEveryLooseFinding`) |
| `strict` ignores `defaults.unexported` | `reachable_failed` (`SilentUnderSharedDefault`) |
| `strict` ignores the declaration's own directive | `violated` (`InsertedDirectiveBinds`; `FixSettlesTheReport` without it) |
| `strict` reports a declaration that no directive encloses | `violated` (`InsertedDirectiveBinds`) |
| `strict` narrows a type one of whose members is reached | `reachable_failed` (`SilentOnAReachedMember`) |
| `strict` reports a member of a type it already narrows | `reachable_failed` (`SilentUnderANarrowedOwner`) |
| The `strict` fix is offered where it would leave the directive binding nothing | `reachable_failed` (`ReportedWithoutFix`, `WithheldWhereItWouldReword`) |
| The `strict` fix is offered under a restated directive whose `unused` report it would reword | `reachable_failed` (`WithheldWhereItWouldReword`) |
| The `strict` fix narrows a type over a member's own `//declscope:private` while `unused` is on | `reachable_failed` (`WithheldOverAMemberThatStatesPrivate`) |
| `strict` ignores the declarations a nearer directive shadows | `violated` (`FixKeepsTheNearerJudgment`) |
| `strict` judges against exportedness and the default, skipping the next level out | `violated` (`FixKeepsEveryScope`) |
| `strict` takes the default to be `private` whatever `defaults.unexported` says | `violated` (`FixKeepsEveryScope`) |
| The `strict` fix is offered under `loose` too | `violated` (`FixKeepsTheNearerJudgment`) |
| The `strict` fix is offered on a declaration another namespace uses | `violated` (`FixMovesNoBoundaryReport`) |
| The `strict` fix is offered by a pass that does not read every file | `violated` (`FixMovesNoBoundaryReport`) |
| The `strict` fix is withheld for any crossing, whatever the scope and with `boundary: off` | `reachable_failed` (`CrossingUnderSharedFixes`, `CrossingWithBoundaryOffFixes`, `ExcludedNameUnderSharedFixes`) |
| A name in a build-excluded file does not count as a crossing for the `strict` fix | `violated` (`FixMovesNoBoundaryReport`) |
| A name in a build-excluded file withholds the `strict` fix whatever the scope, as unread tests do | `reachable_failed` (`CrossingWithBoundaryOffFixes`, `ExcludedNameUnderSharedFixes`) |
| Unread in-package tests withhold the `strict` fix only for a `private` taker | `reachable_failed` (`TestsUnseenWithholds`) |
| `surplus` withholds the `strict` fix of a `//declscope:private` | `reachable_failed` (`SurplusIgnoresPrivate`) |
| `surplus` withholds the `strict` fix with `surplus: off` | `reachable_failed` (`SurplusOffFixes`) |
| A type's fix narrows no member | `reachable_failed` (`NarrowedWithTheType`) |
| A type's fix also narrows a member another namespace spells | `violated` (`MemberCrossingSettled`) |
| A type's fix narrows a member over the member's own directive | `reachable_failed` (`OwnSharedKeptWhereStrictApplies`) |
| A type's fix is offered where it leaves a member's own `//declscope:shared` binding nothing, as before this spec | `reachable_failed` (`WithheldOverOwnShared`, `SiblingWithholdsAndMemberTakesItsOwn`) |
| A type's boundary report is made only where its fix is offered | `reachable_failed` (`WithheldOverOwnShared`); without that witness, under induction, `unknown_cti` (`ReportKeptWhereFixWithheld`) |
| A member's own fix is written beside its type's | `violated` (`InsertedMemberDirectiveBinds`) at depth 4 |
| `fair` is dropped from the type's fix | under induction, `unknown_cti` (`MemberEventuallySettled`, `progress_action_not_fair`) |
| `shrink` reports a declaration whose type or owner escapes into an interface | `reachable_failed` (`SilentOnTypeEscape`) |
| `shrink` fixes where a build-excluded file of another package may use the name | `violated` (`FixNeverBreaks`) |
| `shrink` fixes a declaration a build-excluded file of its own package writes | `reachable_failed` (`WithheldOnExcludedSamePackage`) |
| `shrink` fixes a declaration a generated file references | `reachable_failed` (`WithheldOnGeneratedReference`) |
| `shrink` fixes where the rename guard objects | `reachable_failed` (`WithheldOnUnsafeRename`) |
| `shrink` judges outside `internal/` | `violated` (`FixNeverBreaks`) |
| `shrink` fixes where a nested module's build may read the range through a copy of other source | `violated` (`FixNeverBreaks`) |
| A nested module's build silences the `shrink` report instead of withholding only the fix | `violated` (`ReportReadsNoDoubt`) |
| `shrink` judges a method or field of a type an importable package's exported API reaches | `violated` (`FixNeverBreaks`) |
| `shrink` reports a method that statically satisfies an interface | `violated` (`FixNeverBreaks`) |
| `shrink` reports whatever no package in the build spells, external tests and excluded files included | `violated` (`FixNeverBreaks`) |
| `shrink` fixes where a literal through a type parameter may write the field | `violated` (`FixNeverBreaks`) |
| A guessed write silences the `shrink` report instead of withholding only the fix | `violated` (`ReportReadsNoDoubt`) |
| `shrink` judges a package with non-Go files | `violated` (`FixNeverBreaks`) |
| A build-excluded name silences the `shrink` report instead of withholding only the fix | `violated` (`ReportReadsNoDoubt`) |
| An unproven use silences the `shrink` report | `violated` (`ReportReadsNoDoubt`) |
| A generated reference, or an exported declaration that keeps its name and hands the type out, silences the `shrink` report instead of withholding only the fix (two controls) | `violated` (`ReportReadsNoInsideBlocker`) |
| The test-only `shrink` report skips the exposure check, or the escape check, that the main report makes (two controls) | `violated` (`AUseNeverCreatesAReport`) |
| `shrink` fixes a declaration only external tests use | `violated` (`FixNeverBreaks`) |
| `shrink` fixes a type that an exported declaration keeping its name hands out | `reachable_failed` (`WithheldOnKeptByAnExport`) |
| Settling stops before no carrier that keeps its name is left | `violated` (`SecondRunFixesNothing`) |
| A fixed declaration counts as a carrier, so a declaration and the type it returns never go together | `violated` (`TakenOutForAnEarlierReason`, a lemma). With the lemma and `FixedTogether` removed, `violated` (`SecondRunFixesNothing`) at `--depth 8` |
| Settling stops while a value of a const set is still held by a sibling that keeps its name | `violated` (`SecondRunFixesNothing`) |
| Claiming names stops while a loser that was never released is free to claim | `violated` (`Honest`, a lemma). Without the lemmas, `violated` (`SecondRunKeepsLosers`) at `--depth 8` |
| Claiming names stops while two standing fixes clash | `violated` (`NoClashWhenDone`, a lemma). Without it, `violated` (`AppliedFixesNeverShareAName`) |
| A released loser that loses again is released again | `violated` (`ReleasedAtMostOnce`) at `--depth 13`, the shortest trace. Under `--engine induction`, `unknown_cti` (`ReleasedAtMostOnce`), since the base case runs to depth 8 |
| `strict` keeps `loose`'s quantifier over configurations | `reachable_failed` (`StrictReadsTheDefault`) |
| `strict` reports under `loose` | `violated` (`LooseIgnoresTheDefault`) |
| `strict` drops the reports `loose` makes | `violated` (`StrictReportsWhatLooseReports`) |
| `rules.unused: off` still reports | `reachable_failed` (`RestatingSilentUnderOff`) |
| An ignore covering `unused` answers its own unused report | `violated` (`NeverExemptsItself`) |
| A bare ignore on a declaration answers a sibling's unused report | `reachable_failed` (`BareSiblingDoesNotAnswer`) |
| A bare file-level ignore does not answer another's unused report | `reachable_failed` (`BareFileIgnoreAnswers`) |
| An ignore that answers another's report is still called unused | `reachable_failed` (`BareFileIgnoreAnswers`) |
| A file-level ignore covering `unused` does not answer a declaration's ignore | `reachable_failed` (`FileIgnoreAnswersDecl`) |
| A file-level ignore that answers a declaration's ignore is still called unused | `reachable_failed` (`FileIgnoreAnswersDecl`) |
| A file-level ignore covering `unused` is used even with nothing to answer | `reachable_failed` (`FileIgnoreWithNothingToAnswerReported`) |
| A file-level ignore answers the report of I and not the report of J | `violated` (`IgnoresJudgedSymmetrically`) |
| I's answer quiets J's report on one side only | `violated` (`IgnoresJudgedSymmetrically`) |
| Two ignores that answer each other do not count as answers, so a group cannot exempt one another | `violated` (`MutualAnswersAreBothUsed`) |
| `strict` does not count answering another ignore's report as a use | `violated` (`LooseAndStrictAgree`) |
| `shrink` keeps no ignore of a member used only behind a build constraint, as before #165 | `violated` (`OnePassesEvery`) |
| `shrink` keeps no ignore of a member whose only use outside is an escape, satisfaction, exposure or pairing behind the constraint, as before #171 | `violated` (`OnePassesEvery`, `InIgnoresHowTheConstrainedFileUses`) |
| `shrink` keeps such an ignore for any kind of declaration, despite a use an unconstrained file spells, or where no constrained file reaches the package (three controls) | `violated` (`NonMemberJudgedAlike`, `FreeSpellingJudgedAlike`, `UnreachedJudgedAlike`), one each |
| `shrink` keeps the ignore of a declaration other than a member where a constrained file makes an escape and spells nothing | `violated` (`InIgnoresHowTheConstrainedFileUses`, `NonMemberJudgedAlike`, `FreeSpellingJudgedAlike`) |
| `shrink` reads a name a constrained external test writes as a use, in the run without the file as before, or in the run with it | `violated` (`ExternalTestNameIsNoUseInEither`, `OnePassesEvery`, `NonMemberJudgedAlike`), each |
| The analyzer keeps no `boundary` ignore whose only crossing is in a build-excluded file, as before #168 | `violated` (`OnePassesEvery`) |
| The analyzer keeps a field's `boundary` ignore only where the excluded file names the field, so an unkeyed literal's crossing is missed, as before #172 | `violated` (`OnePassesEvery`) |
| The analyzer keeps a field's `boundary` ignore only where the excluded file writes its struct or another direct type name, so an unkeyed literal inside `Items{{1}}` is missed, as before #414 | `violated` (`OnePassesEvery`) |
| The analyzer keeps such an ignore for the other rule, or keeps a `boundary` or `surplus` ignore whatever the excluded file writes (three controls) | `violated` (`OtherIsConfigurationFree`, `BoundaryAgreesWithoutNames`, `SurplusAgreesWithoutNames`), one each |
| The analyzer keeps a `boundary` ignore for a type name written beside any declaration rather than a field | `violated` (`TypeNamesMatterOnlyForAField`) |
| `rules.boundary: off` is wired into `surplus` as well | `violated` (`SurplusIgnoresBoundaryOff`); with the invariant removed, `reachable_failed` (`SurplusFiresWhileBoundaryOff`) |
| `rules.boundary: off` is wired into `qualify` as well | `violated` (`QualifyIgnoresBoundaryOff`); with the invariant removed, `reachable_failed` (`QualifyFiresWhileBoundaryOff`) |
| An empty `filter.only` matches nothing rather than placing no restriction | `reachable_failed` (`NoListsAdmitsAFileMatchingNothing`) |
| `filter.omit` is ignored once `filter.only` is set | `violated` (`OrderDoesNotMatter`, `AnotherOnlyPatternNeverRejects`) |
| `filter.only` is ignored once `filter.omit` is set | `violated` (`OrderDoesNotMatter`, `AnotherOnlyPatternNeverRejects`) |
| Run after `filter.omit`, `filter.only` admits every file it matches rather than narrowing what `omit` left | `violated` (`OrderDoesNotMatter`; with the change in the stage def, also `EachStageKeepsASubset`) |
| `filter.omit` removes a file only when it matches every listed pattern | `violated` (`AnotherOmitPatternNeverAdmits`) |
| `filter.only` admits a file only when it matches every listed pattern | `violated` (`AnotherOnlyPatternNeverRejects`) |
| The nearest config file wins outright, rather than the nearest one that states the key | `violated` (`SilentLevelIsTransparent`) |
| Outer outranks Mid when Near is silent | `violated` (`SilentLevelIsTransparent`) |
| A level that states `never` is read as unstated | `violated` (`StatedNearIgnoresTheLevelsAbove`) |
| The source skips a level that states `never`, while the value does not | `violated` (`ValueComesFromItsSource`) |
| A `vocabulary` namespace stated nowhere takes the other namespace's word | `violated` (`NamespaceANeverReadsB`) |
| `vocabulary` is replaced by the nearer map rather than merged | `violated` (`NamespaceANeverReadsB`) |
| `omit` is replaced down the chain rather than unioned | `violated` (`MonotoneDown`) |
| `only` is unioned down the chain rather than intersected | `violated` (`MonotoneDown`) |
| The filter report fires whenever a package reads nothing | `violated` (`WarnedOnlyWhereTheOuterOnlyDropsWhatTheNearerKeeps`) |
| The filter report counts a file an `omit` removes as cancelled by an `only` above | `violated` (`WarnedOnlyWhereTheOuterOnlyDropsWhatTheNearerKeeps`) |
| The filter report fires while the package still reads another file | `reachable_failed` (`CancelledBesideAReadFileStaysQuiet`) |
| The filter report blames the nearest `only` for the files it narrows itself | `violated` (`WarnedOnlyWhereTheOuterOnlyDropsWhatTheNearerKeeps`) |
| The file level does not reach a package-level declaration | `reachable_failed` (`FileDirBeatsConfig`). In `boundary_fix.fsl`, the scope-model diff in `verify.sh` |
| A `private` block directive is ignored | `reachable_failed` (`BlockDirBitesOnPkg`) |
| The test that withholds the boundary fix skips one level: the declaration, the block, the containing type, the block behind a member's type, or the file (five controls) | `violated` (`FixKeepsEveryDirectiveBound`; for the declaration, `InsertedDirectiveBinds`) |
| The boundary fix is offered where nothing crosses | `violated` (`InsertedDirectiveBinds`) |
| `qualify` is gated on `rules.surplus` being on, or being off | `violated` (`QualifyIgnoresSurplusOff`); with the invariant removed, `reachable_failed` (`NamingRuleAloneStillReports`, `QualifyFiresWhileSurplusOn`) |
| `surplus` is gated on the naming rule | `reachable_failed` (`SurplusFiresWhileBoundaryOff`) |
| `qualify` is gated on `rules.boundary: off` except under `always` | `violated` (`QualifyIgnoresBoundaryOff`) |
| With `rules.boundary: off`, `surplus` skips a directive used in its own namespace | `violated` (`SurplusIgnoresBoundaryOff`) |
| With `rules.surplus: off`, `boundary` needs a pass that saw every file | `violated` (`BoundaryIgnoresSurplusOff`) |
| With `rules.surplus: off`, `qualify` needs a second namespace | `violated` (`QualifyIgnoresSurplusOff`) |
| With `rules.naming.fix` on, `qualify` reports only what the rename can fix | `violated` (`ReportIgnoresTheFixSwitch`) |
| `fixable()` reads `rules.naming.fix` for a method filed away from its type | `violated` (`FixableIgnoresTheFixSwitch`) |
| `rules.naming.exported` also turns the rule on under `never` | `violated` (`RequirementIgnoresExportedNames`) |
| `never` still names a method filed away from its type | `violated` (`NeverFiringImpliesOnDemandFiring`) |
| `ondemand` names the core once a second namespace exists | `violated` (`OnDemandFiringImpliesAlwaysFiring`) |
| `rules.naming.exported` switches the rule to exported names only | `violated` (`ExportedNamesOnlyWiden`) |
| `ondemand` counts only the non-test files for a test declaration too, as before [#443](https://github.com/mpyw/declscope/issues/443) | `violated` (`TestDeclarationIgnoresNonTestCount`) |
| `ondemand` counts the test files for a non-test declaration too | `violated` (`NonTestDeclarationIgnoresTestFiles`) |
| `filter.only` or `filter.omit` skips one of its three patterns (six controls, one per list and pattern) | `reachable_failed` |
| One `vocabulary` namespace ignores the value from above | `violated` (`SilentVocabularyLevelIsTransparent`) |
| The rename guard withholds on any import, or on any other declaration, not only one that binds the new name | `reachable_failed` (`RenameUnderImportOther`, `RenameUnderOtherDeclarationOther`) |
| The rename no longer requires the reference to resolve to the declaration first | `violated` (`RenameKeepsReferenceWhereItWas`) |
| A value of a used type is not dropped with it, or a value outside the set is | `reachable_failed` (`SetDroppedWithType`) |
| An ignore answers a sibling that silenced something, and so has no report | `reachable_failed` (`NothingToAnswerLeavesIgnoreReported`) |
| `rules.unused: off` still reports a file-level ignore | `reachable_failed` (`OffSilencesTheFileIgnore`) |

Three habits keep those controls sharp. **Record the report.** A spec whose only
action assigns the whole state at once cannot carry an invariant that any state
could break: every property over the resulting `def`s is a tautology, and
`--engine induction` buys nothing over `check`. Recording what the code *does* —
`reported`, `bound`, `fixed` — puts the guards that produce it under
the invariant, which is where a guard has to be for its deletion to be noticed.
**Pin every other reason.** A reachable
named for one distinction must fix the variables that could satisfy it for
another reason — `ExportedSilentByDefault` pins the kind, the namespace, the core
flag, the mode and the prefix, so exportedness is the only thing left doing the
work. **Prefer a witness to a restatement.** An invariant that re-spells the
definition it guards pins that definition but proves nothing about behaviour;
`TypeDirectiveReachesOnlyMembers` instead compares the scope with the type's
directive changed, which a leaking semantics cannot satisfy.

A change here that makes every check pass unconditionally has stopped the check
discriminating.
