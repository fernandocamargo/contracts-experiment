"""The same alias settings embedded in the standalone way C binaries."""
import copy
import json
from pathlib import Path

SETTINGS_FILE = Path(__file__).resolve().parents[1] / "arms/c/driver/model-settings.json"
SETTINGS = json.loads(SETTINGS_FILE.read_text())

# Separate serving condition; these names never enter the default catalog.
VLLM_MODELS = {
    "devstral-small-2505": ("mistralai/Devstral-Small-2505", "mistral",
                            ("--tokenizer-mode", "mistral", "--config-format", "mistral", "--load-format", "mistral")),
    "qwen2.5-coder-14b-instruct": ("Qwen/Qwen2.5-Coder-14B-Instruct", "hermes", ()),
    "qwen3-14b": ("Qwen/Qwen3-14B", "hermes",
                  ("--reasoning-parser", "qwen3", "--default-chat-template-kwargs", '{"enable_thinking":false}')),
}
VLLM_CONTEXT = 32768


def provider_for(model):
    provider = model.split("/", 1)[0]
    return provider if provider in ("openai", "google", "anthropic", "claude-agent", "vllm") and "/" in model else "ollama"


def vllm_serve_args(name):
    if name not in VLLM_MODELS:
        raise ValueError(f"unknown vllm model {name!r}; choose one of: {', '.join(VLLM_MODELS)}")
    repository, parser, extra = VLLM_MODELS[name]
    return ["serve", repository, "--served-model-name", name, "--host", "127.0.0.1", "--port", "8000",
            "--max-model-len", str(VLLM_CONTEXT), "--enable-auto-tool-choice", "--tool-call-parser", parser, *extra]


def vllm_provider(model):
    name = model.removeprefix("vllm/")
    vllm_serve_args(name)
    return {"npm": "@ai-sdk/openai-compatible", "name": "Native parsing (local)",
            "options": {"baseURL": "http://127.0.0.1:8000/v1"},
            "models": {name: {"name": name, "tool_call": True,
                              "limit": {"context": VLLM_CONTEXT, "output": 8192}}}}


def opencode_models():
    models = {}
    for alias, settings in SETTINGS.items():
        if provider_for(alias) != "ollama":
            continue
        model = {"name": alias, "tool_call": True,
                 "limit": {"context": settings["context"], "output": settings["output"]}}
        if settings["opencode_options"]:
            model["options"] = copy.deepcopy(settings["opencode_options"])
        models[alias] = model
    return models


# OpenCode 2.4 tools that no way may use (#1493): the runner and the qualification harness both deny them,
# so that a model qualifies under the tool set it meets in the experiment (#1499).
DENIED_TOOLS = ("execute", "webfetch", "websearch", "subagent", "question")


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--vllm-args", required=True, metavar="NAME")
    args = parser.parse_args()
    try:
        print("\n".join(vllm_serve_args(args.vllm_args)))
    except ValueError as error:
        parser.error(str(error))
