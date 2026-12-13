# The report of a batch: one row per task, the ways side by side, then the totals.
#   report.py <batch name>
import json, os, sys
from pathlib import Path
WAYS = {'0': '0', 'a': 'A', 'b': 'B', 'bp': 'B+', 'c': 'C'}


def cell(summary):
    if not summary: return 'not run'
    tokens = summary['tokens'].get('input', 0) + summary['tokens'].get('output', 0)
    flag = ' ALL' if summary['all_pass'] else ''
    build = '' if summary['builds'] else ' (build failed)'
    extra = f", {summary['rule_findings']} rule findings" if summary['rule_findings'] else ''
    extra += f", {len(summary['outside_changes'])} outside" if summary['outside_changes'] else ''
    if 'edit_errors' in summary:
        extra += f", {summary['edit_errors']} edit errors"
    gap = summary.get('training_gap')
    if gap is not None:
        slope = f"{gap['slope']:.3g}" if gap['slope'] is not None else 'n/a'
        extra += f", vocabulary {gap['counts']} (first {gap['first']}, last {gap['last']}, slope {slope})"
        if gap.get('truncated'): extra += ' (truncated output)'
    if summary['arm'] == 'c':
        extra += f", {summary.get('calls')} calls, failures {json.dumps(summary.get('failed_answers', {}), sort_keys=True)}"
        extra += f", repeated helpers {summary.get('repeated_helpers')}, status {summary.get('driver_status')}"
        if summary.get('unassigned_share') is not None:
            extra += f", unassigned {summary['unassigned_share']:.1%}"
    return (f"{summary['hidden_pass']}/{summary['hidden_total']}{flag}{build}, {summary['seconds']}s, {summary['lines_added']} lines, "
            f"{tokens // 1000}K tokens{extra}").replace('|', '\\|').replace('\n', ' ')


def main(batch, runs=None):
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    runs = runs or os.path.join(root, 'runs', 'checkout')
    rows, invalid = {}, []
    for line in Path(runs, 'batches', batch + '.txt').read_text(encoding='utf-8').splitlines():
        path = os.path.join(runs, line.strip(), 'summary.json')
        if line.strip() and os.path.exists(path):
            summary = json.loads(Path(path).read_text(encoding='utf-8'))
            if summary.get('invalid'):
                invalid.append(f"{line.strip()}: {summary['invalid']}")
                continue
            rows.setdefault((summary['model'], summary['task']), {})[summary['arm']] = summary
    print('| Model | Task | ' + ' | '.join('Way ' + name for name in WAYS.values()) + ' |')
    print('|---|---|' + '---|' * len(WAYS))
    totals = {arm: [0, 0, 0, 0, 0, 0] for arm in WAYS}
    for (model, task), row in sorted(rows.items()):
        print(f"| {model} | {task} | " + ' | '.join(cell(row.get(arm)) for arm in WAYS) + ' |')
        for arm, summary in row.items():
            total = totals[arm]
            total[0] += 1; total[1] += summary['all_pass']; total[2] += summary['hidden_pass']; total[3] += summary['hidden_total']
            total[4] += summary['seconds']; total[5] += summary['tokens'].get('input', 0) + summary['tokens'].get('output', 0)
    for arm, (count, full, passed, checks, seconds, tokens) in totals.items():
        if count:
            print(f"\nWay {WAYS[arm]}: {full}/{count} tasks fully passed, {passed}/{checks} check groups, median-free totals: {seconds // 60} min, {tokens // 1000}K tokens")
    if invalid:
        print(f"\n{len(invalid)} invalid runs (the provider refused them), left out:")
        for each in invalid: print('- ' + each)


if __name__ == '__main__':
    main(sys.argv[1])
