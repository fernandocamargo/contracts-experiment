"""The same alias settings embedded in the standalone way C binaries."""
import copy
import json
from pathlib import Path

SETTINGS_FILE = Path(__file__).resolve().parents[1] / "arms/c/driver/model-settings.json"
SETTINGS = json.loads(SETTINGS_FILE.read_text())


def opencode_models():
    models = {}
    for alias, settings in SETTINGS.items():
        model = {"name": alias, "tool_call": True,
                 "limit": {"context": settings["context"], "output": settings["output"]}}
        if settings["opencode_options"]:
            model["options"] = copy.deepcopy(settings["opencode_options"])
        models[alias] = model
    return models
