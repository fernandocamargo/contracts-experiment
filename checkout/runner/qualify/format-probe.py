#!/usr/bin/env python3
"""Paired counterexamples and controls for four structured-output keywords."""
import sys
from pathlib import Path
sys.path[0] = str(Path(__file__).resolve().parent.parent)

import json
from qualify.common import (api, answer_record, candidate, chat_request, fresh_output,
                            pod_only, write_json)
from qualify.probe import cases, reasoning_modes, summarize


def run(model, out):
    _, alias, _, _ = candidate(model)
    show = api("/api/show", {"model": alias})
    write_json(out / "model.json", show)
    records = []
    with (out / "answers.jsonl").open("w") as stream:
        for mode, think in reasoning_modes(model, show):
            for case in cases():
                request = chat_request(model, case["prompt"], case["schema"], think)
                record = {**case, "mode": mode, **answer_record(request)}
                stream.write(json.dumps(record, ensure_ascii=False) + "\n")
                stream.flush()
                records.append(record)
    write_json(out / "summary.json", summarize(records))


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: format-probe.py <model> <out>")
    pod_only()
    run(sys.argv[1], fresh_output(sys.argv[2]))
