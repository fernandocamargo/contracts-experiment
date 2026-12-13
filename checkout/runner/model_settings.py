"""The same alias settings embedded in the standalone way C binaries."""
import copy
import json
from pathlib import Path

SETTINGS_FILE = Path(__file__).resolve().parents[1] / "arms/c/driver/model-settings.json"
SETTINGS = json.loads(SETTINGS_FILE.read_text())


def provider_for(model):
    provider = model.split("/", 1)[0]
    return provider if provider in ("openai", "google", "anthropic", "claude-agent") and "/" in model else "ollama"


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
