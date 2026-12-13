"""Record preflight checks before exercises, with an in-process early stop."""
import sys
from pathlib import Path
if __name__ == "__main__":
    sys.path[0] = str(Path(__file__).resolve().parent.parent)

import argparse
from datetime import datetime, timezone
import json
import os
import time

from model_settings import SETTINGS
from qualify.common import (CALIBRATION_FILE, CALIBRATION_MODELS, HERE, ROOT, api,
                            candidate, capture, chat_request, fresh_output, pod_only, write_json)
from qualify.gate import gpu_verdict, summarize, write_calibration
from qualify.json import run as json_run
from qualify.run import run as exercise_run


def model_metadata(model, out):
    base, alias, context, think = candidate(model)
    show = api("/api/show", {"model": alias})
    write_json(out / "model-show.json", show)
    tags = api("/api/tags")
    write_json(out / "model-tags.json", tags)
    tag = next((t for t in tags["models"] if t["name"] == alias), {})
    metadata = {"base": base, "alias": alias, "digest": tag.get("digest"),
                "quantization": show.get("details", {}).get("quantization_level"),
                "template": show.get("template"), "parameters": show.get("parameters"),
                "context": context, "reasoning": think, "settings": SETTINGS[alias]}
    metadata["pass"] = all(metadata[k] for k in ("digest", "quantization", "template"))
    if not metadata["pass"]:
        metadata["error"] = "model metadata is incomplete"
    return metadata


def warm_model(model, out):
    request = chat_request(model, "Reply OK.", {})
    del request["format"]
    request["options"]["num_predict"] = 16
    record = {"request": request}
    start = time.monotonic()
    try:
        record["response"] = api("/api/chat", request)
        record["pass"] = record["response"].get("done") is True
    except Exception as error:
        record.update(error=str(error), **{"pass": False})
    record["seconds"] = round(time.monotonic() - start, 3)
    write_json(out / "warmup.json", record)
    return record


def gpu_run(model, out):
    _, alias, context, _ = candidate(model)
    ps_status, ps_text = capture(["ollama", "ps"], out / "ollama-ps.txt")
    smi_status, _ = capture(["nvidia-smi"], out / "nvidia-smi.txt")
    csv_status, smi_csv = capture(["nvidia-smi", "--query-gpu=index,name,memory.total", "--format=csv,noheader,nounits"],
                                 out / "gpus.csv")
    ps = {}
    try:
        ps = api("/api/ps")
        write_json(out / "ollama-ps.json", ps)
    except Exception as error:
        write_json(out / "ollama-ps.json", {"error": str(error)})
        ps_status = 1
    result = gpu_verdict(alias, context, ps_text, ps, smi_csv,
                         not (ps_status or smi_status or csv_status))
    write_json(out / "summary.json", result)
    return result


def run(model, calibrate=False, calibration_file=CALIBRATION_FILE):
    _, alias, _, _ = candidate(model)
    if calibrate and alias not in CALIBRATION_MODELS:
        raise ValueError("calibration requires gpt-oss:20b-64k or qwen3-coder:30b-64k")
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S.%fZ")
    out = fresh_output(ROOT / "runs/checkout/qualification" / f"{stamp}-{alias.replace(':', '_')}")
    print(out, flush=True)
    records, preflight = [], {}
    summary = {"mode": "calibration" if calibrate else "candidate", "model": {"alias": alias},
               "preflight": preflight, "exercises": records, "stop_reason": None,
               "calibration_file": str(calibration_file)}
    capture(["git", "-C", str(ROOT), "rev-parse", "HEAD"], out / "revision.txt")
    write_json(out / "summary.json", summary)
    for name, measure in (("metadata", lambda: model_metadata(model, out)),
                          ("warmup", lambda: warm_model(model, out)),
                          ("gpu", lambda: gpu_run(model, fresh_output(out / "gpu"))),
                          ("json", lambda: json_run(model, fresh_output(out / "json")))):
        try:
            preflight[name] = measure()
        except (Exception, SystemExit) as error:
            preflight[name] = {"pass": False, "error": str(error)}
        if name == "metadata":
            summary["model"].update(preflight[name])
        write_json(out / "summary.json", summary)

    entries = json.loads((HERE / "exercises.json").read_text())["exercises"]
    if len(entries) != 20:
        raise ValueError("exactly 20 exercises required")
    (out / "exercises").mkdir()
    invalid = untested = 0
    floors = {}
    if not calibrate and Path(calibration_file).exists():
        known = json.loads(Path(calibration_file).read_text())
        if known.get("read_edit_threshold") is not None and known.get("test_run_threshold") is not None:
            floors = {"read_edit": int(known["read_edit_threshold"]),
                      "test_runs": round(known["test_run_threshold"] * 20)}
    for entry in entries:
        exercise = entry["exercise"]
        print(f"{alias}: {exercise}", flush=True)
        exercise_out = fresh_output(out / "exercises" / exercise)
        record = {"model": alias, "exercise": exercise, "steps": 0, "tool_calls": [],
                  "errored_calls": [], "read_edit_valid": False, "tested_after_edit": False,
                  "solution_changed": False, "tests_passed": False, "timed_out": False}
        start = time.monotonic()
        try:
            record.update(exercise_run(model, exercise, exercise_out))
        except (Exception, SystemExit) as error:
            record["error"] = str(error)
        record.setdefault("seconds", round(time.monotonic() - start, 3))
        write_json(exercise_out / "verdict.json", record)
        records.append(record)
        invalid += not record["read_edit_valid"]
        untested += not record["tested_after_edit"]
        # The exact early stop (#1499): stop only when the floor can no longer be reached. With no calibrated floor,
        # every exercise runs.
        left = len(entries) - len(records)
        stop = bool(floors) and left > 0 and (
            len(records) - invalid + left < floors["read_edit"] or len(records) - untested + left < floors["test_runs"])
        if stop:
            summary["stop_reason"] = "the calibrated floor can no longer be reached"
        write_json(out / "summary.json", summary)
        if stop:
            break
    if calibrate:
        if all(part.get("pass") is True for part in preflight.values()):
            write_calibration(alias, records, calibration_file, out)
            summary["calibration_written"] = True
        else:
            summary["calibration_written"] = False
            summary["calibration_error"] = "preflight failed; threshold was not updated"
    summary.update(summarize(records, preflight["json"], preflight["gpu"], summary["model"],
                             calibration_file=calibration_file))
    if any(part.get("pass") is not True for part in preflight.values()):
        summary["pass"] = False
    write_json(out / "summary.json", summary)
    print(json.dumps({"out": str(out), "pass": summary["pass"],
                      "test_run_share": summary["gate"]["test_runs"]["share"],
                      "test_run_status": summary["gate"]["test_runs"]["status"],
                      "stop_reason": summary["stop_reason"]}), flush=True)
    return summary


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--calibrate", action="store_true", help="measure an admitted alias without early stop")
    parser.add_argument("--calibration-file", type=Path, default=CALIBRATION_FILE)
    parser.add_argument("model")
    args = parser.parse_args()
    pod_only()
    if os.geteuid() != 0:
        raise SystemExit("Run candidate.sh as root.")
    # Prevent two candidates sharing the GPU or agent-owned cache concurrently.
    import fcntl
    with open("/srv/cells/qualification.lock", "w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        run(args.model, calibrate=args.calibrate, calibration_file=args.calibration_file)
