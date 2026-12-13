Replaced `TestTheSkillsAreTheReferencesParts` with `TestTheSkillsAreDigestsOfTheReference` in `checkout/arms/b/plus/contractcheck/main_test.go:89`. The only code change is in that file. No commit was made.

**1. The test and what it proves**

- Exactly five `*/SKILL.md` files must exist.
- Each skill must cite at least one `Part n`. Every cited part must have an actual `## Part n.` heading in `REFERENCE.md`; a mention elsewhere is insufficient.
- Every backticked name must occur in the reference, in that skill's explicitly named example's `contracts.go` or `feature.json`, or name an existing repository path. Identifier boundaries prevent a fragment such as `andle` from matching `Handle`.
- Explicit angle-bracket placeholders, such as `Step<Operation>`, match the reference's corresponding generic or concrete names. Other identifiers require literal evidence.
- Concrete paths are checked even when the reference already mentions them. Short example names are resolved under `checkout/arms/b/features/`, using the example table in the reference. Paths must stay within the repository and exist. Generic filenames such as `REQUEST.md` remain reference vocabulary: an instruction to create a file does not require that file to exist already.
- Vocabulary findings include the skill path and line. Example evidence comes only from examples that the individual skill names, rather than every example in the repository.

The test comment preserves the intent, "No skill may teach what the reference does not," and explains that commit `1047f66` made the skills digests, so word-for-word comparison no longer applies. These checks establish vocabulary and source traceability; they cannot prove semantic equivalence of free-form prose.

**2. Commands, results, and fault demonstration**

All Go commands used these environment values:

```sh
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-skills/.build-skills/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-skills/.build-skills/tmp
```

| Command | Result |
|---|---|
| `go test ./checkout/arms/b/plus/contractcheck/ -count=1` before the change | Exit 1: the old test rejected all five digests. |
| `go test ./checkout/arms/b/plus/contractcheck/ -count=1` after the change | Exit 1, only for the three names listed below. |
| `go test ./checkout/arms/b/plus/contractcheck/ -count=1 -v` | The existing linter tests, example test, and four other skill subtests passed; only the saga vocabulary failed. |
| `go vet ./checkout/arms/b/plus/contractcheck/` | Exit 0. |
| `git diff --check` | Exit 0. |

For the required fault demonstration, a temporary copy of the consumer skill was created at `.build-skills/tmp/skill-fault-vy5jjm6d/consumers/SKILL.md`. Its added line 26 was:

```markdown
Use `NeverDocumentedContract` for every delivery.
```

Only during this check, the test's consumer input was redirected to that copy, keeping the count at five. The original skill was not edited. This command exited 1:

```sh
go test ./checkout/arms/b/plus/contractcheck/ -run '^TestTheSkillsAreDigestsOfTheReference/consumers$' -count=1 -v
```

The diagnostic identified the temporary copy's line 26 and reported `name "NeverDocumentedContract" is absent from REFERENCE.md and this skill's examples`. The copy was deleted and the test restored before the final package test and vet.

Additional temporary-copy checks used the same consumer subtest, with `-count=1`. All produced the expected result:

| Input on the copy | Expected and observed result |
|---|---|
| `andle`, a fragment of `Handle` | Exit 1: unsupported name. |
| `currency.MatchString`, found only in the HTTP example | Exit 1: unsupported in the consumer's sources. |
| `Part 99` | Exit 1: no reference heading. |
| No `Part n` citation | Exit 1: missing citation. |
| `checkout/arms/b/features/does-not-exist` | Exit 1: missing path. |
| `/etc/hosts` | Exit 1: outside the repository. |
| `event.ID`, found in the consumer's own example | Exit 0. |
| `Step<Operation>` and `Undo<Operation>` | Exit 0. |
| `go.mod`, an existing repository-root file | Exit 0. |

A separate temporary copy was appended before the skill-count guard. `go test ./checkout/arms/b/plus/contractcheck/ -run '^TestTheSkillsAreDigestsOfTheReference$' -count=1` exited 1 with `6 skills, want 5`. All temporary copies were removed and all temporary test edits restored.

Validation was limited to this package and the temporary-copy checks; the feature-generation workflow was not run.

**3. Names without reference or example evidence**

| Name | Skill | Line |
|---|---|---|
| `x` | `checkout/arms/b/plus/.opencode/skills/sagas/SKILL.md` | 10 |
| `StepX` | `checkout/arms/b/plus/.opencode/skills/sagas/SKILL.md` | 10 |
| `UndoX` | `checkout/arms/b/plus/.opencode/skills/sagas/SKILL.md` | 10 |

The line reads: "Each step `x` needs `StepX`, and `UndoX` when it has `"undo": true`." None of those three identifiers occurs as a name in the reference or the `place-order` example. The reference instead documents `Step<Name>` and `Undo<Name>` (lines 495 and 505), plus concrete names such as `StepReserve` and `UndoReserve`. The check does not silently translate the skill's `x`/`X` shorthand into that notation. The skill was left unchanged, as required.

**4. Suggested replacement for protocol line 197**

In `/Users/fernando.camargo/_dev/new-architecture/research/article-3-harness/experiment/protocol.md`, replace line 197 with:

> - Five skills, each a digest of a part of `REFERENCE.md`. A test checks that there are five, that each cites a part that exists, that every backticked name is supported by the reference or that skill's named examples (including explicit placeholder forms) or names an existing repository path, and that every concrete path exists.

The protocol was not edited.
