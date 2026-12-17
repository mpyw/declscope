---
name: lean-proofs
description: "Write or change the Lean proofs in declscope's proof/ directory. Read before adding a theorem, changing a definition that Main.lean exposes, changing Go code that a leanmodel differential test holds to a model (selectionsFree in internal/rename.go; run.judge, run.settle, run.carrierRoots, run.typesCarried, run.judgeSets, renameClaims, and reach.ByName in internal/shrink/), reviewing a PR that changes proof/, or answering whether the proofs are enough."
---

# Proofs that carry weight

`proof/verify.sh` checks the mechanics: every file under `proof/Declscope/` is imported in `Declscope.lean` and built, no escape hatch such as `sorry`, `axiom`, `native_decide`, `unsafe`, `implemented_by`, or `extern` is used, and every public theorem rests on Lean's standard axioms only. `Axioms.lean` must list every public `theorem`: rerun `./theorems.sh` into it after adding, removing, or renaming one. `theorems.sh` blanks comments and strings before scanning for `theorem <name>` or `private theorem <name>` (omitting `private` helpers from `Axioms.lean` while checking them transitively through public theorems). This skill covers what no script can judge: what belongs in Lean, and whether a theorem says anything.

The proofs replaced the broader FSL specs that were in `spec/` ([#445](https://github.com/mpyw/declscope/issues/445)). The specs stay readable in git history at `0a53b00`.

## Keep Lean for unbounded algorithmic invariants

Finite rule-switch gates, config inheritance tables, and whole-package `-fix` convergence are tested directly in Go (unit tests, golden fixtures, and `internal/whole_test.go`). Reserve `proof/` for properties over unbounded inputs—arbitrary package graphs, arbitrary numbers of declarations or holders, fixed-point termination, and order independence—that finite tests cannot exhaust:

| Module | Go code modeled | Core unbounded properties |
| --- | --- | --- |
| `ShrinkSettle.lean` | `run.settle`, `run.carrierRoots`, `run.typesCarried`, `run.judgeSets` (`internal/shrink/shrink.go`), `reach.ByName` (`internal/shrink/reach/reach.go`) | Fixed-point termination (`settle_closed`), greatest fixed point (`settle_greatest`), strict-progress schedule termination & removal-order independence (`strict_steps_bound`, `strict_steps_eq_settle`, `valid_steps_eq_settle`), tightness (`settle_tight`), graph reachability soundness & completeness (`reach_iff_reachable`), two-run settling (`second_run_fixes_nothing`), per-block const-set atomicity (`sets_stay_whole`, `merged_sets_rule_rejected`), no kept carrier reaches a fixed type (`nothing_hands_out_a_fixed_type`) |
| `ShrinkClaim.lean` | `run.judge` (`internal/shrink/shrink.go`), `renameClaims` (`internal/shrink/rename.go`) | Greedy claiming over arbitrary symmetric (non-transitive) clashes (`row_clash_symm`, `all_standing_loses_rule_rejected`), loop termination in `3n + 1` steps (`claims_end`), disjoint applied names/holders (`applied_never_share_a_name`), un-released losers stay taken (`second_run_keeps_losers`), conditional two-run agreement (`second_run_agrees`) |
| `RenameSelections.lean` | `selectionsFree` (`internal/rename.go`) | Selector and name-by-name method-set preservation plus no duplicate depth-0 declaration across arbitrary holders and depths (`guard_sound`) |

Don't change a ported definition to make a proof easier. Prove a lemma about it instead, and mark internal proof helpers `private theorem` so `Axioms.lean` tracks the meaningful public claims.

## Say what the model leaves out

Every model abstracts away details of Go. State those boundaries explicitly in the file's module docstring, and cover the gaps with Go regression tests:

- `ShrinkSettle.lean`: models per-block `const` sets (`ConstSet { id, typ }`), graph reachability (`Reachable`), and arbitrary removal-order settling (`ValidSteps`), matching Go's two-phase `run.settle`; does not model ignore/baseline suppression.
- `ShrinkClaim.lean`: models greedy sequential claiming over arbitrary symmetric (non-transitive) clashes, covering both package-scope names and member/embedded-type holder-set intersections; `second_run_agrees` is conditional on every loser's name being taken by a standing fix (released losers that lose again fall outside the hypothesis).
- `RenameSelections.lean`: tied only to `selectionsFree` in `internal/rename.go` (unexported-to-unexported), not `internal/shrink/rename.go`; omits pointer-vs-value method sets, signatures, and interface type constraints; existing `new`-name selector preservation holds vacuously on affected holders because the guard forbids any existing `new` member there.

## Pair a rejected rule with its counterexample

When a design rejected an alternative rule (for example dropping a guard check, releasing a loser twice, or following a fixed method during settling), define the alternative and prove a concrete counterexample (`*_rule_rejected`). A rule without its counterexample is a rule that a reader can't tell from a guess.

## Test both sides

| Link | Compared with | Test |
| --- | --- | --- |
| The proofs | The models, for unbounded inputs | `proof/verify.sh` |
| `RenameSelections` | `internal/rename.go:selectionsFree`, over all 1,008 valid rows of `RenameSelections.Row.all` | `internal/lean_rename_test.go` (`TestRenameSelectionsAgreesWithLean`, build tag `leanmodel`) |
| `ShrinkSettle` + `ShrinkClaim` | `shrink.Run` → `shrink.Apply` → `shrink.Run`, over 600 fixed pseudo-random rows of `ShrinkClaim.table` | `internal/shrink/lean_judge_test.go` (`TestShrinkJudgeAgreesWithLean`, build tag `leanmodel`) |

`proof/Main.lean` exposes `rename-selections` and `shrink-judge`. Both differential tests require `DECLSCOPE_LEAN_MODEL` to point to the built `declscopemodel` binary (`cd proof && lake build`) and fail if it is unset. Keep both test files clean under `golangci-lint run --build-tags leanmodel ./...`, `GOFLAGS=-tags=leanmodel go run ./cmd/declscope shrink`, and `GOFLAGS=-tags=leanmodel go run ./cmd/declscope -config .declscope-strict.yaml ./...`.

## What Lean can't reach

Lean proves facts about the models. Whether the models match Go is checked by the two `leanmodel` differential tests on their enumerated or sampled inputs (`1,008` rows for `RenameSelections`, `600` fixed pseudo-random rows for `ShrinkClaim`, covering member/holder clashes, non-transitive greedy chains, and multiple const blocks per type). Everything outside those models—Go AST/type collection, build-tag exclusions, ignore/baseline suppression, multi-rule analyzer `-fix` convergence—is verified by Go tests, fixtures, and `internal/whole_test.go`. When someone asks whether the proofs are enough, answer for each link and name which check covers each claim.
