# Way C

Build the commands from this module:

```sh
go build -o /path/outside/workspace/drive ./cmd/drive
go build -o /path/outside/workspace/interpret ./cmd/interpret
```

The runner copies the binaries into the sandbox cell, outside its workspace, and invokes:

```sh
drive -root /cell/work -model ollama/qwen3-coder:30b-64k \
  -record /cell/agent -calls 250 -timeout 60m \
  /cell/task.md checkout/arms/b/features/name
```

Pass every owned folder as a separate positional argument. The generator emits the manifest before any source is changed. Interpretation closes the order schema to those folders and their complete vocabulary. Every call is independent, contains one JSON message, and consumes the shared budget, including refused answers. No model tools are exposed.

`interpret -model <alias> task.md manifest.json > order.json` provides the interpreter separately. `drive -order order.json ...` accepts an external order through the same schema and exact-quote audit. The driver always computes `unassigned`; its reported share is uncovered UTF-8 bytes divided by the task's total bytes, including whitespace.

`VARIANT` accepts `C-bare`, `C-prose`, `C-text`, `C-whole`, `null`, and `perfect`. The empty value selects counted way C. `C-prose` adds a `skill` field to declare, fill and repair calls with the verbatim B+ skill for the folder's kind; folders with no matching skill omit the field. `perfect` stops explicitly: its task-generator adapter cannot be built under the executor's prohibition on reading the task generator. No diagnostic silently substitutes another order.

The three schemas live in `driver/schemas`. The frozen reference and example snapshots in `driver/data` and the five B+ skills in `driver/skills` are embedded in the binary; table tests compare them with the public originals word for word. The snapshots are data (`contracts.go.txt`), outside Go's package discovery.

Declaration answers contain `types`, closed to the manifest's names, and a Go `helpers` string. Each type has either `fields` (with `name`, Go `type`, and a `tags` object) or a non-struct `underlying` Go type expression. The driver parses the expressions, builds the type declarations with `go/ast`, and formats them with `go/format`. Fill answers contain `functions` and `helpers`. Each function is one whole Go declaration with its slot's name and parameter/result types in order; parameter names may differ, and a doc comment may precede it. Optional slots still accept `null` to keep the build default. Helpers may include supporting types outside the manifest, but cannot redeclare a manifest type or any slot name. Declarations repairs use the same closed type schema; `C-whole` combines it with functions, while `C-text` keeps its Go-source interface.

Checks use the same commands and early exits as B+'s check script, with JSON output for the compiler, vet, and race tests. Source positions go to their contract group; generated files, types, and package failures go to declarations. Declarations repairs precede slot repairs. Two consecutive repairs retaining any identical `(check, code, message)` finding for that owner stop the run.

`agent/calls.jsonl` records each completed call, its input, answer, reasoning, tokens, failure kind, and timing. Failure kinds are `transport`, `output_limit`, `not_json`, `schema`, `go_parse`, and `refused`. `agent/summary.json` records the final verdict and measures; `manifest.json` and `order.json` preserve the two interfaces. Model answers never write tests.

For the public reconstruction dry run, run from the repository root:

```sh
python3 checkout/arms/c/examples-dry-run.py /absolute/path/to/drive .build-wayc/examples
```

Each cell keeps the nine public examples because their service tests share imports. Only the selected example loses `contracts.go` and its wiring. Its synthetic task text consists of its feature settings, the generator's public type and slot descriptions, and existing public tests. As in every fill, the complete frozen example is supplied through `example`. This checks the pipeline on public examples; it does not measure task-solving performance. The helper accepts only the nine constant example names, and never invokes the experiment runner or task generator.
