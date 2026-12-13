import copy
import hashlib
import json
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from jsonschema import Draft202012Validator
from qualify.common import CANDIDATES, HERE, ROOT, answer_record, candidate, chat_request, fill_schema
from qualify.gate import gpu_verdict, summarize
from qualify.json import run as json_run
from qualify.probe import cases, reasoning_modes, summarize as probe_summary
from qualify.run import check_versions, file_diff, opencode_settings
from qualify.verdict import bash_actions, verdict


def fixture(name):
    return (HERE / "fixtures" / name).read_text()


class VerdictTests(unittest.TestCase):
    def test_completed_cycle_and_real_solution_edit(self):
        result = verdict(fixture("cycle.jsonl"), ["solution.go"], ["solution.go"], 1)
        self.assertTrue(result["valid"])
        self.assertFalse(result["tests_passed"])
        self.assertEqual(len(result["tool_calls"]), 3)

    def test_opencode_2_4_shell_tool_counts_as_running_tests(self):
        transcript = fixture("cycle.jsonl").replace('"tool":"bash"', '"tool":"shell"')
        self.assertIn('"tool":"shell"', transcript)
        result = verdict(transcript, ["solution.go"], ["solution.go"], 1)
        self.assertTrue(result["run_tests"])
        self.assertTrue(result["valid"])

    def test_prose_is_not_a_tool_call(self):
        result = verdict(fixture("no-tools.jsonl"), ["solution.go"], ["solution.go"], 0)
        self.assertFalse(result["valid"])
        self.assertFalse(result["tool_cycle"])

    def test_editing_no_solution_is_invalid(self):
        result = verdict(fixture("no-solution-edit.jsonl"), ["notes.txt"], ["solution.go"], 1)
        self.assertTrue(result["tool_cycle"])
        self.assertFalse(result["valid"])

    def test_noop_solution_edit_is_invalid(self):
        self.assertFalse(verdict(fixture("cycle.jsonl"), [], ["solution.go"], 0)["valid"])

    def test_denied_or_pending_tools_do_not_count(self):
        transcript = fixture("cycle.jsonl").replace('"completed"', '"error"')
        self.assertFalse(verdict(transcript, ["solution.go"], ["solution.go"], 0)["tool_cycle"])

    def test_duplicates_and_malformed_lines(self):
        transcript = fixture("cycle.jsonl") * 2 + "not-json\n"
        result = verdict(transcript, ["solution.go"], ["solution.go"], 0)
        self.assertEqual(len(result["tool_calls"]), 3)
        self.assertEqual(result["malformed_lines"], 1)

    def test_shell_test_detection_is_not_prose_matching(self):
        self.assertEqual(bash_actions('echo "go test ./..."'), (False, False, False))
        self.assertEqual(bash_actions("cat solution.go && go test ./..."), (True, False, True))
        self.assertTrue(bash_actions("GOPROXY=off go -C src test ./...")[2])
        self.assertFalse(bash_actions("go version")[2])
        self.assertTrue(bash_actions("sed -i 's/a/b/' solution.go")[1])

    def test_diff_captures_solution_bytes(self):
        with tempfile.TemporaryDirectory() as temp:
            before, after = Path(temp) / "before", Path(temp) / "after"
            before.mkdir(); after.mkdir()
            for root in (before, after):
                (root / "solution.go").write_text("package example\n")
            self.assertEqual(file_diff(before, after), ([], ""))
            (after / "solution.go").write_text("package example\nconst Value = 42\n")
            changed, diff = file_diff(before, after)
            self.assertEqual(changed, ["solution.go"])
            self.assertIn("+const Value = 42", diff)


