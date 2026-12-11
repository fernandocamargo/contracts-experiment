---
name: missing-contract
description: Use when the task needs something that no contract covers (a goroutine, a timer, an HTTP client, a signature, a retry loop): write REQUEST.md, and no plumbing.
---

A digest of `checkout/arms/b/REFERENCE.md` Part 6. The full text is there.

The contracts are a closed vocabulary. You do not add contracts, and you do not write plumbing.

1. Stop. Do not write the plumbing in `contracts.go`.
2. Write `REQUEST.md` in the feature's folder, with these sections: `# Request for a contract`, `## The need` (quote the task), `## Why no contract fits` (the contracts you checked), `## The decision the contract asks for`, `## The proposed signature`, `## What the build must guarantee around it`.
3. Write the parts of the feature that the contracts already cover.
4. Stop, and report that the feature waits for the contract.
