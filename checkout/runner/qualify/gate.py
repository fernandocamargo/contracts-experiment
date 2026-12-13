"""Qualification thresholds and the two independent GPU residency observations."""
import csv
import io
import json
from pathlib import Path
import re

from qualify.common import CALIBRATION_FILE, CALIBRATION_MODELS, write_json


def gpu_verdict(alias, context, ps_text, ps_api, smi_csv, command_ok=True):
    # Ollama 0.30.10's ps columns end with PROCESSOR, CONTEXT and UNTIL.
    rows = [line.split() for line in ps_text.splitlines()[1:] if line.strip()]
    cli = any(row[0] == alias and re.search(r"\b100%\s+GPU\s+" + str(context) + r"\b", " ".join(row))
              for row in rows)
    loaded = [m for m in ps_api.get("models", []) if m.get("name", m.get("model")) == alias]
    resident = len(loaded) == 1 and loaded[0].get("context_length") == context
    resident = resident and loaded[0].get("size", 0) > 0 and loaded[0].get("size_vram") == loaded[0].get("size")
    try:
        gpus = list(csv.reader(io.StringIO(smi_csv.strip())))
        # A40/A6000 class boards expose roughly 46 GiB in nvidia-smi.
        one_48gb = len(gpus) == 1 and 45000 <= int(gpus[0][-1].strip()) <= 50000
    except (ValueError, IndexError):
        one_48gb = False
    return {"pass": bool(command_ok and cli and resident and one_48gb),
            "cli_100_percent_gpu_at_context": cli, "api_full_residency_at_context": bool(resident),
            "one_48gb_gpu": one_48gb, "commands_ok": command_ok}


def write_calibration(alias, verdicts, path, source):
    if alias not in CALIBRATION_MODELS or len(verdicts) != 20:
        raise ValueError("calibration requires an admitted alias and all 20 exercises")
    path = Path(path)
    calibration = json.loads(path.read_text()) if path.exists() else {"models": {}}
    count = sum(bool(v.get("tested_after_edit")) for v in verdicts)
    read_edit = sum(bool(v.get("read_edit_valid")) for v in verdicts)
    calibration["models"][alias] = {"count": count, "total": 20, "share": count / 20,
                                    "read_edit": read_edit, "source": str(source)}
    # The relative gate (#1499, the committee's round 2): in each part, a candidate must reach the lower of the two
    # admitted models' counts. The rule was fixed before the candidates' reruns; only its numbers come from here.
    complete = all(model in calibration["models"] for model in CALIBRATION_MODELS)
    models = [calibration["models"][model] for model in CALIBRATION_MODELS] if complete else []
    calibration["rule"] = "the lower admitted count in each part"
    calibration["test_run_threshold"] = min(m["share"] for m in models) if complete else None
    calibration["read_edit_threshold"] = (
        min(m.get("read_edit", 20) for m in models) if complete else None)
    path.parent.mkdir(parents=True, exist_ok=True)
    write_json(path, calibration)


def summarize(verdicts, json_summary, gpu, metadata, calibration_file=CALIBRATION_FILE):
    valid = sum(bool(v.get("read_edit_valid")) for v in verdicts)
    tested = sum(bool(v.get("tested_after_edit")) for v in verdicts)
    total = len(verdicts)
    threshold = None
    read_edit_threshold = 19
    path = Path(calibration_file)
    if path.exists():
        calibration = json.loads(path.read_text())
        threshold = calibration.get("test_run_threshold")
        read_edit_threshold = calibration.get("read_edit_threshold") or 19
        if threshold is not None and (isinstance(threshold, bool) or not isinstance(threshold, (float, int))
                                      or not 0 <= threshold <= 1):
            raise ValueError("calibration test-run threshold must be between 0 and 1")
    share = tested / total if total else 0
    parts = {"read_edit": {"count": valid, "total": total, "threshold": read_edit_threshold,
                           "pass": total == 20 and valid >= read_edit_threshold,
                           # The original gate, reported beside the relative one (#1499).
                           "original_pass": total == 20 and valid >= 19},
             "test_runs": {"count": tested, "total": total, "share": share, "threshold": threshold,
                           "status": "not judged" if threshold is None else "judged",
                           "pass": None if threshold is None else total == 20 and share >= threshold},
             "json": json_summary, "gpu": gpu}
    passed = False if any(p.get("pass") is False for p in parts.values()) else (
        True if all(p.get("pass") is True for p in parts.values()) else None)
    return {"model": metadata, "gate": parts, "pass": passed,
            "tests": {"passed": sum(v.get("tests_passed", False) for v in verdicts),
                      "total": len(verdicts), "part_of_gate": False}}