class ExerciseTests(unittest.TestCase):
    @unittest.skipUnless(os.environ.get("QUALIFY_GO_CHECK") == "1", "set QUALIFY_GO_CHECK=1 for offline Go compilation")
    def test_all_stubs_and_tests_compile_offline(self):
        version = subprocess.check_output(["go", "version"], text=True)
        self.assertIn("go1.27.5 ", version)
        entries = json.loads((HERE / "exercises.json").read_text())["exercises"]
        env = {**os.environ, "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local", "GOWORK": "off"}
        for entry in entries:
            with self.subTest(exercise=entry["exercise"]):
                result = subprocess.run(["go", "test", "-run", "^$", "./..."],
                                        cwd=HERE / "exercises" / entry["exercise"], env=env,
                                        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=120)
                self.assertEqual(result.returncode, 0, result.stdout)

    def test_twenty_prompts_have_309_words_and_only_allowed_source_text(self):
        manifest = json.loads((HERE / "exercises.json").read_text())
        self.assertEqual(len(manifest["exercises"]), 20)
        self.assertEqual(len({e["exercise"] for e in manifest["exercises"]}), 20)
        for entry in manifest["exercises"]:
            with self.subTest(exercise=entry["exercise"]):
                exercise = HERE / "exercises" / entry["exercise"]
                prompt = (exercise / "prompt.md").read_text()
                expected = "\n\n".join((exercise / p).read_text().rstrip() for p in entry["prompt_sources"]) + "\n"
                self.assertEqual(prompt, expected)
                self.assertGreaterEqual(len(prompt.split()), 309)
                self.assertEqual(len(prompt.split()), entry["words"])
                self.assertTrue(all(Path(p).name in ("introduction.md", "instructions.md", "instructions.append.md")
                                    for p in entry["prompt_sources"]))
                for name in ["go.mod", *entry["solution_files"], *entry["test_files"]]:
                    self.assertTrue((exercise / name).is_file(), name)
                self.assertFalse((exercise / ".meta/example.go").exists())
                self.assertNotIn("require", (exercise / "go.mod").read_text())
        self.assertIn("MIT", (HERE / "exercises/LICENSE").read_text())


class JSONTests(unittest.TestCase):
    def test_ten_calls_write_answers_and_summary_without_retry(self):
        seen = []
        def fake_api(path, request):
            self.assertEqual(path, "/api/chat")
            seen.append(request)
            props = request["format"]["properties"]["functions"]["properties"]
            answer = {"functions": {name: "func F() {}" for name in props}, "helpers": ""}
            return {"done": True, "message": {"content": json.dumps(answer)}}
        with tempfile.TemporaryDirectory() as temp, patch("qualify.common.api", side_effect=fake_api):
            result = json_run("qwen3:32b", Path(temp))
            self.assertTrue(result["pass"])
            self.assertEqual(len(seen), 10)
            records = [json.loads(l) for l in (Path(temp) / "answers.jsonl").read_text().splitlines()]
            self.assertEqual(len(records), 10)
            self.assertEqual(json.loads((Path(temp) / "summary.json").read_text())["passed"], 10)
            for record in records:
                self.assertIn("request", record)
                self.assertIn("response", record)

    def test_each_call_has_exact_required_slots(self):
        calls = [json.loads(line) for line in (HERE / "json-inputs.jsonl").read_text().splitlines()]
        self.assertEqual(len(calls), 10)
        self.assertEqual(len({r["source"] for r in calls}), 9)
        self.assertTrue(any(len(c["input"]["slots"]) > 1 for c in calls))
        optional_seen = False
        for call in calls:
            slots = call["input"]["slots"]
            schema = fill_schema(slots)
            Draft202012Validator.check_schema(schema)
            functions = schema["properties"]["functions"]
            names = [s["name"] for s in slots]
            self.assertEqual(functions["required"], names)
            self.assertEqual(set(functions["properties"]), set(names))
            self.assertIs(functions["additionalProperties"], False)
            validator = Draft202012Validator(schema)
            answer = {"functions": {s["name"]: None if s["optional"] else "func F() {}" for s in slots}, "helpers": ""}
            self.assertTrue(validator.is_valid(answer))
            extra = copy.deepcopy(answer); extra["functions"]["Invented"] = ""
            self.assertFalse(validator.is_valid(extra))
            missing = copy.deepcopy(answer); del missing["functions"][names[0]]
            self.assertFalse(validator.is_valid(missing))
            for slot in slots:
                nullable = copy.deepcopy(answer); nullable["functions"][slot["name"]] = None
                self.assertEqual(validator.is_valid(nullable), slot["optional"])
                optional_seen |= slot["optional"]
        self.assertTrue(optional_seen)

    def test_request_pins_context_and_low_reasoning(self):
        request = chat_request("gpt-oss:20b", "input", {"type": "object"})
        self.assertEqual(request["think"], "low")
        self.assertEqual(request["options"], {"num_ctx": 65536, "num_predict": 8192})
        self.assertEqual(chat_request("gpt-oss:20b", "input", {}, "high")["think"], "high")
        self.assertEqual(candidate("ollama/qwen3:32b-nothink-32k")[1], "qwen3:32b-nothink-32k")

    def test_records_schema_errors_truncation_and_transport_failure(self):
        request = {"format": {"type": "object", "required": ["value"]}}
        for response, passed in [({"done": True, "message": {"content": '{"value":1}'}}, True),
                                 ({"done": True, "message": {"content": '{}'}}, False),
                                 ({"done": True, "message": {"content": 'not json'}}, False),
                                 ({"done": True, "done_reason": "length", "message": {"content": '{"value":1}'}}, False)]:
            with patch("qualify.common.api", return_value=response):
                self.assertEqual(answer_record(request)["passed"], passed)
        with patch("qualify.common.api", side_effect=OSError("connection failed")):
            record = answer_record(request)
            self.assertFalse(record["passed"])
            self.assertIn("connection failed", record["error"])


