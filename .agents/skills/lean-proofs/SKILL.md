---
name: lean-proofs
description: "Write or change the Lean proofs in declscope's proof/ directory, or port an FSL spec from spec/ to Lean. Read before adding a theorem, changing a definition that Main.lean exposes, changing a Go gate that a leanmodel test holds to the model (qualifyFindingFires, qualifyFindingApplies, boundaryFindingFires, checkSurplus, bindAtScopeSite, boundaryFindingFixOffered, subsumedByReport, surplusNarrowedByTypeFix, the config resolve and File.Apply, Options.Skips, CancelledAbove, NearestOnly, judgeAtScopeSite, reportUnusedScopeSites, scopesiteRemovals.decide, reportUnusedIgnores, silencedByFileIgnore, computeSurplus, computeSurplusDeclarations), reviewing a PR that changes proof/, or answering whether the proofs are enough."
---

# Proofs that carry weight

`proof/verify.sh` checks the mechanics: every file is imported and built, no escape hatch such as `sorry`, `axiom`, `native_decide` or `implemented_by` is used, and every theorem rests on the standard axioms only. `Axioms.lean` must list every theorem: rerun `./theorems.sh` into it after adding one. `theorems.sh` lists each line that starts with `theorem <name>`, so never start a doc-comment line with that word. This skill covers what no script can judge, which is whether a theorem says anything.

The proofs replace `spec/*.fsl`, one spec at a time ([#445](https://github.com/mpyw/declscope/issues/445)). A ported spec stays in `spec/` until every spec is ported.

## Port the gate, and name the Go function

Each verdict in the model is a port of one Go function, named in its doc comment: `Naming.Input.fires` is `qualifyFindingFires`, `Naming.Input.applies` is `qualifyFindingApplies`, `BoundaryOff.Input.boundaryFires` is `boundaryFindingFires`, `BoundaryOff.Input.surplusFires` is `checkSurplus`, `Scope.Input.scope` is `bindAtScopeSite`, `Scope.Run.typeFixOffered` is `boundaryFindingFixOffered` on a type, `Scope.Run.memberGate` is `boundaryFindingFixOffered` and `subsumedByReport` on a member, `Scope.Run.narrowable` is `surplusNarrowedByTypeFix`, `Config.pick` and `Config.vocabulary` are `File.Apply` down the chain that `resolve` in `internal/config` reads, `Filter.Options.skips` and `cancelledAbove` are `Options.Skips` and `Options.CancelledAbove`, `Unused.Site.unused` is `judgeAtScopeSite` and `reportUnusedScopeSites`, `Unused.Removal.offered` and `Unused.Layout.offers` are `scopesiteRemovals.decide`, `UnusedIgnore.reported` is `reportUnusedIgnores` and `silencedByFileIgnore`, and `Surplus.looseFires`, `Surplus.strictFires` and `Surplus.Layout.fix` are `computeSurplus` and `computeSurplusDeclarations`. When the Go gate is spread over several call sites, extract it into one function first, so that the test can call the same function the analyzer calls. Don't change a ported definition to make a proof easier. Prove a lemma about it instead.

## Say what the model leaves out

The inputs are finite enums, and each stands for something richer in Go: `InName` for what `namespace.Contains` and the vocabulary answer, `manyNonTest` for a namespace count above one, `guardPasses` for all of `safeToRename`. Say so in the file's doc comment. A fact about the Go code that the model assumes, such as the count with the test files never being the smaller one (`Naming.Input.Valid`), is a stated hypothesis. Name what would check it.

## State claims for all inputs, not by example

FSL checked a claim on reachable states, and showed a firing with a `reachable` witness. In Lean state the claim for every input: an independence claim is an equality between the verdict and the verdict with one input changed (`nonTest_ignores_testFiles`), and a widening claim is an implication (`mode_widens`). Such a theorem needs no witness to be non-vacuous. The differential test shows that the verdicts fire.

Don't port a claim that restates the definition. When a verdict takes no input for a switch, its type already says it ignores the switch: the naming verdict reads neither `rules.boundary` nor `rules.surplus`, so no theorem says so, and `TestNamingAgreesWithLean` checks the Go side under every value of both.

## Pair a rejected rule with its counterexample

When the spec rejected a rule, define the rule and prove, on one concrete input, that it fails the theorem the current rule meets (`prefix_rule_rejected`, `nonTestCount_rule_rejected` for #443, `withTestsCount_rule_rejected`, `coupled_rule_rejected`). A rule without its counterexample is a rule that a reader can't tell from a guess.

## Test both sides

| Link | Compared with | Test |
| --- | --- | --- |
| The proofs | The model, for every input | `proof/verify.sh` |
| The model | The Go gates, on every input of the model's table that Go structures can hold | `internal/lean_*_test.go` (each in the namespace of what it tests, with the shared helpers in `internal/lean_test.go`) and `internal/config/leanmodel_test.go`, build tag `leanmodel`, through `declscopemodel` (`proof/Main.lean`). The config tests write each row as config files on disk and call `resolve`. The unused and surplus tests write each row as Go source and run the analyzer over it, one pass per variant of the package |

`Main.lean` prints the model's table, every input once. The Go test checks that it read the whole product, with no input twice, and writes each input as Go structures every way that can hold it: each kind of declaration, each switch the verdict must not read, each realization of a place of the namespace, the vocabulary included. An input no Go declaration holds, such as an exported `main`, is counted and logged, and a floor fails the test when a kind or a place of the namespace is never written. A missing model binary fails the test.

`scripts/controls.sh` seeds a bug that each check must catch: in the Go gates, in what `Main.lean` prints, and in the Lean port where a theorem pins it. A bug in the model that the proofs pin fails `lake build`, so seed the one the proofs hold for any value of, such as what `Main.lean` prints. Run controls one at a time in one tree, and check `git status` afterwards.

## What Lean can't reach

Lean proves facts about the model. Whether the model matches the gates is settled by the `leanmodel` tests, on the inputs they write. Whether the gates' inputs are right (the namespace counts in `internal/collect.go`, how the collector builds each declaration's chain of directives, the crossings, what `computeSurplus` can see) and how `report` composes the gates of one run are the subject of later steps of #445 and of the analyzer's own tests. When someone asks whether the proofs are enough, answer for each link, and say which one covers each claim.
