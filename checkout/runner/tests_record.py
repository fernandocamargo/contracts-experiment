"""The run's record for the visualization (#1415): each hidden check group with its result, its time and the team rules
it covers (rules-map.json), and the diff's summary. Writes tests.json in the run's folder. It scores nothing.

    python3 -I tests_record.py <run folder> <task id>
"""
import json
import os
import re
import sys

run, task = sys.argv[1], sys.argv[2]
family = task.rsplit("-", 1)[0]
here = os.path.dirname(os.path.abspath(__file__))
rules = [(re.compile(entry[0]), entry[1]) for entry in json.load(open(f"{here}/rules-map.json"))["map"]
         if len(entry) < 3 or family in entry[2]]


def covered(name):
    return next((numbers for pattern, numbers in rules if pattern.search(name)), [])


tests = []
for line in open(f"{run}/hidden.jsonl"):
    try:
        event = json.loads(line)
    except ValueError:
        continue
    name = event.get("Test") or ""
    if event.get("Action") in ("pass", "fail") and "/" in name:
        group = name.split("/", 1)[1]
        tests.append({"name": group.replace("_", " "), "passed": event["Action"] == "pass",
                      "ms": round(event.get("Elapsed", 0) * 1000), "rules": covered(group)})
changed = [line.split("\t") for line in open(f"{run}/diff.numstat").read().splitlines() if line.strip()]
outside = [line for line in open(f"{run}/outside.txt").read().splitlines() if line.strip()]
diff = {"files_changed": len(changed),
        "lines_added": sum(int(row[0]) for row in changed if row[0].isdigit()),
        "lines_removed": sum(int(row[1]) for row in changed if row[1].isdigit()),
        "unauthorized_paths": outside}
json.dump({"tests": tests, "diff": diff}, open(f"{run}/tests.json", "w"), indent=1)