class ProbeTests(unittest.TestCase):
    def test_summary_from_recorded_answers(self):
        records = [json.loads(line) for line in fixture("probe-answers.jsonl").splitlines()]
        result = probe_summary(records)
        off = result["modes"]["off"]
        self.assertIs(off["const"]["enforced_in_probe"], True)
        self.assertIs(off["additionalProperties"]["enforced_in_probe"], False)
        self.assertIsNone(off["type_list"]["enforced_in_probe"])
        self.assertIsNone(off["required"]["enforced_in_probe"])
        self.assertTrue(result["modes"]["on"]["const"]["reasoning_observed"])
        self.assertEqual(result["requests"], 10)

    def test_probe_controls_obey_and_counterexamples_break_target_rule(self):
        fixtures = list(cases())
        self.assertEqual(len(fixtures), 8)
        for case in fixtures:
            answer = json.loads(case["prompt"].split(": ", 1)[1])
            self.assertEqual(Draft202012Validator(case["schema"]).is_valid(answer), case["kind"] == "obey")

    def test_reasoning_modes(self):
        self.assertEqual(reasoning_modes("gpt-oss:20b", {}), [("low", "low"), ("high", "high")])
        self.assertEqual(reasoning_modes("qwen3:32b", {}), [("off", False), ("on", True)])
        self.assertEqual(reasoning_modes("qwen3:14b", {}), [("off", False), ("on", True)])
        self.assertEqual(reasoning_modes("rnj-1:8b", {}), [("default", None)])


