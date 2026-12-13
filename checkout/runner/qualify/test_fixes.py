"""Qualification regressions using hand-written transcripts and mocked measurements."""
import contextlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from qualify import candidate as candidate_runner
from qualify.gate import summarize, write_calibration
from qualify.verdict import verdict


def tool(name, given, output="", status="completed", **state):
    return json.dumps({"type": "tool_use", "part": {"tool": name, "state": {
        "status": status, "input": given, "output": output, **state}}}) + "\n"


READ = tool("read", {"filePath": "solution.go"}, "package example")
EDIT = tool("edit", {"filePath": "solution.go"}, "Edit applied")


class PreflightTests(unittest.TestCase):
    def test_metadata_keeps_raw_identity_and_marks_incomplete_metadata_failed(self):
        show = {"template": "template text", "parameters": "num_ctx 65536", "details": {"quantization_level": "Q4"}}
        for tags, passed in (({"models": [{"name": "gpt-oss:20b-64k", "digest": "digest"}]}, True),
                             ({"models": []}, False)):
            with tempfile.TemporaryDirectory() as temp, patch.object(candidate_runner, "api", side_effect=[show, tags]):
                out = Path(temp)
                record = candidate_runner.model_metadata("gpt-oss:20b-64k", out)
                self.assertEqual(record["pass"], passed)
                self.assertEqual(record["context"], 65536)
                self.assertEqual(json.loads((out / "model-show.json").read_text()), show)
                self.assertEqual(json.loads((out / "model-tags.json").read_text()), tags)

    def test_warmup_is_one_short_request_with_shared_context_and_thinking(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(candidate_runner, "api", return_value={"done": True}) as api:
            result = candidate_runner.warm_model("gpt-oss:20b", Path(temp))
            self.assertTrue(result["pass"])
            api.assert_called_once()
            request = api.call_args.args[1]
            self.assertNotIn("format", request)
            self.assertEqual(request["think"], "low")
            self.assertEqual(request["options"], {"num_ctx": 65536, "num_predict": 16})
        with tempfile.TemporaryDirectory() as temp, patch.object(candidate_runner, "api", side_effect=RuntimeError("offline")):
            self.assertFalse(candidate_runner.warm_model("gpt-oss:20b", Path(temp))["pass"])


class VerdictFixTests(unittest.TestCase):
    def judge(self, transcript):
        return verdict(transcript, ["solution.go"], ["solution.go"], 1)

    def test_shell_wrappers_run_tests_after_solution_edit(self):
        for shell in ("sh", "bash"):
            with self.subTest(shell=shell):
                result = self.judge(READ + EDIT + tool("shell", {
                    "command": shell + " -c 'go test ./...'"}, "ok  example  0.003s\n"))
                self.assertTrue(result["read_edit_valid"])
                self.assertTrue(result["tested_after_edit"])

    def test_skipped_test_is_not_execution(self):
        for command, output in (("false && go test ./...", ""),
                                ("if false; then go test ./...; fi; echo skipped", "skipped\n"),
                                ("if false; then go test ./...; else echo FAIL; fi", "FAIL\n"),
                                ("if true; then echo FAIL; else go test ./...; fi", "FAIL\n"),
                                ("echo 'go test ./...'", "go test ./...\n")):
            with self.subTest(command=command):
                result = self.judge(READ + EDIT + tool("shell", {"command": command}, output))
                self.assertTrue(result["read_edit_valid"])
                self.assertFalse(result["tested_after_edit"])
                self.assertFalse(result["run_tests"])

    def test_test_before_edit_does_not_count_after_edit(self):
        result = self.judge(READ + tool("shell", {"command": "go test ./..."}, "FAIL example\n") + EDIT)
        self.assertTrue(result["read_edit_valid"])
        self.assertTrue(result["run_tests"])
        self.assertFalse(result["tested_after_edit"])

    def test_read_must_precede_solution_edit(self):
        for transcript in (EDIT + READ, READ + tool("edit", {"filePath": "notes.txt"})):
            self.assertFalse(self.judge(transcript)["read_edit_valid"])

    def test_later_solution_edit_needs_another_test(self):
        transcript = READ + EDIT + tool("shell", {"command": "go test ./..."}, "FAIL\n") + EDIT
        self.assertFalse(self.judge(transcript)["tested_after_edit"])

    def test_actions_inside_one_shell_call_keep_their_order(self):
        for command, tested in (("cat solution.go; sed -i 's/a/b/' solution.go; go test ./...", True),
                                ("cat solution.go; go test ./...; sed -i 's/a/b/' solution.go", False)):
            result = self.judge(tool("shell", {"command": command}, "FAIL example\n"))
            self.assertTrue(result["read_edit_valid"])
            self.assertEqual(result["tested_after_edit"], tested)

    def test_errors_and_incomplete_calls_are_retained(self):
        transcript = READ + tool("edit", {"filePath": "solution.go"}, status="error", error="permission denied")
        transcript += tool("shell", {"command": "go test ./..."}, status="running")
        result = self.judge(transcript)
        self.assertEqual(len(result["tool_calls"]), 3)
        self.assertEqual(len(result["errored_calls"]), 2)
        self.assertEqual(result["errored_calls"][0]["tool"], "edit")
        self.assertEqual(result["errored_calls"][0]["error"], "permission denied")
        self.assertIn("running", result["errored_calls"][1]["error"])
        self.assertFalse(result["read_edit_valid"])

    def test_call_updates_use_the_final_status(self):
        pending = json.loads(tool("read", {"filePath": "solution.go"}, status="running"))
        pending["part"]["callID"] = "r1"
        completed = json.loads(READ)
        completed["part"]["callID"] = "r1"
        result = self.judge(json.dumps(pending) + "\n" + json.dumps(completed) + "\n" + EDIT)
        self.assertEqual(len(result["tool_calls"]), 2)
        self.assertEqual(result["errored_calls"], [])
        self.assertTrue(result["read_edit_valid"])

    def test_test_output_before_edit_cannot_prove_a_later_conditional_test(self):
        result = self.judge(READ + tool("shell", {"command":
            "go test ./...; sed -i 's/a/b/' solution.go; if false; then go test ./...; fi"}, "FAIL example\n"))
        self.assertTrue(result["read_edit_valid"])
        self.assertFalse(result["tested_after_edit"])

    def test_shell_prose_and_copy_source_are_not_solution_edits(self):
        for command in ("echo solution.go > notes.txt", "cp solution.go notes.txt"):
            self.assertFalse(self.judge(READ + tool("shell", {"command": command}))["read_edit_valid"])

    def test_json_test_output_and_patch_solution_target(self):
        transcript = READ + tool("apply_patch", {"patchText": "*** Begin Patch\n*** Update File: solution.go\n*** End Patch"})
        transcript += tool("shell", {"command": "go test -json ./..."}, '{"Action":"fail","Package":"example"}\n')
        self.assertTrue(self.judge(transcript)["tested_after_edit"])

    def test_test_in_executed_branch_counts(self):
        for command in ("if true; then go test ./...; fi", "if false; then echo skipped; else go test ./...; fi"):
            result = self.judge(READ + EDIT + tool("shell", {"command": command}, "FAIL example\n"))
            self.assertTrue(result["tested_after_edit"])


class CandidateFixTests(unittest.TestCase):
    def measure(self, records, calibrate=False, failed_part=None):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        root = Path(self.temporary.name)
        order = []

        def part(name):
            def measure(*args):
                order.append(name)
                if name == failed_part:
                    raise RuntimeError(name + " failed")
                return {"pass": True, "alias": "gpt-oss:20b-64k"}
            return measure

        def exercise(model, name, out):
            order.append("exercise")
            saved = json.loads(next(root.glob("runs/checkout/qualification/*/summary.json")).read_text())
            self.assertEqual(set(saved["preflight"]), {"metadata", "warmup", "gpu", "json"})
            return records[len([x for x in order if x == "exercise"]) - 1].copy()

        calibration = root / "calibration.json"
        with patch.object(candidate_runner, "ROOT", root), \
             patch.object(candidate_runner, "model_metadata", side_effect=part("metadata")), \
             patch.object(candidate_runner, "warm_model", side_effect=part("warmup")), \
             patch.object(candidate_runner, "gpu_run", side_effect=part("gpu")), \
             patch.object(candidate_runner, "json_run", side_effect=part("json")), \
             patch.object(candidate_runner, "exercise_run", side_effect=exercise), \
             patch.object(candidate_runner, "capture"), contextlib.redirect_stdout(io.StringIO()):
            result = candidate_runner.run("gpt-oss:20b-64k" if calibrate else "qwen3:32b",
                                          calibrate=calibrate, calibration_file=calibration)
        return result, order, calibration

    def test_no_calibrated_floor_means_no_early_stop(self):
        result, order, _ = self.measure([{"read_edit_valid": False}] * 20)
        self.assertEqual(order[:4], ["metadata", "warmup", "gpu", "json"])
        self.assertEqual(order.count("exercise"), 20)
        self.assertIsNone(result["stop_reason"])
        for record in result["exercises"]:
            for key in ("seconds", "steps", "tool_calls", "errored_calls", "read_edit_valid",
                        "tested_after_edit", "solution_changed", "tests_passed", "timed_out"):
                self.assertIn(key, record)

    def test_missing_tests_do_not_count_toward_stop(self):
        records = [{"read_edit_valid": True, "tested_after_edit": False}] * 20
        result, order, _ = self.measure(records)
        self.assertEqual(order.count("exercise"), 20)
        self.assertIsNone(result["stop_reason"])

    def test_failed_preflight_part_is_recorded_and_other_parts_still_run(self):
        for name in ("metadata", "warmup", "gpu", "json"):
            with self.subTest(part=name):
                result, order, _ = self.measure([{"read_edit_valid": False}] * 20, failed_part=name)
                self.assertEqual(order[:4], ["metadata", "warmup", "gpu", "json"])
                self.assertFalse(result["preflight"][name]["pass"])
                self.assertIn(name + " failed", result["preflight"][name]["error"])
                self.assertFalse(result["pass"])

    def test_exact_stop_when_the_calibrated_floor_cannot_be_reached(self):
        # Floors 15 of 20 (read and edit) and 5 of 20 (tests): the sixth read-and-edit failure makes 15 impossible.
        records = [{"read_edit_valid": False, "tested_after_edit": True}] + [
            {"read_edit_valid": True, "tested_after_edit": True}] * 4
        records += [{"read_edit_valid": False, "tested_after_edit": True}] * 15
        floors = {"models": {}, "read_edit_threshold": 15, "test_run_threshold": 0.25}
        original = candidate_runner.run

        def run_with_floors(model, calibrate=False, calibration_file=None):
            Path(calibration_file).write_text(json.dumps(floors))
            return original(model, calibrate=calibrate, calibration_file=calibration_file)
        with patch.object(candidate_runner, "run", side_effect=run_with_floors):
            result, order, _ = self.measure(records)
        self.assertEqual(order.count("exercise"), 10)
        self.assertEqual(result["stop_reason"], "the calibrated floor can no longer be reached")

    def test_failed_calibration_preflight_does_not_update_threshold(self):
        result, order, path = self.measure([{"read_edit_valid": False}] * 20,
                                           calibrate=True, failed_part="gpu")
        self.assertEqual(order.count("exercise"), 20)
        self.assertFalse(result["calibration_written"])
        self.assertFalse(path.exists())

    def test_calibration_runs_all_twenty_and_records_test_share(self):
        records = [{"read_edit_valid": False, "tested_after_edit": False}] * 5
        records += [{"read_edit_valid": True, "tested_after_edit": True}] * 15
        result, order, path = self.measure(records, calibrate=True)
        self.assertEqual(order.count("exercise"), 20)
        self.assertIsNone(result["stop_reason"])
        self.assertEqual(result["gate"]["test_runs"]["share"], .75)
        self.assertEqual(json.loads(path.read_text())["models"]["gpt-oss:20b-64k"]["share"], .75)


class GateFixTests(unittest.TestCase):
    def test_calibration_threshold_comes_from_strongest_alias_after_both_models(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "calibration.json"
            runs = [{"tested_after_edit": i < 6} for i in range(20)]
            write_calibration("gpt-oss:20b-64k", runs, path, "strongest-record")
            self.assertIsNone(json.loads(path.read_text())["test_run_threshold"])
            write_calibration("qwen3-coder:30b-64k", [{"tested_after_edit": True}] * 20, path, "middle-record")
            self.assertEqual(json.loads(path.read_text())["test_run_threshold"], .3)

    def test_gate_requires_calibration_and_19_read_edits(self):
        runs = [{"read_edit_valid": True, "tested_after_edit": True}] * 19 + [{"read_edit_valid": False}]
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "calibration.json"
            result = summarize(runs, {"pass": True}, {"pass": True}, {}, calibration_file=path)
            self.assertEqual(result["gate"]["test_runs"]["status"], "not judged")
            self.assertIsNone(result["pass"])
            path.write_text(json.dumps({"test_run_threshold": .95}))
            self.assertTrue(summarize(runs, {"pass": True}, {"pass": True}, {}, calibration_file=path)["pass"])
            runs[0] = {"read_edit_valid": False}
            self.assertFalse(summarize(runs, {"pass": True}, {"pass": True}, {}, calibration_file=path)["pass"])

    def test_test_threshold_is_independent_of_read_edits_and_test_success(self):
        runs = [{"read_edit_valid": True, "tested_after_edit": i < 12, "tests_passed": False} for i in range(20)]
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "calibration.json"
            path.write_text(json.dumps({"test_run_threshold": .6}))
            self.assertTrue(summarize(runs, {"pass": True}, {"pass": True}, {}, calibration_file=path)["pass"])
            path.write_text(json.dumps({"test_run_threshold": .65}))
            self.assertFalse(summarize(runs, {"pass": True}, {"pass": True}, {}, calibration_file=path)["pass"])


class ToolParityTests(unittest.TestCase):
    def test_qualification_denies_the_runner_s_tools(self):
        from model_settings import DENIED_TOOLS
        from qualify.run import opencode_settings
        permission = opencode_settings("qwen3:14b", 250)["permission"]
        self.assertEqual(set(DENIED_TOOLS), {"execute", "webfetch", "websearch", "subagent", "question"})
        for tool in DENIED_TOOLS:
            self.assertEqual(permission.get(tool), "deny", tool)
