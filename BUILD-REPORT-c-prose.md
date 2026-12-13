# C-prose build report

Implemented `VARIANT=C-prose` as counted way C plus a verbatim `skill` field in declare, fill and repair calls. The mapping is `http` to `http-features`, `saga` to `sagas`, `consumer` to `consumers`, and `projection` to `projections`. Other kinds omit the field. All five B+ skills are embedded in the driver, including `missing-contract`.

The job sentences, answer schemas, budgets, checks and record structures are unchanged. Existing variants keep their behavior.

## Files changed

Paths are relative to `/Users/fernando.camargo/_dev/contracts-experiment-c-prose`.

| File | Change |
| --- | --- |
| `checkout/arms/c/driver/drive.go` | Accept C-prose and attach the matching skill in the shared call input builder. |
| `checkout/arms/c/driver/knowledge.go` | Embed the skill directory and select the skill by folder kind. |
| `checkout/arms/c/driver/skills/consumers/SKILL.md` | Copy the B+ consumer skill byte for byte. |
| `checkout/arms/c/driver/skills/http-features/SKILL.md` | Copy the B+ HTTP skill byte for byte. |
| `checkout/arms/c/driver/skills/missing-contract/SKILL.md` | Copy the B+ missing-contract skill byte for byte. |
| `checkout/arms/c/driver/skills/projections/SKILL.md` | Copy the B+ projection skill byte for byte. |
| `checkout/arms/c/driver/skills/sagas/SKILL.md` | Copy the B+ saga skill byte for byte. |
| `checkout/arms/c/driver/skills_test.go` | Test embedded skill parity, variant acceptance, and captured declare, fill and repair requests for every mapped kind and unmatched kinds. Compare C-prose with C after removing only the skill field, including equality of the answer schemas. |
| `checkout/arms/c/README.md` | Document the variant and embedded skills. |
| `BUILD-REPORT-c-prose.md` | Record the changes and validation. |

## Validation

Go commands ran from `checkout/arms/c` with the requested environment:

```sh
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-c-prose/.build-cprose/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-c-prose/.build-cprose/tmp
```

- `go test ./driver -run 'Test(EmbeddedSkillsAreByteForByte|ProseCallsAddOnlyTheMatchingSkill|ProseVariantIsAccepted)$' -count=1` — PASS; driver tests completed in 0.676 seconds.
- `go test ./...` — PASS; driver tests completed in 205.846 seconds; the drive and interpret commands have no test files.
- `go vet ./...` — PASS; exit status 0.
- `git diff --check` (from the worktree root) — PASS; exit status 0.

Request tests use a stub transport. No model or Ollama was started, and no live inference was tested. No commit was made.
