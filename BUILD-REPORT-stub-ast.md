# Stub AST build report

Implemented on branch `stub-ast`, without committing.

Files changed:

| File | Change |
| --- | --- |
| `checkout/arms/b/cmd/generate/slots.go` | Adds each vocabulary entry's existing stub body as `stub` in the `-slots` manifest. |
| `checkout/arms/b/cmd/generate/slots_test.go` | Checks the manifest's required and optional stub bodies. |
| `checkout/arms/b/cmd/generate/generate_test.go` | Checks that manifest bodies match the actual generated saga functions. |
| `checkout/arms/b/plus/contractcheck/main.go` | Loads generated stub metadata once per check and reports matching contracts as B07. |
| `checkout/arms/b/plus/contractcheck/stubs.go` | Reads the generator manifest and compares normalized syntax trees. |
| `checkout/arms/b/plus/contractcheck/main_test.go` | Gives two existing resource fixtures valid routes for manifest generation. |
| `checkout/arms/b/plus/contractcheck/stubs_test.go` | Adds stub, default, exclusion, diagnostic, and generator-error regression cases. |
| `checkout/arms/b/plus/scripts/check.sh` | Removes the phrase search; the existing contractcheck invocation now finds stubs. The empty-folder/REQUEST.md check is unchanged. |
| `BUILD-REPORT-stub-ast.md` | This report. |

`checkout/runner/score.py` was read. It contains no stub phrase search, so it was not changed.

The checker runs the generator's `-slots` mode once for the feature folders, using absolute folder paths. It parses each required slot's supplied body with `go/ast`. For each top-level contract function in the feature's non-test, non-generated Go files, it compares an AST representation that excludes source positions, comments, and identifier object bindings. Literal messages passed to `errors.New` are normalized, so changing the placeholder message cannot evade the check. Other syntax must match the generator body. Helpers and methods are not contracts. REQUEST.md folders remain exempt from stub detection.

The finding retains the old message and FIX text, with the linter's usual location and rule prefix:

```text
file:line:column: [B07] a contract is still a stub ('not decided yet') | FIX: write its decision (REFERENCE.md).
```

There is a necessary interpretation choice in the brief: finished examples use the exact generated `return nil` bodies in Validate and Authorize, and `return input` in Same. Rejecting every matching body would contradict the requirement that those examples pass. Required generated bodies consisting of one return of a single identifier are therefore treated as valid no-op/identity decisions. Optional slots are also exempt, whether omitted or explicitly retaining their default, as described in REFERENCE.md Part 2.11. All other required generated bodies are compared, including the zero-value stubs for Identify, Order, Begin, and Project. This exception was chosen without a clarification response.

Validation ran from the worktree root. Every Go command used:

```sh
GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-stub/.build-stub/gocache
TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-stub/.build-stub/tmp
```

Later build and final verification commands additionally used `GOMODCACHE=/Users/fernando.camargo/_dev/contracts-experiment-stub/.build-stub/gomodcache`, keeping Go's module metadata writes inside the worktree after an initial standalone build reported a denied write to the default module cache. That build still exited successfully; the build with the local module cache also passed.

| Command | Result |
| --- | --- |
| `go test ./checkout/arms/b/cmd/generate ./checkout/arms/b/plus/contractcheck` | Passed before and after the initial change. |
| `go test -race -count=1 ./checkout/arms/b/cmd/generate ./checkout/arms/b/plus/contractcheck ./checkout/arms/b/features/...` | Passed on the final implementation, including the nine examples' available tests. |
| `go vet ./checkout/arms/b/cmd/generate ./checkout/arms/b/plus/contractcheck` | Passed on the final implementation. |
| `go generate ./checkout/arms/b/features` | Passed before and after the generator change. Both runs' stdout and stderr were empty and matched byte for byte. |
| `cmp .build-stub/generate-before.stdout .build-stub/generate-after.stdout` | Passed. |
| `cmp .build-stub/generate-before.stderr .build-stub/generate-after.stderr` | Passed. |
| Python SHA-256 comparison of `.build-stub/generate-before.json` against the generated files | All nine example `zz_generated.go` files and the service wiring were unchanged byte for byte. |
| `go run ./checkout/arms/b/plus/contractcheck checkout/arms/b/features` | Passed with no findings after the initial change. |
| `go build -o .build-stub/contractcheck ./checkout/arms/b/plus/contractcheck` followed by `.build-stub/contractcheck checkout/arms/b/features` | Passed with no findings on the final implementation. |
| `bash -n checkout/arms/b/plus/scripts/check.sh` | Passed. |
| `python3 .build-stub/check-script-smoke.py` | Passed four focused shell cases using the final compiled checker: changed-message stub fails, finished code with the old phrase in a helper/comment passes, an empty folder fails with the unchanged FIX text, and an empty REQUEST.md folder passes. Unrelated generate/build/vet/test commands were stubbed in this harness. |
| `git diff --check` | Passed. |

Regression coverage includes unchanged error placeholders, changed literal messages, changed formatting/comments, all error-placeholder contract shapes, required zero-value stub bodies, finished bodies, helper/comment false positives, the feature-specific contract set, methods, additional source files, generated/test-file exclusions, optional defaults both retained and omitted, REQUEST.md, the exact message/FIX text, manifest failures, and the nine examples.

Gaps and operational limits:

- The no-op/identity exception above is unavoidable if the existing finished examples must pass; syntax alone cannot distinguish an unfinished `return nil` from the same deliberate decision.
- This is a structural comparison, not a proof that a feature is complete. Bodies with additional statements or other structural changes can differ from the stub while still being unfinished.
- Direct checker execution now needs Go and the repository's module context to obtain the generator manifest. The existing check.sh workflow already has both.
- The unrestricted check.sh pipeline was not run: its `go build ./...` would traverse areas excluded by the brief. Changed packages, the nine examples, shell syntax, and the focused shell integration were verified separately.
- No prohibited directories were read, and the reference, skills, examples, and factory were not changed. No runtime service was started. Build caches, captured generation evidence, and the shell smoke harness remain under `.build-stub/` as untracked validation artifacts.
