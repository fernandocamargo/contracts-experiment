# Qualification round 2 preparation

Prepared on 2026-12-13 in `contracts-experiment-pod`, branch `pod-2026-12-13`.
Read the round-1 record and section 5 of the qualification specification. No
qualification measurement was run. The curator still decides the gate on the
single 48 GB GPU: 19/20 parsed read/edit/test cycles with real solution changes,
10/10 complete schema-valid fill answers, and full GPU residency at the pinned
context. Exercise correctness remains a reported result, not a gate requirement.

## Candidates, in execution order

All four library tags expose `tools`, provide open weights under Apache 2.0,
and use Q4_K_M weights. Sizes are the library's rounded decimal GB download
sizes, not measured VRAM use. Each new alias pins **32,768 tokens**. The library
pages supply size, quantization, license and tool support; the linked metadata
supplies context capacity.

| Order | Base tag → qualification alias | Size; library digest prefix | Library context → pinned context | Tool support | Public SWE-bench Verified score and source |
|---|---|---|---|---|---|
| 1 | `qwen2.5-coder:14b` → `qwen2.5-coder:14b-32k` | 9.0 GB; `9ec8897f747e` | 32,768 → 32,768 ([metadata](https://ollama.com/library/qwen2.5-coder:14b/blobs/ac9bc7a69dab)) | [`tools` tag](https://ollama.com/library/qwen2.5-coder:14b) | **19.4%**, Agentless; also 1.4% with OpenHands in the same evaluation ([Seed-Coder, Table 15](https://arxiv.org/html/2506.03524v1#S5.T15)). Use the higher result from that table for the ordering. |
| 2 | `qwen3:32b` → `qwen3:32b-nothink-32k` | 20 GB; `030ee887880f` | 40,960 → 32,768 ([metadata](https://ollama.com/library/qwen3:32b/blobs/3291abe70f16)) | [`tools` tag](https://ollama.com/library/qwen3:32b) | **23.2%**, released Qwen3-32B baseline with OpenHands ([SWE-Lego, Table 6](https://arxiv.org/html/2601.01426v2#S5.T6)); consistent with round 1's approximate 23% source. |
| 3 | `qwen3:14b` → `qwen3:14b-nothink-32k` | 9.3 GB; `bdbd181c33f2` | 40,960 → 32,768 ([metadata](https://ollama.com/library/qwen3:14b/blobs/a8cc1361f314)) | [`tools` tag](https://ollama.com/library/qwen3:14b) | **27.4%**, Agentless, Qwen3-14B comparison column ([NVIDIA's Nemotron-Cascade evaluation table](https://huggingface.co/nvidia/Nemotron-Cascade-14B-Thinking#evaluation-results)). This is the Qwen baseline, not the fine-tuned Nemotron model. |
| 4 | `mistral-small3.2:24b` → `mistral-small3.2:24b-32k` | 15 GB; `5a408ab55df5` | 131,072 → 32,768 ([metadata](https://ollama.com/library/mistral-small3.2:24b/blobs/41a5b0c36a28)) | [`tools` tag](https://ollama.com/library/mistral-small3.2:24b) | **No measured public score found**; last by the brief's rule. The [release card](https://huggingface.co/mistralai/Mistral-Small-3.2-24B-Instruct-2506#evaluation) reports other evaluations, not SWE-bench Verified. A [benchmark index](https://llmbenchmark.ai/models/mistral-small-3-2-24b-instruct) also lists it as unmeasured. |

Every numeric ordering score is below the brief's 51.9% cutoff. These are
published results for the released models in other scaffolds and inference
settings; they are not measurements of these quantized aliases with thinking
off. In particular, the two Qwen3 scores are not an apples-to-apples size
comparison. Their numerical order follows the brief, without inferring the
14B model is intrinsically stronger than the 32B model. A missing score is not
zero. The approximately 35% value on [Tiny Analysis](https://tinyanalysis.com/models/mistral-small-3.2)
is explicitly an estimate, so it is excluded.

## Fit on one 48 GB GPU

The selection uses the listed Q4_K_M tags, not FP16 versions. The estimates
below assume one loaded candidate, one request slot, text-only input and the
default FP16 KV cache. Ollama 0.30.10 defaults to one request slot
([version-pinned configuration](https://github.com/ollama/ollama/blob/v0.30.10/envconfig/config.go)).
Ollama documents the [FP16 cache default and the memory effect of parallel requests](https://docs.ollama.com/faq#how-does-ollama-handle-concurrent-requests).

From the four linked metadata pages, all have eight KV heads and 128-dimensional
keys and values. Layer counts are respectively 48, 64, 40 and 40. The calculated
cache allocation is `2 × layers × 8 × 128 × 32768 × 2 bytes`.

| Candidate | FP16 KV cache at 32K | Rounded weights + cache | With an illustrative 4 GiB runtime allowance |
|---|---:|---:|---:|
| `qwen2.5-coder:14b` | 6 GiB | 14.4 GiB | 18.4 GiB |
| `qwen3:32b` | 8 GiB | 26.6 GiB | 30.6 GiB |
| `qwen3:14b` | 5 GiB | 13.7 GiB | 17.7 GiB |
| `mistral-small3.2:24b` | 5 GiB | 19.0 GiB | 23.0 GiB |

These are capacity estimates, not measured allocations. Even the largest leaves
substantial space below the roughly 45 GiB exposed by the round-1 A40. No KV
quantization or context extension is needed. The 4 GiB allowance is a planning
margin, not a measured upper bound. The existing GPU gate remains authoritative:
the curator must record the alias at context 32,768, `100% GPU` in `ollama ps`,
matching `/api/ps` full residency and a single 48 GB-class board. An inherited
`OLLAMA_NUM_PARALLEL` override must not increase the assumed request-slot count.

## Thinking controls, verified for the pinned versions

Both Qwen3 Modelfiles set `SYSTEM /no_think`, the documented soft default.
Qwen documents `/no_think` in system or user messages and distinguishes it from
the hard template switch ([Qwen3 instructions](https://huggingface.co/Qwen/Qwen3-14B#advanced-usage-switching-between-thinking-and-non-thinking-modes-via-user-input)).
Ollama documents [`SYSTEM` in Modelfiles](https://docs.ollama.com/modelfile#system).
The soft default is not the enforcement mechanism: OpenCode provides its own
system message, and a later `/think` can supersede a soft instruction.

The qualification harness therefore pins the actual requests:

- Native `/api/chat` fill requests: **`think: false`** from the `CANDIDATES`
  tuple. This is the [documented native control](https://docs.ollama.com/capabilities/thinking#enable-thinking-in-api-calls).
- OpenCode's existing OpenAI-compatible provider: per-model
  **`options.reasoningEffort: "none"`**. OpenCode 2.4.0 migrates this legacy
  option into provider settings ([migration](https://github.com/anomalyco/opencode/blob/v2.4.0/packages/core/src/v1/config/migrate.ts),
  [recognized options](https://github.com/anomalyco/opencode/blob/v2.4.0/packages/core/src/v1/config/provider-options.ts))
  and serializes it as `reasoning_effort: "none"`
  ([request builder](https://github.com/anomalyco/opencode/blob/v2.4.0/packages/ai/src/protocols/openai-chat.ts)).
  Ollama documents this [OpenAI-compatible control](https://docs.ollama.com/api/openai-compatibility#supported-request-fields),
  and its **0.30.10** implementation explicitly converts `"none"` to
  `ThinkValue{Value: false}` ([version-pinned conversion](https://github.com/ollama/ollama/blob/v0.30.10/openai/openai.go)).

This avoids relying on a custom-template-only solution: the
[Ollama 0.30.10 regression report](https://github.com/ollama/ollama/issues/16792)
describes `/api/chat` ignoring custom templates and falling back to embedded
Jinja. No undocumented `PARAMETER think` was added. Neither non-thinking
candidate receives a thinking request option. The format probe retains explicit
off/on requests for both Qwen3 sizes; actual reasoning output remains observable
in its records. Other sampling options and gate thresholds were not changed.

## Files changed

Added:

- `checkout/runner/models/qwen2.5-coder-14b-32k.Modelfile`
- `checkout/runner/models/qwen3-32b-nothink-32k.Modelfile`
- `checkout/runner/models/qwen3-14b-nothink-32k.Modelfile`
- `checkout/runner/models/mistral-small3.2-24b-32k.Modelfile`
- `BUILD-REPORT-qualification-round-2.md`

Updated:

- `checkout/runner/qualify/common.py`: shortlist first in numerical score order,
  new aliases, 32K contexts and Qwen3 native thinking defaults.
- `checkout/runner/qualify/run.py`: OpenCode thinking-off request options.
- `checkout/runner/qualify/probe.py`: recognize both Qwen3 sizes for off/on probes.
- `checkout/runner/qualify/test_qualification.py`: literal Modelfile syntax,
  alias/base/context consistency, mocked execution of setup's actual `case`
  branches, both thinking-off request paths and explicit probe override.
- `checkout/runner/linux/setup.sh`: the four candidate cases and alias creation.
- `checkout/runner/qualify/README.md`: order and curator instructions.

The earlier Qwen3 64K Modelfile and its setup alias remain available to other
runners. Qualification now resolves `qwen3:32b` to the new 32K thinking-off alias.
The prior `gpt-oss:20b`, `rnj-1:8b` and middle-model probe entries remain in
`CANDIDATES`, after the four round-2 entries; they are outside this shortlist.
The existing setup default model list is unchanged. Set `MODELS` explicitly to
the four round-2 base tags when the curator prepares the pod.

The pre-existing edit to `checkout/arms/c/driver/checks.go` was not changed.
No prohibited experiment paths were read, no model weights were downloaded,
no Ollama process or model was started, and no commit was made. Only Python
requirements and Go source dependencies for the parser check were installed.
Scratch files and all requested temporary files are under `.build-qual/`.

## Validation results

Ran from the worktree root with the requested virtual environment and temp path:

```bash
export TMPDIR="$PWD/.build-qual/tmp"
export PYTHONDONTWRITEBYTECODE=1
python3 -m venv .build-qual/venv
.build-qual/venv/bin/python -m pip install -r checkout/runner/qualify/requirements.txt
PYTHONPATH=checkout/runner .build-qual/venv/bin/python -m unittest qualify.test_qualification -v
bash -n checkout/runner/linux/setup.sh
```

Results: dependencies installed; **25 tests run, 24 passed and one optional Go
compilation test skipped**; Bash syntax check passed.

Also ran the optional compilation check using installed Go 1.27.5:

```bash
export GOCACHE="$PWD/.build-qual/gocache"
QUALIFY_GO_CHECK=1 PYTHONPATH=checkout/runner \
  .build-qual/venv/bin/python -m unittest qualify.test_qualification -v
```

Result: **all 25 tests passed**, including offline compilation of all 20 public
exercise stubs and tests. The stubs were not expected to solve the exercises.

Separately verified each of the four files with the actual
[`parser.ParseFile` and `Modelfile.CreateRequest` from Ollama v0.30.10](https://github.com/ollama/ollama/blob/v0.30.10/parser/parser.go).
A scratch Go module and checker live in `.build-qual/modelfile-check/`, with
`github.com/ollama/ollama v0.30.10` pinned. The checker opens each supplied
Modelfile, invokes both functions, checks integer `num_ctx == 32768`, and prints
the resolved base and system default. It neither creates models nor contacts a
server. After fetching source dependencies into the workspace, the passing
check ran offline:

```bash
export TMPDIR="$PWD/.build-qual/tmp"
export GOCACHE="$PWD/.build-qual/gocache"
export GOMODCACHE="$PWD/.build-qual/gomodcache"
export GOPATH="$PWD/.build-qual/gopath"
export GOWORK=off GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
(
  cd .build-qual/modelfile-check
  go run . \
    ../../checkout/runner/models/qwen2.5-coder-14b-32k.Modelfile \
    ../../checkout/runner/models/qwen3-32b-nothink-32k.Modelfile \
    ../../checkout/runner/models/qwen3-14b-nothink-32k.Modelfile \
    ../../checkout/runner/models/mistral-small3.2-24b-32k.Modelfile
)
```

Result: **four parser/CreateRequest passes**, correct base tags and context
32,768; Qwen3 system defaults resolved to `/no_think`, the other two to empty.
The scratch check initially compared the parsed integer to a floating-point
value; correcting that checker-only type assertion produced these passes.

`git diff --check -- checkout/runner` also passed. Actual OpenCode tool cycles,
schema-constrained generations, speed, thinking traces and GPU residency were
not measured locally; they are the curator's qualification round.

## Curator order

On the GPU pod, select the bases with:

```bash
MODELS='qwen2.5-coder:14b qwen3:32b qwen3:14b mistral-small3.2:24b' \
  checkout/runner/linux/setup.sh
```

Then run `LIMIT=900 checkout/runner/qualify/candidate.sh <base>` in the table's
order, one candidate at a time, stopping at the first full gate pass. This uses
round 1's 15-minute per-exercise budget. Its two-invalid-runs early stop requires
curator supervision: `candidate.sh` itself still loops through all 20 exercises.
This preparation does not change budgets or add an early-stop mechanism.
Record the actual digest, quantization,
template, resolved context and thinking output on the pod. No candidate is
declared qualified by this report.
