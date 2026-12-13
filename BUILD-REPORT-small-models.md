# Three small candidate models (#1548)

The existing `small-models` worktree contains three additional candidates. The
first four entries in the qualification candidate map and README table are now
fixed in this order: `qwen3:14b` with thinking off, Qwen3 4B Instruct 2507,
`qwen2.5-coder:7b`, and `qwen3:8b` with thinking off. Earlier candidates remain
available for reproduction. No model was pulled or invoked. No commit was made.

## Tags and sources

Verified against Ollama's library details and tag lists on 2026-12-13:

| Model | Exact base tag used | Default quantization | Published digest prefix | Sources |
|---|---|---|---|---|
| Qwen3 4B Instruct 2507 | `qwen3:4b-instruct-2507-q4_K_M` | Q4_K_M | `0edcdef34593` | [Library details](https://ollama.com/library/qwen3:4b-instruct-2507-q4_K_M), [tags](https://ollama.com/library/qwen3/tags) |
| Qwen2.5 Coder 7B | `qwen2.5-coder:7b` | Q4_K_M | `dae161e27b0e` | [Library details](https://ollama.com/library/qwen2.5-coder:7b), [tags](https://ollama.com/library/qwen2.5-coder/tags) |
| Qwen3 8B | `qwen3:8b` | Q4_K_M | `500a1f067a9f` | [Library details](https://ollama.com/library/qwen3:8b), [tags](https://ollama.com/library/qwen3/tags) |

The release-specific 4B tag has the same digest and Q4_K_M quantization as
Ollama's default [`qwen3:4b-instruct`](https://ollama.com/library/qwen3:4b-instruct)
tag. This selects the requested 2507 Instruct release explicitly. The default
`qwen3:4b` tag currently selects the separate thinking variant, as shown in the
[tag list](https://ollama.com/library/qwen3/tags). The publisher's
[Instruct 2507 model card](https://huggingface.co/Qwen/Qwen3-4B-Instruct-2507)
states that it supports only non-thinking mode.

## Files changed

- `checkout/runner/models/qwen3-4b-instruct-2507-32k.Modelfile`: the release-specific
  base and a 32768-token context.
- `checkout/runner/models/qwen2.5-coder-7b-32k.Modelfile`: the 7B base and a
  32768-token context.
- `checkout/runner/models/qwen3-8b-nothink-32k.Modelfile`: the 8B base, a
  32768-token context, and the existing `SYSTEM /no_think` soft default.
- `checkout/arms/c/driver/model-settings.json`: the three aliases, each with a
  32768-token context and an 8192-token output limit. The thinking-capable 8B
  alias sets native `think: false` and OpenCode `reasoningEffort: "none"`.
  Instruct 2507 and Coder 7B use null `think` and empty provider options.
- `checkout/runner/linux/setup.sh`: base-tag cases that create each alias after
  the existing pull operation.
- `checkout/runner/qualify/common.py`: the three base-to-alias mappings and the
  prescribed candidate order.
- `checkout/runner/qualify/README.md`: candidate rows, fixed order, setup
  selection, quantization and reasoning behavior.
- `checkout/runner/qualify/test_qualification.py`: extends existing checks for
  candidate order, Modelfile instructions and both request paths. The setup
  check now executes the actual `MODELS` selection loop with a recorder in
  place of `ollama`, checking the pull and alias creation for each selected tag.
- `checkout/runner/test_model_settings.py`: includes the new aliases in the
  existing runner/qualification settings parity check across all five ways.
- `BUILD-REPORT-small-models.md`: this report.

For setup, select one exact tag from the table, or all four candidates:

```bash
MODELS='qwen3:14b qwen3:4b-instruct-2507-q4_K_M qwen2.5-coder:7b qwen3:8b' \
  checkout/runner/linux/setup.sh
```

This command is provided for subsequent Linux setup; it was not run here.

## Verification

Python 3.9.6 and Go 1.27.5 were available; `jsonschema` was not installed.
Both test commands used `PYTHONDONTWRITEBYTECODE=1`, a worktree-local Go cache
and temporary directory, and `GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off`.

The runner suite was invoked with:

```bash
PYTHONPATH=checkout/runner python3 -m unittest -v \
  test_build_runs test_frontier test_measure_round_trip test_measures \
  test_opencode_tools test_readonly_paths test_ways_0_and_c
```

Result: 58 tests, 57 passed and one skipped. The skip was the real macOS sandbox
test because the outer sandbox does not permit a nested sandbox. The two shared
settings tests below bring the runner total to 59 passed and one skipped.

The separate shared-settings and qualification run passed all 47 tests: two
runner settings tests and 45 qualification tests, including offline compilation
of all twenty exercise stubs and public tests (`QUALIFY_GO_CHECK=1`).

Because the qualification modules import `jsonschema` eagerly, a temporary local
loader at `.build-qual/test_without_jsonschema.py` omitted only those import
statements in memory. It supplied a validator entry point that raises if called
and blocked socket connections. Production files and test bodies were otherwise
executed as written. Four tests that execute schema validation were excluded:

- `JSONTests.test_ten_calls_write_answers_and_summary_without_retry`
- `JSONTests.test_each_call_has_exact_required_slots`
- `JSONTests.test_records_schema_errors_truncation_and_transport_failure`
- `ProbeTests.test_probe_controls_obey_and_counterexamples_break_target_rule`

The temporary loader and logs are ignored local verification artifacts under
`.build-qual/`; they are not proposed repository additions. Logs are
`.build-qual/runner-tests.log` and `.build-qual/qualification-tests.log`.

Shell syntax checks passed for `linux/setup.sh`, `models.sh`, `qualify/candidate.sh`
and `qualify/run.sh`. Python syntax checks and parsing the settings JSON passed.
`git diff --check` passed.

The protected experiment directories were not read. No measurements, Linux
installation, model downloads, model inference, GPU residency checks or real
provider requests were performed.
