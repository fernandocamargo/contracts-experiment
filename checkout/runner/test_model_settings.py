import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

from model_settings import SETTINGS, SETTINGS_FILE, opencode_models, provider_for
from qualify.common import chat_request
from qualify.run import opencode_settings

ROOT = Path(__file__).resolve().parents[2]


class ModelSettingsTests(unittest.TestCase):
    def test_every_modelfile_has_one_settings_row_with_the_same_context(self):
        modelfiles = list((ROOT / "checkout/runner/models").glob("*.Modelfile"))
        local = {alias: settings for alias, settings in SETTINGS.items() if provider_for(alias) == 'ollama'}
        self.assertEqual(len(modelfiles), len(local))
        self.assertEqual(set(opencode_models()), set(local))
        for alias, settings in local.items():
            path = ROOT / "checkout/runner/models" / (alias.replace(":", "-") + ".Modelfile")
            self.assertIn(f'PARAMETER num_ctx {settings["context"]}', path.read_text())

    def test_runner_and_qualification_take_options_from_the_same_table(self):
        runner = (ROOT / "checkout/runner/run.sh").read_text()
        function = "opencode_settings() {" + runner.split("opencode_settings() {", 1)[1].split("\nPY\n}", 1)[0] + "\nPY\n}\n"
        aliases = ("gpt-oss:20b-low-64k", "qwen3:32b-nothink-32k", "qwen3:14b-nothink-32k",
                   "qwen3:4b-instruct-2507-32k", "qwen2.5-coder:7b-32k", "qwen3:8b-nothink-32k",
                   "qwen3-coder:30b-64k")
        for arm in ("0", "a", "b", "bp", "c"):
            with self.subTest(arm=arm), tempfile.TemporaryDirectory() as temp:
                path = Path(temp) / "opencode.json"
                if arm == "a":
                    path.write_bytes((ROOT / "arms/a/harness/opencode.json").read_bytes())
                subprocess.run(["bash", "-c", function + 'opencode_settings "$1" "$2"', "settings-test", str(path), arm],
                               env={**os.environ, "ROOT": str(ROOT), "STEPS": "250"}, check=True)
                models = json.loads(path.read_text())["provider"]["ollama"]["models"]
                for alias in aliases:
                    settings = SETTINGS[alias]
                    expected = opencode_settings(alias, 250)["provider"]["ollama"]["models"][alias]
                    self.assertEqual(models[alias], expected)
                    self.assertEqual(models[alias].get("options", {}), settings["opencode_options"])
                    self.assertEqual(models[alias]["limit"]["context"], settings["context"])
                    request = chat_request(alias, "input", {})
                    self.assertEqual(request["options"]["num_ctx"], settings["context"])
                    if settings["think"] is None:
                        self.assertNotIn("think", request)
                    else:
                        self.assertEqual(request["think"], settings["think"])
        self.assertEqual(SETTINGS["gpt-oss:20b-low-64k"]["opencode_options"], {"reasoningEffort": "low"})
        self.assertEqual(SETTINGS_FILE.name, "model-settings.json")
