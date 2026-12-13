"""Run and record one candidate; no automatic candidate selection or model pull."""
import sys
from pathlib import Path
if __name__ == "__main__":
    sys.path[0] = str(Path(__file__).resolve().parent.parent)

from datetime import datetime, timezone
import json
import os

from qualify.common import HERE, ROOT, api, candidate, capture, fresh_output, pod_only, write_json
from qualify.gate import gpu_verdict, summarize
from qualify.json import run as json_run
from qualify.run import run as exercise_run


def run(model):
    base, alias, context, think = candidate(model)
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S.%fZ")
    out = fresh_output(ROOT / "runs/checkout/qualification" / f"{stamp}-{alias.replace(':', '_')}")
    print(out, flush=True)
    show = api("/api/show", {"model": alias})
    write_json(out / "model-show.json", show)
    tag = next((t for t in api("/api/tags")["models"] if t["name"] == alias), {})
    metadata = {"base": base, "alias": alias, "digest": tag.get("digest"),
                "quantization": show.get("details", {}).get("quantization_level"),
                "template": show.get("template"), "parameters": show.get("parameters"),
                "context": context, "reasoning": think}
    if not all(metadata[k] for k in ("digest", "quantization", "template")):
        raise RuntimeError("model metadata is incomplete")
    entries = json.loads((HERE / "exercises.json").read_text())["exercises"]
    records = []
    (out / "exercises").mkdir()
    for entry in entries:
        exercise = entry["exercise"]
        print(f"{alias}: {exercise}", flush=True)
        exercise_out = fresh_output(out / "exercises" / exercise)
        try:
            record = exercise_run(model, exercise, exercise_out)
        except Exception as error:
            record = {"model": alias, "exercise": exercise, "error": str(error),
                      "valid": False, "tool_cycle": False, "solution_changed": False,
                      "tests_passed": False}
            write_json(exercise_out / "verdict.json", record)
        records.append(record)
    json_summary = json_run(model, fresh_output(out / "json"))
    # keep_alive on the last fill keeps precisely this model/context resident for ps.
    gpu_out = fresh_output(out / "gpu")
    ps_status, ps_text = capture(["ollama", "ps"], gpu_out / "ollama-ps.txt")
    smi_status, _ = capture(["nvidia-smi"], gpu_out / "nvidia-smi.txt")
    csv_status, smi_csv = capture(["nvidia-smi", "--query-gpu=index,name,memory.total", "--format=csv,noheader,nounits"],
                                 gpu_out / "gpus.csv")
    ps = {}
    try:
        ps = api("/api/ps")
        write_json(gpu_out / "ollama-ps.json", ps)
    except Exception as error:
        write_json(gpu_out / "ollama-ps.json", {"error": str(error)})
        ps_status = 1
    gpu = gpu_verdict(alias, context, ps_text, ps, smi_csv,
                      not (ps_status or smi_status or csv_status))
    summary = summarize(records, json_summary, gpu, metadata)
    capture(["git", "-C", str(ROOT), "rev-parse", "HEAD"], out / "revision.txt")
    write_json(out / "summary.json", summary)
    print(json.dumps({"out": str(out), "pass": summary["pass"]}), flush=True)
    return summary


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: candidate.sh <model>")
    pod_only()
    if os.geteuid() != 0:
        raise SystemExit("Run candidate.sh as root.")
    # Prevent two candidates sharing the GPU or agent-owned cache concurrently.
    import fcntl
    with open("/srv/cells/qualification.lock", "w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        run(sys.argv[1])
