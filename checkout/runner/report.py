# The report of a batch: one row per task, both ways side by side, then the totals.
#   report.py <batch name>
import json, os, sys
root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
runs = os.path.join(root, 'runs', 'checkout')
rows, invalid = {}, []
for line in open(os.path.join(runs, 'batches', sys.argv[1] + '.txt')):
    path = os.path.join(runs, line.strip(), 'summary.json')
    if line.strip() and os.path.exists(path):
        summary = json.load(open(path))
        if summary.get('invalid'):
            invalid.append(f"{line.strip()}: {summary['invalid']}")
            continue
        rows.setdefault((summary['model'], summary['task']), {})[summary['arm']] = summary
def cell(summary):
    if not summary: return 'not run'
    tokens = summary['tokens'].get('input', 0) + summary['tokens'].get('output', 0)
    flag = ' ALL' if summary['all_pass'] else ''
    build = '' if summary['builds'] else ' (build failed)'
    extra = f", {summary['rule_findings']} rule findings" if summary['rule_findings'] else ''
    extra += f", {len(summary['outside_changes'])} outside" if summary['outside_changes'] else ''
    return f"{summary['hidden_pass']}/{summary['hidden_total']}{flag}{build}, {summary['seconds']}s, {summary['lines_added']} lines, {tokens // 1000}K tokens{extra}"
print(f"| Model | Task | Way A | Way B | Way B+ |\n|---|---|---|---|---|")
totals = {'a': [0, 0, 0, 0, 0, 0], 'b': [0, 0, 0, 0, 0, 0], 'bp': [0, 0, 0, 0, 0, 0]}
for key in sorted(rows):
    model, task = key
    print(f"| {model} | {task} | {cell(rows[key].get('a'))} | {cell(rows[key].get('b'))} | {cell(rows[key].get('bp'))} |")
    for arm, summary in rows[key].items():
        total = totals[arm]
        total[0] += 1; total[1] += summary['all_pass']; total[2] += summary['hidden_pass']; total[3] += summary['hidden_total']
        total[4] += summary['seconds']; total[5] += summary['tokens'].get('input', 0) + summary['tokens'].get('output', 0)
for arm, (count, full, passed, checks, seconds, tokens) in totals.items():
    if count:
        print(f"\nWay {arm.upper().replace('BP', 'B+')}: {full}/{count} tasks fully passed, {passed}/{checks} check groups, median-free totals: {seconds // 60} min, {tokens // 1000}K tokens")
if invalid:
    print(f"\n{len(invalid)} invalid runs (the provider refused them), left out:")
    for each in invalid: print('- ' + each)
