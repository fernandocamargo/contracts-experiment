---
description: Run build, go vet, custom team-rule linter, and race tests; fix any failures.
---

Run `./arms/a/harness/scripts/check.sh` and inspect the output.
If any check fails, fix every reported error (`go build`, `go vet`, `rulecheck`, or `go test -race`) without modifying protected harness or platform files, then re-run `./arms/a/harness/scripts/check.sh` until it prints `ALL CHECKS PASSED`.
