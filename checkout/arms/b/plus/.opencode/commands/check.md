---
description: Run the generator, the compiler, go vet, contractcheck and the race tests; fix any failures.
---

Run `./checkout/arms/b/plus/scripts/check.sh` and inspect the output.
If any check fails, fix every reported error in `contracts.go` (or write `REQUEST.md` when no contract fits) without modifying protected files, then re-run `./checkout/arms/b/plus/scripts/check.sh` until it prints `ALL CHECKS PASSED`.
