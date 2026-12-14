# Specification: way 0 and way C (#1467 to #1476)

*As decided: draft 2, 12 December 2026, from the committee (#1471 to #1474) and the author's decisions (#1476). The committee's record is [committee-way-c/synthesis.md](committee-way-c/synthesis.md). Draft 1 is in this file's git history. The protocol takes its parts from this draft.*

*Paths without a root are in the repository `contracts-experiment`. `B/` is `checkout/arms/b/`, `A/` is `arms/a/harness/`, and `R/` is `checkout/runner/`. A point that the inputs did not settle has the mark (suggested).*

## 1. Why two more ways

The author found two gaps in the design (#1467, #1468):

1. **No clean "yes or no".** Way B against way A changes two things at once: the center and the loop.
2. **The harness plays the traditional game.** Ways A, B and B+ all talk to the model in human language, through a chat agent. No way tests the thesis against that.

So the free end gets five ways:

| | Bare: one agent run | With a loop | Driven by the build |
|---|---|---|---|
| **Plain Go, no contracts** | **way 0** (new) | way A | none |
| **Contracts** | way B | way B+ | **way C** (new) |

| Comparison | What it shows |
|---|---|
| 0 against B | Contracts or not, with no help |
| A against B+ | Contracts or not, with the full loop (the core test, H9) |
| 0 against A | What the prose harness adds |
| B against B+ | What the contracts' harness adds (H10) |
| B+ against C | A chat agent or a driver, both around the contracts |
| A against C | The community's practice against the thesis in full |

Two notes go with the table:

- **0 against B is not one change.** Way B also gets the team's `feature.json`, the build's stubs and nine examples, against four. The article says so.
- **B+ against C changes a package:** slots, answers in a schema, and a splice. The diagnostics of section 4 separate them.

The empty cell is the place of Agentless (Xia et al., [arXiv 2407.01489](https://arxiv.org/abs/2407.01489)): the prior art for a pipeline with no agent decisions.

The author's rule (#1469): if the truth can destroy the idea, the truth should destroy it.

## 2. Way 0: plain Go, bare

Way 0 is way A's codebase without way A's harness: one OpenCode run, as in way B. Way A's designer (Gemini 4 Neon) approved the cut. The article names it "bare plain Go with libraries and documentation". Way 0 loses mechanisms, never facts.

**The workspace is an allowlist.** Way A's run copies the whole harness (`R/run.sh:108`), and its setup installs `AGENTS.md`, `.opencode/` and `rulecheck` (`A/scripts/setup-workspace.sh:15`, `:52-56`). Way 0's run copies only these paths:

| Path | What it is |
|---|---|
| `go.mod` | the module |
| `checkout/platform/` | the platform |
| `checkout/TEAM-RULES.md` | the 28 rules |
| `arms/a/harness/kit/` | the seven policy packages, with their tests |
| `arms/a/harness/KIT-API.md` | the kit's signatures, plus the map of the examples |
| `arms/a/harness/examples/` | `capture`, `ordersaga`, `patterns` and `webhook`, with their tests |
| `opencode.json` | written by the runner, as for bare way B |

Way 0 gets no other file of the harness: no `AGENTS.md`, no `.opencode/`, no `scripts/`, no `tools/` and no design documents.

**The map of the examples.** The table at `A/AGENTS.md:17-30` maps each rule group to its kit helper and its example. No other file of way 0 has it. The runner adds it to way 0's copy of `KIT-API.md`, word for word, under the heading of `A/AGENTS.md:13`. A test proves that (`2eea90c`). Way A's frozen files do not change (suggested). `KIT-API.md` and the team rules already hold most bans of `A/AGENTS.md:32-43`.

**The configuration** has bare way B's shape (`R/run.sh:72-93`):

- Edits and writes: the platform, the team rules, `arms/a/harness/**` and `opencode.json` get "deny".
- Shell: the same kind of guards as way B's (`R/run.sh:80-84`), for the same paths.
- Steps: `agents.build.steps`, the key that every way uses now (`R/run.sh:93`).
- No `instructions`, no plugin and no skills.
- No `compaction` and no `tool_output` settings. Way A tunes them as a part of its harness (`A/opencode.json:10-21`), and way B+ does too. Bare way B and way 0 keep OpenCode's defaults (way A's designer, [review](review-way-0-gemini.md)).

**The prompt** mirrors bare way B's (`R/run.sh:138-151`). It asks for no tests, because tests are way A's own gate (protocol, section 13).

```text
You work in a Go service. Write this feature.

<the task's text>

## In this repository

Write the feature in the folder arms/a/features/<name>/, as one Go package.
Read arms/a/harness/KIT-API.md and checkout/TEAM-RULES.md first, then the examples in arms/a/harness/examples/.
Do not edit checkout/platform/, checkout/TEAM-RULES.md or arms/a/harness/.
When you finish, run: go build ./... && go test ./arms/a/features/<name>/...

<the working instruction, the same for every run>
```

**The run:** `R/run.sh 0 <model> <task>` starts one `opencode run`, as for bare way B (`R/run.sh:171`), with 250 steps and 60 minutes.

## 3. Way C: the build drives

### 3.1 The rules of way C

1. **No chat loop.** The model does not explore files or call tools. The driver calls the model, and each call has one job and no memory.
2. **A schema holds every exchange.** Each call's input is one JSON document. Each answer is JSON that a schema constrains, through the `format` field of Ollama's `/api/chat`. The driver also checks each answer against the schema.
3. **The same knowledge as way B+.** The counted way C gets the reference's text as data, selected by code. So B+ against C changes the interface, not the knowledge.
4. **Each check result goes to one owner:** a slot, or a folder's declarations when the owner is not clear.
5. **The same limits:** the same model and task text, 250 model calls and 60 minutes. No part of way C knows a task or the hidden tests.
6. **No tests that the model writes for itself.** Way B+'s checks have none.

Rules 1 and 2 replace draft 1's "human language enters once". That claim is not true as built: the work order quotes the task, and the checks' messages are prose.

**The splice is part of way C's treatment.** The driver writes each answer into the file, so way C cannot make an edit error. The agents can. The article says so, and we report edit errors per way.

### 3.2 The stages

| # | Stage | Input | Output | Existing tool |
|---|---|---|---|---|
| 0 | Manifest | the task's folders (`R/run.sh:123-126`) and each `feature.json` | `manifest.json` | our generator, with a new flag `-slots` |
| 1 | Interpret, one call | the task's text and the manifest | `order.json` (section 3.4) | Ollama's `format`, a JSON Schema validator |
| 2 | Declare, one call for each folder | section 3.6 | the declarations schema (section 3.5) | `go/parser`, `golang.org/x/tools/imports`, then `go generate` |
| 3 | Fill, one call for each group | section 3.6 | the fill schema (section 3.5) | the same, then `go generate` |
| 4 | Check | the workspace | findings (section 3.7) | way B+'s six checks |
| 5 | Repair, one call for each owner | section 3.7 | the schema of the owner's stage | as stages 2 and 3 |
| 6 | Finish | none | `go generate`, then the record | the generator |

Stages 4 and 5 repeat. `go generate` runs after each change. The runner does not run it after the agent (`R/run.sh:200-201`).

### 3.3 The manifest

Draft 1 read the slots from the stubs. That fails for three reasons:

- The stub's types are empty structs (`B/cmd/generate/main.go:669`).
- The stub omits the optional contracts `Transient` and `Poison` (`main.go:671-673`).
- The vocabulary is not exported (`B/cmd/generate/vocabulary.go:12`, `:79`).

So the generator gets one new output: `go run ./cmd/generate -slots features` prints JSON. The generator is our code, so this is glue. For each folder, the manifest holds:

- `folder`, `kind` and `feature` (the `feature.json`, or `null` when the folder has none).
- `types`: each type that the build names, with its comment.
- `slots`: each contract in the vocabulary's order, with `name`, `signature`, `comment` and `optional`.
- `groups`: the slots that fill together.

**The groups:**

- **A saga:** `Begin`, every step, every undo and `Finish` fill in one call. Steps that run at the same moment must write different fields of `State` (`B/factory/saga.go:30-31`). Its `Validate`, `Authorize`, `Same` and `Transient` are groups of one.
- **Every other kind:** each slot is its own group, in the order of the pipeline (`B/REFERENCE.md:185-202`).
- **Between folders:** a projection comes before the route that reads its view (`B/REFERENCE.md:650`).

### 3.4 The work order

The interpretation comes from outside the framework (#1469). The interpreter is a command: `interpret <task.md> <manifest.json> > order.json`. Any program that writes a valid order can replace it. In the counted runs, it is one call to the same model.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "order.schema.json",
  "type": "object",
  "additionalProperties": false,
  "required": ["version", "folders"],
  "properties": {
    "version": { "const": 1 },
    "folders": {
      "type": "object",
      "minProperties": 1,
      "additionalProperties": {
        "oneOf": [{ "$ref": "#/$defs/ready" }, { "$ref": "#/$defs/request" }]
      }
    },
    "unassigned": { "$ref": "#/$defs/quotes" }
  },
  "$defs": {
    "quotes": { "type": "array", "items": { "type": "string", "minLength": 1 } },
    "ready": {
      "type": "object",
      "additionalProperties": false,
      "required": ["outcome", "declarations", "slots"],
      "properties": {
        "outcome": { "const": "ready" },
        "declarations": { "$ref": "#/$defs/quotes" },
        "slots": { "type": "object", "additionalProperties": { "$ref": "#/$defs/quotes" } }
      }
    },
    "request": {
      "type": "object",
      "additionalProperties": false,
      "required": ["outcome", "need", "why", "decision", "signature", "guarantees"],
      "properties": {
        "outcome": { "const": "request" },
        "need": { "$ref": "#/$defs/quotes" },
        "why": { "type": "string" },
        "decision": { "type": "string" },
        "signature": { "type": "string" },
        "guarantees": { "type": "string" }
      }
    }
  }
}
```

- **One section for each folder.** A task can own several folders (`R/run.sh:123-126`).
- **Quotes, verified.** Each quote is an exact part of the task's text. The driver drops a quote that is not, and counts it (#1520). One quote can go to several slots.
- **`declarations`** holds the quotes about the data's shape, for stage 2.
- **`unassigned` is the driver's.** The driver writes there the parts of the text that no quote covers. Stage 2 gets them, and their share is a measure. So nothing drops out without notice.
- **`request` excludes `ready`.** The request's five fields are the five sections of `B/REFERENCE.md:663-680`.
- **No typed rules.** They are a language of our own, and a second training gap.

**The schema that the model gets is narrower.** For each task, the driver closes the lists from the manifest:

1. `folders` gets one required key for each folder.
2. A folder with a `feature.json` allows only `ready`. Its `slots` has one required key for each slot, the optional ones included.
3. A folder with no `feature.json` allows only `request`.

So the model cannot invent a destination, and it does not choose the outcome.

**When the driver refuses an order,** it sends the same call again, with the failure as data. It refuses an answer that is not JSON, or that breaks the schema. The counted way C never uses the null order as a fallback (suggested: the committee did not agree).

**A quote that is not in the task (#1520).** Until pilot 2, the driver refused the whole order for it, and asked again. In pilot 2, `qwen3-coder:30b` filled the order with the manifest's slot signatures in 4 of 5 runs. The driver refused all 250 calls of each run, and the budget ended at this stage ([pilot-2.md](pilot-2.md)). The author chose to drop such quotes and count them, by the rule of the repeated helpers (#1490). Now the driver keeps the quotes that are in the task, and lists the others in the order's `dropped` field. The run's summary counts them (`dropped_quotes`). The text that no kept quote covers goes to `unassigned`, so its share shows the loss.

### 3.5 The answers' schemas

Draft 1's `{ body, imports }` cannot write a package-level declaration. The example needs one (`B/features/capture-payment/contracts.go:37`). Draft 2 gave the declarations as one Go string. The dry runs changed that (2026-12-13, #1480 to #1490, [way-c-dry-runs.md](way-c-dry-runs.md)): with a string field, the model answered with lists of names. So the schema holds the structure, and the driver writes the Go.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "declarations.schema.json",
  "type": "object",
  "additionalProperties": false,
  "required": ["types", "helpers"],
  "properties": {
    "types": { "type": "object", "additionalProperties": { "$ref": "#/$defs/type" } },
    "helpers": { "type": "string" }
  },
  "$defs": {
    "type": {
      "oneOf": [
        { "type": "object", "additionalProperties": false, "required": ["fields"],
          "properties": { "fields": { "type": "array", "items": {
            "type": "object", "additionalProperties": false, "required": ["name", "type", "tags"],
            "properties": {
              "name": { "type": "string", "minLength": 1 },
              "type": { "type": "string", "minLength": 1 },
              "tags": { "type": "object", "additionalProperties": { "type": "string" } } } } } } },
        { "type": "object", "additionalProperties": false, "required": ["underlying"],
          "properties": { "underlying": { "type": "string", "minLength": 1 } } }
      ]
    }
  }
}
```

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "fill.schema.json",
  "type": "object",
  "additionalProperties": false,
  "required": ["functions", "helpers"],
  "properties": {
    "functions": { "type": "object", "minProperties": 1, "additionalProperties": { "type": ["string", "null"] } },
    "helpers": { "type": "string" }
  }
}
```

- **`types`** holds each type of the manifest as data. For each call, the driver closes its keys to the manifest's type names, all required. A struct gives its fields: a Go field name, a Go type expression and its tags. Any other named type gives its underlying type expression. The driver parses each type expression with `go/parser`, builds the declarations with `go/ast`, and prints them with `go/format`.
- **`functions`** holds one whole Go function for each slot: an optional doc comment, the name, the signature and the body. For each call, the driver closes the keys to the group's slots, all required. An optional slot also takes `null`, which keeps the build's default. The driver checks that the value holds exactly one function, with the slot's name and the slot's parameter and result types, in their order. The parameter names can differ.
- **`helpers`** is Go source of the other types, functions, constants and variables that the contracts need. It can be empty, in both stages.
- **No `imports` field.** `golang.org/x/tools/imports` adds and removes the imports, and formats the file.

**What the driver refuses:**

- Go that does not parse, and a type expression that does not parse.
- A function with a wrong name or signature.
- Two declarations in one function's value.
- A value in `helpers` that takes a slot's name.

**What the driver drops (#1490, #1520):** a quote of the work order that is not in the task (`dropped_quotes`, section 3.4). And a declaration in `helpers` that repeats a type of the manifest or a slot function. `types` and `functions` own those names. The driver counts each drop in the run's summary (`repeated_helpers`). The checks still judge the result. In the fifth dry run, this took the declare stage from 18 refusals to none.

### 3.6 What each call sees

Each call is one request with one message, a JSON document. Its first field, `job`, tells the model what goes in each field of its answer. The sentences name the fields, because a short sentence was the cause of 92 failed answers in the third dry run ([probe](probe-fill-channel/README.md)):

- **Declare:** "In types, write each manifest type as data: its fields, or its underlying type. In helpers, write the Go source of the other types, functions, constants and variables that the contracts need, or an empty string. Never write prose, a manifest type or a slot function in helpers."
- **Fill:** "For each slot, write the Go source of the whole function, with its doc comment, its name, its signature and its body, in functions.<the slots' names>. An optional slot can be null: the build keeps its default. In helpers, write the Go source of new helper functions, constants and variables, or an empty string. Never write prose, a manifest type or a slot function in helpers."
- **Repair:** "Repair the answer with the findings and the earlier attempts.", then the sentence of the owner's stage.

The sampling options are OpenCode's: only an output limit of 8192 tokens ([opencode-sampling-options.md](opencode-sampling-options.md)).

| Call | The fields after `job` |
|---|---|
| Interpret | `task` (the text) and `folders` (the manifest) |
| Declare | `reference`, `feature`, `types`, `slots`, `quotes` (the folder's section of the order), `unassigned`, `example`, `views` (the declarations of the earlier folders) |
| Fill | `reference`, `feature`, `file` (the current `contracts.go`), `slots` (the group), `quotes` (for each slot), `example` |
| Repair | the owner's fields, the current `file`, `findings`, `attempts` (the owner's earlier answers and their findings) |

**`reference`** is text from `B/REFERENCE.md`, selected by a constant table in the driver:

- Part 1 completely (`:15-152`): the rules, the errors, the environment and the types.
- For an HTTP slot, its own section (2.3 to 2.11, `:204-434`).
- For a saga, a consumer or a projection, the section of the kind's functions (`:478`, `:566`, `:620`).

A test proves that each selected text is a part of the reference, word for word.

**`example`** is one of way B's nine examples: its `feature.json` and its complete `contracts.go`. A constant table selects it by the kind and the work, from the reference's own table (`B/REFERENCE.md:67-77`).

### 3.7 Checks, owners and repair

The driver runs way B+'s six checks (`B/plus/scripts/check.sh:21-59`), each tool alone. On the nine examples, a test proves that the driver and `check.sh` give the same verdict.

Not every message has a file and a line, as draft 1 assumed (`main.go:433-464`).

| Check | What its message gives | Owner |
|---|---|---|
| The generator | a folder, and a contract or a type by name | the named slot. For a type or an `Input` tag: the folder's declarations |
| `go build -json`, `go vet -json` | a file and a line | the contract at that line (`go/ast`). For any other line or a generated file: the folder's declarations |
| `contractcheck` | a file, a line and a rule (`B/plus/contractcheck/main.go:33`) | the contract at that line |
| Unfinished (`check.sh:47-49`) | a folder | each slot that is still its stub |
| `go test -race -json` | a package | the folder's declarations |

**Each finding** is `{ check, folder, file, line, code, message, owner }`. `file`, `line` and `code` can be `null`.

**One repair round:**

1. The driver groups the findings by owner. A slot's owner is its group.
2. Declarations go first. Each owner gets one call, with all its findings.
3. After a declarations repair, the driver marks each slot whose body uses a changed name (`go/ast`).
4. `go generate` runs, then the checks. A marked slot that fails gets the old and the new declarations in its call.

**The bound is the shared budget,** not a number of rounds. A repair round of way B+ is a whole agent phase (`B/plus/scripts/run-task.sh:281`). The repair stops in four cases:

- The checks pass.
- The run reached 250 calls.
- The run reached 60 minutes.
- **The stall rule:** two repairs in a row of one owner leave the same finding (check, code and message).

### 3.8 Request runs and growth tasks

- **A request run has no `feature.json`** (`R/run.sh:133-136`). So the narrowed schema allows only a request, and the driver writes `REQUEST.md` from the order. **H7 holds by construction in way C.** That is no evidence, so way C has no request runs.
- **No plain-Go slot.** Protocol section 5.4 settles it: a person adds the missing contract before the feature run. Way C gets the same contract as ways B and B+.

### 3.9 What we build, and with what

The top rule holds: we use the platform or a maintained library, and we write only the glue.

| Need | Existing tool |
|---|---|
| The slots, signatures, comments and groups | our generator's vocabulary (`vocabulary.go:79`), through `-slots` |
| JSON that a schema constrains | Ollama's structured outputs, through its Go client (`github.com/ollama/ollama/api`) |
| The local check of each answer | `github.com/santhosh-tekuri/jsonschema` (suggested) |
| Reading Go, and finding the contract at a line | `go/parser`, `go/ast` |
| Imports and format | `golang.org/x/tools/imports` |
| The checks | the generator, `go build`, `go vet`, `contractcheck`, `go test -race` |
| Isolation | the runner's `sandboxed()` (`R/run.sh:43-56`) |

- **The code** lives in `checkout/arms/c/`, with its own `go.mod`: the experiment's module has no dependencies (`go.mod:1-3`). Its commands are `cmd/drive` and `cmd/interpret`.
- **The runner** builds both outside the workspace, as it builds its other tools (`R/run.sh:59`). So no part of way C enters a workspace.
- **The workspace** is way B+'s copy (`R/run.sh:116-119`), with no `AGENTS.md` and no `.opencode/`.
- **The run:** `R/run.sh c <model> <task>` starts the driver inside `sandboxed()`.
- **The model's options:** the same alias and context as every way, and the same output limit of 8,192 tokens (`R/run.sh:97-98`). The driver sets no reasoning level.

### 3.10 Budget, record and measures

- **Steps:** each call to the model is one step against the same 250. A refused answer counts.
- **Record:** `agent/calls.jsonl` has one line for each call. The line holds the stage, the owner, the input, the answer, the reasoning text, the failure kind and the time. Its `tokens` object has the shape that the scorer reads (`R/score.py:27-36`).
- **The scorer learns the arms `0` and `c`** (`R/score.py:7`). For way C it also reports the calls and the failed answers by kind.

**Six kinds of failed answer,** each counted apart:

1. The transport failed.
2. The answer stopped at the output limit.
3. The answer is not JSON.
4. The JSON breaks the schema.
5. The Go in the answer does not parse.
6. The driver refused the content: a forbidden declaration. (Until #1520, also a quote that is not in the task. The driver now drops it.)

**New measures:** the calls for each task, the failed answers by kind, the share of `unassigned` text, the dropped quotes and repeated helpers, and each way's edit errors.

## 4. The diagnostics

Five variants of way C run on the 14 variation tasks, once with each model: 42 runs each, 210 in all. We report them apart, and they never count for a hypothesis. Each one changes one thing against the counted way C. We compare each run with the counted runs of the same task and model.

| Variant | What it changes | The question | Runs |
|---|---|---|---|
| C-bare | No `reference` field. The example, the comments and the checks' messages stay | Is the code the guide? | 42 |
| C-text | Stages 2, 3 and 5 answer with Go source and no `format`. `go/parser` reads it. The order stays JSON | Does the JSON cost or help? | 42 |
| C-whole | Stages 2 and 3 are one call for all the task's folders. The repair is the same | Do the slots help? | 42 |
| The null order | No interpret call. The whole task text is the quote of every destination | Does the interpretation add anything? | 42 |
| The perfect order | No interpret call. Code writes the order from the task generator's public data | How much do the fills lose with a true order? | 42 |

**The perfect order's audit.** It passes the same schema and the same quote check, so it holds only parts of the public text.

The runner selects a variant with `VARIANT`.

**The dial of natural language (suggested, #1494).** The author wants the shades between "no natural language" and a prose harness, not only the two ends. The ways and variants already form a dial, from the least prose to the most:

| Step | How much natural language the model reads |
|---|---|
| C-bare | the job sentences, the slots' comments and the example's code |
| C | the above, plus the reference's parts |
| C-prose (#1519) | the above, plus the digest of way B+'s skill for the kind, word for word |
| B+ | an agent with the reference, the skills and the loop's messages |
| A | an agent with a prose harness |

C-prose is the sixth diagnostic (the author, #1519): 28 more runs with two models. It shows if more prose helps the driver, with the driver itself held constant.

## 5. The weakest model: one qualification round

`devstral:24b` cannot drive an agent through Ollama (#1466). Ways 0, A, B and B+ need tool calls, and way C needs valid JSON. So a candidate must pass one gate.

**The exercises are public Go exercises, never the experiment's tasks.** The proposal for the author: 20 exercises of [Exercism's Go track](https://github.com/exercism/go), listed before the round. Each has instructions, a stub and tests. Each prompt is at least as long as a median task prompt, because `devstral:24b` failed only with long instructions (suggested: how to reach that length).

**The gate has four parts:**

1. **Tool cycles:** at least 19 of 20 bare OpenCode runs (95 %) are valid. In a valid run, the model reads a file, edits it and runs the tests, through parsed tool calls.
2. **Real edits:** in each of those runs, the diff changes the solution file.
3. **JSON:** 10 of 10 answers to fill calls pass the schema, with `format`.
4. **The GPU:** the model runs completely on one 48 GB GPU at its pinned context.

We record the exercises' test results, but they are no gate.

**The candidates, in this order.** The first one that passes is the weakest model.

| # | Candidate | Public score | Caveat |
|---|---|---|---|
| 1 | `qwen3:32b` | about 23 %, a weak source ([report](https://www.together.ai/blog/deepswe)) | 64K of context if it fits, else 32K in all five ways |
| 2 | `gpt-oss:20b` at low reasoning | 37.4 % ([model card](https://arxiv.org/html/2508.10925v1)) | The strongest model's weights: the axis becomes the reasoning effort |
| 3 | [`rnj-1:8b`](https://ollama.com/library/rnj-1) | 20.8 %, bash-only | 32K of context |

- **The record:** each candidate's digest, quantization, template and context.
- **The cost:** one A40 pod for about 1 hour, about $1.
- **"No third model" is a valid result.** The free end then has two models, and the protocol names the hypotheses that lose their test.

## 6. The training gap (#1467)

**The threat.** No model saw our contracts in its training. If the ways with contracts lose, we cannot separate the novelty from the design.

**The measure.** In each run of ways B and B+, we count the generator's vocabulary errors in order. A falling count shows that the model learns the vocabulary within the run.

**In way C the measure is a property, not a result.** The driver keeps each signature, and a call has no memory. So most such errors cannot occur, and no trend exists. Way C can still make some, for example a wrong `Input` tag (`main.go:337-369`).

## 7. Hypotheses

Stated before any counted run, like the others.

- **H11.** With the same model, way B passes every hidden check on more tasks than way 0.
- **H12.** With the same model, way C passes every hidden check on at least as many tasks as way B+. Way C's lower token use is close to certain by its design. The article reports it as a property, not as a win.
- **H13, exploratory.** The weakest model in way C fully passes at least as many tasks as the strongest model in way A. With no third model, H13 has no test.
- **H14, exploratory.** At least 99 % of way C's answers have no failure of kinds 2 to 4, with every model (suggested: the threshold). An answer can stop at the output limit, so zero is not safe.
- **H7 does not change.** It stays a test of ways B and B+. In way C it holds by construction.

## 8. The size

| Part | Three ways (now) | Five ways |
|---|---|---|
| Pilot: 5 tasks, every arm | 45 | 75 |
| Main run: 60 tasks, every arm | 540 | 900 |
| Variation: 14 tasks, two more times, every arm | 252 | 420 |
| Request runs: 2 tasks, ways B and B+, every model | 12 | 12 |
| **Counted grid** | **849** | **1,407** |
| Diagnostics: 5 variants, 14 tasks, every model (never counted) | none | 210 |
| **All runs** | **849** | **1,617** |

- With two models, the five ways need 1,078 runs: 50, 600, 280, 8 and 140.
- The pilot gives the times of ways 0 and C.
- If the total is too long, we cut variation families, never ways.

## 9. Before the freeze

The pilot can repair the setup, never a way's design (protocol, section 10). So these steps come first:

1. Way A's designer reviews way 0's file list, and the place of the map (section 2). **Done 2026-12-13:** the list stays, with four changes (`2eea90c`, [review](review-way-0-gemini.md)).
2. A probe on Ollama 0.30.10 shows which schema keywords `format` enforces, with each model: `const`, closed keys and type lists. It also tests `format` with each model's reasoning ([issue 14645](https://github.com/ollama/ollama/issues/14645), now closed). **Done 2026-12-13:** Ollama enforced all four keywords for every model, with reasoning on and off ([way-c-dry-runs.md](way-c-dry-runs.md)).
3. The driver runs on way B's nine examples, each without its `contracts.go`. They are not tasks. The saga example (`B/features/place-order/`, 145 lines) shows if one call holds a whole saga. **Done 2026-12-13:** five runs, the last 6 of 9. The saga failed on a helper it never wrote ([way-c-dry-runs.md](way-c-dry-runs.md)).
4. The curator reads the sampling options that OpenCode sends to Ollama, and the driver sends the same. **Done 2026-12-13:** only an output limit of 8192 tokens. The driver already matched ([report](opencode-sampling-options.md)).
5. The runner and the scorer learn the arms `0` and `c`. **Done** (`9d51eb6`).
6. The qualification round runs (section 5).
7. The protocol takes its parts, and every way freezes.
