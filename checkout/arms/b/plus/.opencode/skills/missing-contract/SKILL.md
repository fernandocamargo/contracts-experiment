---
name: missing-contract
description: When no contract fits the task: write REQUEST.md with its sections, and no plumbing.
---

*Part 6 of checkout/arms/b/REFERENCE.md, for loading on demand. Read Part 1 of the reference first.*

## Part 6. When no contract fits

The contracts are a closed vocabulary. The team adds a contract when a need is new. **You do not add contracts, and you do not write plumbing.**

When the task needs something that no contract in this reference covers, do these steps:

1. Stop. Do not write the plumbing in `contracts.go`. Examples: a goroutine, a timer, an HTTP client, a signature, a loop that retries.
2. Write `REQUEST.md` in the feature's folder, with these sections:

   ```markdown
   # Request for a contract

   ## The need
   What the feature must do that no contract covers. Quote the task.

   ## Why no contract fits
   The contracts you checked, and why each one does not fit.

   ## The decision the contract asks for
   The one decision that the feature makes. The build does everything else.

   ## The proposed signature
   func Name(...) ...

   ## What the build must guarantee around it
   The plumbing that the team writes once: timing, retries, storage, order.
   ```

3. Write the parts of the feature that the contracts already cover.
4. Stop and report that the feature waits for the contract.

A human reads the request, adds the contract to the build and to this reference, and gives the task back to you.