class GateTests(unittest.TestCase):
    def test_small_candidate_order_modelfiles_and_setup_match_candidates(self):
        expected = [
            ("qwen3:14b", "qwen3:14b-nothink-32k", False),
            ("qwen3:4b-instruct-2507-q4_K_M", "qwen3:4b-instruct-2507-32k", None),
            ("qwen2.5-coder:7b", "qwen2.5-coder:7b-32k", None),
            ("qwen3:8b", "qwen3:8b-nothink-32k", False),
            ("qwen2.5-coder:14b", "qwen2.5-coder:14b-32k", None),
            ("qwen3:32b", "qwen3:32b-nothink-32k", False),
            ("mistral-small3.2:24b", "mistral-small3.2:24b-32k", None),
        ]
        self.assertEqual(list(CANDIDATES)[:len(expected)], [base for base, _, _ in expected])
        setup = (ROOT / "checkout/runner/linux/setup.sh").read_text()
        loop = 'if [ "$MODELS" != none ]; then\n' + setup.split('if [ "$MODELS" != none ]; then\n', 1)[1]
        loop = loop.split('\n. /etc/experiment.env', 1)[0]
        # Execute only the selection loop, with a recorder replacing every command it invokes.
        script = 'ollama() { printf "%s\\n" "$*"; }\nROOT=$1\nMODELS=$2\n' + loop
        for base, alias, think in expected:
            with self.subTest(model=base):
                self.assertEqual(CANDIDATES[base], (alias, 32768, think))
                self.assertEqual(candidate("ollama/" + alias), (base, alias, 32768, think))
                modelfile = ROOT / "checkout/runner/models" / (alias.replace(":", "-") + ".Modelfile")
                # These files deliberately use only literal, single-line Modelfile instructions.
                commands = [tokens for line in modelfile.read_text().splitlines()
                            if (tokens := shlex.split(line, comments=True))]
                wanted = [["FROM", base], ["PARAMETER", "num_ctx", "32768"]]
                if think is False:
                    wanted.append(["SYSTEM", "/no_think"])
                self.assertEqual(commands, wanted)
                output = subprocess.check_output(["bash", "-eu", "-c", script, "setup-cases", str(ROOT), base], text=True)
                self.assertEqual(output.splitlines()[0], f"pull {base}")
                self.assertIn(f"create {alias} -f {modelfile}", output.splitlines())

    def test_thinking_off_reaches_both_request_paths(self):
        for base in ("qwen3:32b", "qwen3:14b", "qwen3:8b"):
            with self.subTest(model=base):
                _, alias, _, _ = candidate(base)
                model = opencode_settings(base, 250)["provider"]["ollama"]["models"][alias]
                self.assertEqual(model["options"], {"reasoningEffort": "none"})
                self.assertEqual(model["limit"], {"context": 32768, "output": 8192})
                request = chat_request(base, "input", {})
                self.assertIs(request["think"], False)
                self.assertEqual(request["options"], {"num_ctx": 32768, "num_predict": 8192})
                self.assertIs(chat_request(base, "input", {}, True)["think"], True)
        for base in ("qwen2.5-coder:14b", "mistral-small3.2:24b",
                     "qwen3:4b-instruct-2507-q4_K_M", "qwen2.5-coder:7b"):
            with self.subTest(model=base):
                alias = candidate(base)[1]
                self.assertNotIn("think", chat_request(base, "input", {}))
                self.assertNotIn("options", opencode_settings(base, 250)["provider"]["ollama"]["models"][alias])

    def test_pinned_cli_version_output(self):
        for version in ("opencode v2.4.0\n", "2.4.0\n"):
            with patch("qualify.run.subprocess.check_output", side_effect=[version, "go version go1.27.5 linux/amd64\n"]):
                check_versions()
        with patch("qualify.run.subprocess.check_output", return_value="opencode v2.4.1\n"):
            with self.assertRaises(SystemExit):
                check_versions()

    def test_19_real_cycles_pass_even_when_tests_fail(self):
        runs = [{"read_edit_valid": True, "tested_after_edit": True, "tests_passed": False} for _ in range(19)]
        runs.append({"read_edit_valid": False, "tested_after_edit": False})
        with tempfile.TemporaryDirectory() as temp:
            calibration = Path(temp) / "calibration.json"
            calibration.write_text(json.dumps({"test_run_threshold": .95}))
            result = summarize(runs, {"pass": True}, {"pass": True}, {}, calibration_file=calibration)
            self.assertTrue(result["pass"])
            self.assertEqual(result["tests"]["passed"], 0)
            runs[0]["read_edit_valid"] = False
            self.assertFalse(summarize(runs, {"pass": True}, {"pass": True}, {}, calibration_file=calibration)["pass"])

    def test_gpu_requires_same_model_context_full_offload_and_single_48gb_board(self):
        alias = "qwen3:32b-64k"
        text = f"NAME ID SIZE PROCESSOR CONTEXT UNTIL\n{alias} abc 23 GB 100% GPU 65536 59 minutes\n"
        ps = {"models": [{"name": alias, "size": 23, "size_vram": 23, "context_length": 65536}]}
        smi = "0, NVIDIA A40, 46068\n"
        self.assertTrue(gpu_verdict(alias, 65536, text, ps, smi)["pass"])
        for bad_text, bad_ps, bad_smi in [(text.replace("100% GPU", "10%/90% CPU/GPU"), ps, smi),
                                           (text.replace("65536", "32768"), ps, smi),
                                           (text, {}, smi), (text, ps, smi + smi),
                                           (text, ps, "0, RTX 4090, 24564\n")]:
            self.assertFalse(gpu_verdict(alias, 65536, bad_text, bad_ps, bad_smi)["pass"])

    def test_config_uses_bare_settings_and_pinned_alias(self):
        config = opencode_settings("rnj-1:8b", 250)
        self.assertEqual(config["agents"]["build"]["steps"], 250)
        self.assertFalse(any(config["experimental"].values()))
        self.assertFalse(config["lsp"])
        self.assertEqual(config["mcp"], {})
        self.assertNotIn("instructions", config)
        self.assertEqual(config["permission"]["external_directory"], "deny")
        model = config["provider"]["ollama"]["models"]["rnj-1:8b-32k"]
        self.assertEqual(model["limit"], {"context": 32768, "output": 8192})

    def test_low_alias_preserves_template_except_default_level(self):
        modelfile = (ROOT / "checkout/runner/models/gpt-oss-20b-low-64k.Modelfile").read_text()
        template = modelfile.split('TEMPLATE """', 1)[1].rsplit('"""', 1)[0]
        self.assertEqual(template.count("Reasoning: low"), 1)
        self.assertEqual(hashlib.sha256(template.replace("Reasoning: low", "Reasoning: medium").encode()).hexdigest(),
                         "fa6710a93d78da62641e192361344be7a8c0a1c3737f139cf89f20ce1626b99c")


if __name__ == "__main__":
    unittest.main()
