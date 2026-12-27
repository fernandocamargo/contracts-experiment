"""The collector for the visualization (#1415): one run's files into one event stream, events.ndjson.

    python3 -I collect.py <run folder> [--redact] [--out <file>]

Each line is {"seq", "ts_ms", "arm", "run_id", "phase", "kind", "payload"}, in time order. The sources:

- agent/phase*.jsonl: OpenCode's events (kind "step", "tool", "text")
- agent/phase*.stderr: OpenCode's server log with --print-logs (kind "server": plugin loading, permissions, compaction)
- agent/loop-events.ndjson: the loop's events (kind "loop")
- agent/hook-events.ndjson: the after-edit checks (kind "hook")
- tests.json and summary.json: the end of the run (kind "verdict")

--redact keeps the timings, the tokens, the tools, the checks and the outcomes, and removes what a publication must not
show: the text that the model read or wrote, file contents, edits, commands, the task's text, and every local path. It
writes events.redacted.ndjson unless --out names a file.
"""
import glob
import json
import os
import re
import sys

HOME = re.compile(r"/Users/[^\s\"'\\]*")
LOGFMT = re.compile(r'(\w[\w.]*)=("(?:[^"\\]|\\.)*"|\S+)')
SERVER = re.compile(r"plugin|permission|evaluate|compaction|denied", re.I)


def relative(value):
    value = str(value or "")
    found = re.search(r"((?:checkout|arms)/.*)$", value)
    return found.group(1) if found else HOME.sub("…", value)


def opencode(path, phase):
    for line in open(path, errors="replace"):
        try:
            event = json.loads(line)
        except ValueError:
            continue
        part = event.get("part", {})
        if event["type"] == "step_finish":
            yield event["timestamp"], phase, "step", {"reason": part.get("reason"), "tokens": part.get("tokens", {})}
        elif event["type"] == "tool_use":
            state = part.get("state", {})
            given = state.get("input", {}) or {}
            output = state.get("output", "") or ""
            report = output.split("[harness post-edit check]", 1)[1].strip() if "[harness post-edit check]" in output else None
            times = state.get("time") or {}
            yield event["timestamp"], phase, "tool", {
                "tool": part.get("tool"), "status": state.get("status"), "path": relative(given.get("path")) if given.get("path") else None,
                "query": given.get("query") or given.get("pattern"), "command": given.get("command"),
                "ms": (times.get("end", 0) - times.get("start", 0)) if times else None,
                "output": output.split("[harness post-edit check]", 1)[0].strip(), "report": report,
                "edit": {key: given[key] for key in ("oldString", "newString", "content", "patchText") if key in given} or None}
        elif event["type"] == "text":
            yield event["timestamp"], phase, "text", {"text": part.get("text", "")}


def server(path, phase):
    from datetime import datetime
    for line in open(path, errors="replace"):
        fields = {key: value.strip('"') for key, value in LOGFMT.findall(line)}
        if not SERVER.search(fields.get("msg") or fields.get("message") or ""):
            continue
        stamp = fields.get("timestamp") or fields.get("time")
        try:
            moment = int(datetime.fromisoformat(stamp.replace("Z", "+00:00")).timestamp() * 1000)
        except (AttributeError, ValueError):
            continue
        yield moment, phase, "server", {key: fields[key] for key in fields if key not in ("timestamp", "time")}


def ndjson(path):
    if not os.path.exists(path):
        return
    for line in open(path, errors="replace"):
        try:
            yield json.loads(line)
        except ValueError:
            continue


