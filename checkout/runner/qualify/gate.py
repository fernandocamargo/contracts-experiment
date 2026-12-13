"""Qualification thresholds and the two independent GPU residency observations."""
import csv
import io
import re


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


def summarize(verdicts, json_summary, gpu, metadata):
    cycles = [v for v in verdicts if v.get("tool_cycle")]
    valid = [v for v in cycles if v.get("solution_changed")]
    # The same set of at least 19 runs must meet both tool-cycle and real-edit rules.
    parts = {"tool_cycles": {"count": len(cycles), "total": len(verdicts),
                              "pass": len(verdicts) == 20 and len(cycles) >= 19},
             "real_edits": {"count": len(valid), "total": len(verdicts),
                            "pass": len(verdicts) == 20 and len(valid) >= 19},
             "json": json_summary, "gpu": gpu}
    return {"model": metadata, "gate": parts, "pass": all(p.get("pass") is True for p in parts.values()),
            "tests": {"passed": sum(v.get("tests_passed", False) for v in verdicts),
                      "total": len(verdicts), "part_of_gate": False}}
