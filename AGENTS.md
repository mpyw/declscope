# Repository instructions

declscope is a Go linter that enforces a `private` scope within a flat package. A namespace normally comes from a file name. A `shared` declaration can be used from other namespaces in the same package; a `private` declaration cannot. Read [the implementation notes](design/implementation.md) before changing a rule, a fix, configuration, `shrink`, or their tests. They record the evidence and rejected alternatives behind the current behavior. Read [the README](README.md) for the user-facing contract and [the Lean proofs](proof/Declscope/) for the formally verified core algorithms.

## Contracts to preserve

- Exportedness alone decides the analyzer's default scope: exported declarations are `shared`, unexported declarations are `private`. A directive can override either. The analyzer sees one package, so it must not infer whether an exported declaration is used by importers.
- `declscope shrink` is a separate, module-wide command. It judges exported declarations only where `internal/` limits possible importers. A report may survive uncertainty; an automatic fix must be withheld unless it is sound.
- Keep the default naming mode at `never` and `surplus` and `unused` at `strict` unless a change to that policy is deliberate and measured. Changes to these modes can add diagnostics to unchanged repositories. The repository checks itself with `.declscope-strict.yaml` through an explicit `-config`.
- A directive records the author's scope decision. A boundary fix must not overwrite a declaration's own scope directive. Suggested fixes must converge in one pass without creating new reports or breaking type checking.
- Keep the rule name shared between diagnostics, config, ignores, and baseline keys in `internal/rule`. Preserve the distinction between malformed directives and unused ones.

## Repository workflow

- `go test ./...` runs the Go tests. `mise x -- ./test_all.sh` runs the complete CI checks, including coverage, linting, dogfooding, and `shrink`. Use the latter when changing analyzer behavior or fixes.
- For documentation changes, run `mise run docs-build` or the equivalent site pipeline. The site is generated from `README.md` and `docs/`; generated `.site/` files are not committed.
- Keep `skills/` as the source of the distributed skills. `skills/skills.go` embeds it and `gh skill install` reads it. `declscope-authoring` is for writing code in a repository that runs declscope. `declscope-adoption` is for introducing declscope to a repository. Material that applies to both goes in authoring, and adoption links to it. Do not add them to this repository's agent skill discovery paths. But this repository runs declscope on itself, so read `skills/declscope-authoring/SKILL.md` before writing code here.
- Do not add `.declscope.yaml` or `.declscope-baseline.yaml` at the repository root. Config lookup would reach the `testdata` packages and change their expectations. Use `.declscope-strict.yaml` with `-config` for this repository.
- `proof/` holds Lean proofs of the unbounded shrink core algorithms (`ShrinkSettle` and `ShrinkClaim`). They replaced the broader FSL specs that were in `spec/` ([#445](https://github.com/mpyw/declscope/issues/445)), which stay readable in git history at `0a53b00`. `proof/verify.sh` checks them, and the `leanmodel` differential test in `internal/shrink/` holds the Go code to the models. Read `.agents/skills/lean-proofs/SKILL.md` before changing `proof/` or the Go code that test checks.
- `mutants/` holds known bugs as patches, and [mutpatch](https://github.com/mpyw/mutpatch) requires the `Check` of each to fail. CI runs all of them in shards. `mise x -- mutpatch --run REGEXP` runs a few locally. Those that build `proof/` need elan. `.mutpatch.yaml` says what each kind of check reads, so when a test starts to read other files, add them there. When a change moves the code of a mutant, make its patch again with the same bug. When a mutant is MISSED, add the test that catches it.
- Fixture packages in `testdata/src/` pin diagnostics and fixes. `internal/shrink/testdata/` contains whole test modules. Keep each fixture focused on the rule or behavior it proves.
