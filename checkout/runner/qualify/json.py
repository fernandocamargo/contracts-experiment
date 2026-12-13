#!/usr/bin/env python3
"""Ten preselected public fill calls, with the driver's narrowed schema."""
# Keep this executable's name from shadowing the standard library's json module.
import sys
from pathlib import Path
if __name__ == "__main__":
    sys.path[0] = str(Path(__file__).resolve().parent.parent)
import json

from qualify.common import HERE, answer_record, chat_request, fill_schema, fresh_output, pod_only, write_json


def run(model, out):
    inputs = [json.loads(line) for line in (HERE / "json-inputs.jsonl").read_text().splitlines()]
    if len(inputs) != 10:
        raise ValueError("exactly ten fill inputs required")
    records = []
    with (out / "answers.jsonl").open("w") as stream:
        for number, call in enumerate(inputs, 1):
            schema = fill_schema(call["input"]["slots"])
            request = chat_request(model, json.dumps(call["input"], ensure_ascii=False), schema)
            record = answer_record(request)
            record.update(number=number, source=call["source"], line=call["line"], owner=call["owner"])
            stream.write(json.dumps(record, ensure_ascii=False) + "\n")
            stream.flush()
            records.append(record)
    summary = {"total": len(records), "passed": sum(r["passed"] for r in records),
               "schema_valid": sum(r["schema_valid"] for r in records)}
    summary["pass"] = summary["passed"] == 10
    write_json(out / "summary.json", summary)
    return summary


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: json.py <model> <out>")
    pod_only()
    run(sys.argv[1], fresh_output(sys.argv[2]))