def collect(run):
    summary = json.load(open(f"{run}/summary.json")) if os.path.exists(f"{run}/summary.json") else {}
    arm = {"a": "A", "b": "B", "bp": "B+"}.get(summary.get("arm"), summary.get("arm"))
    events = []
    for path in sorted(glob.glob(f"{run}/agent/phase*.jsonl")):
        events += list(opencode(path, os.path.basename(path).split(".")[0]))
    for path in sorted(glob.glob(f"{run}/agent/phase*.stderr")):
        events += list(server(path, os.path.basename(path).split(".")[0]))
    for event in ndjson(f"{run}/agent/loop-events.ndjson"):
        moment = event.pop("ts_ms", None)
        if moment is not None:
            events.append((moment, event.get("phase"), "loop", event))
    for event in ndjson(f"{run}/agent/hook-events.ndjson"):
        moment = event.pop("ts_ms", None)
        if moment is not None:
            event["files"] = [relative(name) for name in event.get("files", [])]
            events.append((moment, None, "hook", event))
    events.sort(key=lambda item: item[0])
    end = (events[-1][0] + 1) if events else 0
    if events and summary.get("seconds"):
        end = max(end, events[0][0] + int(summary["seconds"]) * 1000)  # the run's real end, not its last event
    tests = json.load(open(f"{run}/tests.json")) if os.path.exists(f"{run}/tests.json") else {}
    verdict = {key: summary.get(key) for key in ("builds", "hidden_pass", "hidden_total", "all_pass", "rule_findings",
                                                 "lines_added", "lines_removed", "seconds", "invalid")}
    verdict.update({key: summary[key] for key in ('failure_class', 'failure_reasons', 'phase_outcomes', 'hidden_diagnostics') if key in summary})
    verdict.update(tests)
    events.append((end, None, "verdict", verdict))
    run_id = os.path.basename(os.path.normpath(run))
    return [{"seq": seq, "ts_ms": moment, "arm": arm, "run_id": run_id, "phase": phase, "kind": kind, "payload": payload}
            for seq, (moment, phase, kind, payload) in enumerate(events)], summary


def redact(events, summary):
    """Remove every text, content and path that a publication must not show. Keep the shape of the run."""
    for event in events:
        payload = event["payload"]
        if event["kind"] == "tool":
            payload["output_lines"] = len(payload.pop("output", "").splitlines())
            edit = payload.pop("edit", None)
            payload["edit_lines"] = sum(len(str(value).splitlines()) for value in edit.values()) if edit else 0
            report = payload.pop("report", None)
            payload["report_rules"] = sorted(set(re.findall(r"\[([RB]\d{2})\]", report))) if report else None
            payload["report_ok"] = (" OK" in report and "FAIL" not in report and "VIOLATION" not in report) if report else None
            payload.pop("command", None)
            payload.pop("query", None)
            payload["path"] = ("…/" + os.path.basename(payload["path"])) if payload.get("path") else None
        elif event["kind"] == "text":
            event["payload"] = {"chars": len(payload.get("text", ""))}
        elif event["kind"] == "server":
            kept = {key: value for key, value in payload.items() if key in ("level", "msg", "message", "action", "effect", "id")}
            if "id" in kept:
                kept["id"] = os.path.basename(kept["id"])
            event["payload"] = {key: HOME.sub("…", value) for key, value in kept.items()}
        elif event["kind"] == "hook":
            payload["files"] = ["…/" + os.path.basename(name) for name in payload.get("files", [])]
        elif event["kind"] == "loop":
            payload.pop("log", None)
            payload.pop("model", None)
        elif event["kind"] == "verdict":
            diff = payload.get("diff", {})
            if diff:
                diff["unauthorized_paths"] = len(diff.get("unauthorized_paths", []))
    model = (summary.get("model") or "").split("/")[-1]
    for event in events:
        event["run_id"] = f"{event['arm']}-{model}-{summary.get('task', '')}"
    return events


if __name__ == "__main__":
    arguments = sys.argv[1:]
    run = arguments[0]
    hide = "--redact" in arguments
    out = arguments[arguments.index("--out") + 1] if "--out" in arguments else \
        os.path.join(run, "events.redacted.ndjson" if hide else "events.ndjson")
    events, summary = collect(run)
    if hide:
        events = redact(events, summary)
    with open(out, "w") as handle:
        for event in events:
            handle.write(json.dumps(event, ensure_ascii=False) + "\n")
    print(f"{len(events)} events -> {out}")
