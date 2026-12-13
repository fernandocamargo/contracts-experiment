# Native tool-call parsing on a pod

This is a separate diagnostic serving condition. Use a separate batch name and
keep its results separate from the default serving runs. `batch.sh` rejects a
model list that mixes `vllm/` names with another provider. Ways 0, A, B and B+
use the existing budgets, sandbox, permissions and denied tools. Way C refuses
this condition because its driver calls the default server directly.

The setup pins **vLLM 0.21.0** in `/opt/contracts-vllm`. Initial server startup
downloads one Hugging Face checkpoint into `/opt/contracts-huggingface`. These
paths survive the checkout replacement performed by `push.sh`. The server binds
to **127.0.0.1:8000**, enables automatic tool choice, and has a **32768-token**
maximum context. The runner advertises that same context and an 8192-token output
limit through `@ai-sdk/openai-compatible` at `http://127.0.0.1:8000/v1`. Only the
selected provider and selected native model are configured for that run.
`/etc/experiment.env` records the selection so the post-setup isolation check
probes the matching endpoint and builds the matching provider configuration.

| Setup name / runner suffix | Hugging Face checkpoint | Tool parser | Sources |
|---|---|---|---|
| `devstral-small-2505` | `mistralai/Devstral-Small-2505` | `mistral` | [vLLM Mistral format and parser](https://docs.vllm.ai/en/v0.21.0/features/tool_calling/#mistral-models-mistral), [checkpoint serving command](https://huggingface.co/mistralai/Devstral-Small-2505#server) |
| `qwen2.5-coder-14b-instruct` | `Qwen/Qwen2.5-Coder-14B-Instruct` | `hermes` | [vLLM Qwen parser](https://docs.vllm.ai/en/v0.21.0/features/tool_calling/#qwen-models) |
| `qwen3-14b` | `Qwen/Qwen3-14B` | `hermes` | [Qwen's vLLM tool parsing guide](https://qwen.readthedocs.io/en/latest/deployment/vllm.html#parsing-tool-calls), [vLLM reasoning settings](https://docs.vllm.ai/en/v0.21.0/features/reasoning_outputs/#disabling-thinking-mode-by-default) |

The vLLM tool-calling page names Qwen2.5 and QwQ; Qwen's own vLLM deployment
guide explicitly confirms `hermes` for standard Qwen3. The `qwen3_xml` parser
documented for Qwen3-Coder is for a different family. Qwen3 thinking is disabled
at the server with `--default-chat-template-kwargs '{"enable_thinking":false}'`,
matching the existing non-thinking alias; `--reasoning-parser qwen3` handles its
reasoning boundaries. The selected release supports both flags. The default
settings of the other checkpoints are retained. The official Mistral tokenizer,
config and load formats are selected explicitly for the Devstral checkpoint.

## Set up and run

From the local checkout, after the curator has committed the changes (`push.sh`
transfers committed files only):

```bash
SERVING=vllm VLLM_MODEL=devstral-small-2505 checkout/runner/linux/push.sh root@HOST PORT
```

Or, from the checkout in root's home on the pod:

```bash
SERVING=vllm VLLM_MODEL=devstral-small-2505 checkout/runner/linux/setup.sh
source /etc/experiment.env
checkout/runner/smoke.sh vllm/devstral-small-2505
WAYS='0 a b bp' checkout/runner/batch.sh native-devstral vllm/devstral-small-2505 1 TASK
```

Pick one of the three setup names above. Re-run setup to change the served model;
one model is served at a time. Setup stops the other serving backend to release
GPU memory. Omitting `SERVING` selects the original setup. It stops the native
server if one was started by this setup. Logs are at `/var/log/vllm.log`; the
detached process group is tracked in `/run/contracts-vllm.pid`. Startup fails if
the process exits or the endpoint does not report the selected model with the
32768-token context within 900 polling attempts. No completion request is used
for readiness.

## Validation and remaining pod checks

Run the runner suite without installing the serving package or calling a model:

```bash
python3 -m unittest discover -s checkout/runner -p 'test_*.py' -v
```

The native tests use fake installation, serving, HTTP readiness, OpenCode, Linux
user switching, builds and SSH. They check provider isolation, context, shared
permissions and budgets, all four smoke ways, early refusals, shell quoting,
and unsuccessful server startup.

Only a pod can establish wheel and CUDA compatibility, download access and disk
capacity, GPU memory at 32768 tokens, real model loading, streaming tool-call
parsing, and the complete OpenCode tool-result round trip. Run the smoke test
there before collecting diagnostics. Checkpoints, tokenizers and weight
precision can differ from the default serving aliases; these results remain a
separate diagnostic condition.
