# The report of a batch: one row per task, the ways side by side, then the totals.
#   report.py <batch name>
import json, os, sys, collections
from pathlib import Path
WAYS = {'0': '0', 'a': 'A', 'b': 'B', 'bp': 'B+', 'c': 'C'}
BUILD_COMMANDS = ('build', 'vet', 'test', 'generate', 'check')


def command_counts(counts):
    return ', '.join(f"{name} {counts[name] if counts[name] is not None else 'unknown'}" for name in BUILD_COMMANDS)


def cell(summary):
    if not summary: return 'not run'
    tokens = summary['tokens'].get('input', 0) + summary['tokens'].get('output', 0)
    flag = ' ALL' if summary['all_pass'] else ''
    build = '' if summary['builds'] else ' (build failed)'
    extra = f", {summary['rule_findings']} rule findings" if summary['rule_findings'] else ''
    extra += f", {len(summary['outside_changes'])} outside" if summary['outside_changes'] else ''
    if 'edit_errors' in summary:
        extra += f", {summary['edit_errors']} edit errors"
    measured = summary.get('build_runs')
    if summary['arm'] == 'c':
        extra += ', build runs not applicable'
    elif measured is not None:
        extra += f", agent commands ({command_counts(measured['agent'])}), harness commands ({command_counts(measured['harness'])})"
        extra += ', after last edit: ' + ', '.join(
            f"{name} {'yes' if measured[name + '_after_last_edit'] else 'no'}" for name in ('build', 'test'))
    else:
        extra += ', build runs not measured'
    gap = summary.get('training_gap')
    if gap is not None:
        slope = f"{gap['slope']:.3g}" if gap['slope'] is not None else 'n/a'
        extra += f", vocabulary {gap['counts']} (first {gap['first']}, last {gap['last']}, slope {slope})"
        if gap.get('truncated'): extra += ' (truncated output)'
    if summary['arm'] == 'c':
        extra += f", {summary.get('calls')} calls, failures {json.dumps(summary.get('failed_answers', {}), sort_keys=True)}"
        extra += f", repeated helpers {summary.get('repeated_helpers')}, dropped quotes {summary.get('dropped_quotes')}, status {summary.get('driver_status')}"
        if summary.get('unassigned_share') is not None:
            extra += f", unassigned {summary['unassigned_share']:.1%}"
    return (f"{summary['hidden_pass']}/{summary['hidden_total']}{flag}{build}, {summary['seconds']}s, {summary['lines_added']} lines, "
            f"{tokens // 1000}K tokens{extra}").replace('|', '\\|').replace('\n', ' ')


def main(batch, runs=None):
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    runs = runs or os.path.join(root, 'runs', 'checkout')
    rows, invalid, grouped = {}, [], {}
    failures = collections.Counter()
    for line in Path(runs, 'batches', batch + '.txt').read_text(encoding='utf-8').splitlines():
        path = os.path.join(runs, line.strip(), 'summary.json')
        if line.strip() and os.path.exists(path):
            summary = json.loads(Path(path).read_text(encoding='utf-8'))
            failures[summary.get('failure_class', 'unclassified')] += 1
            if summary.get('invalid'):
                invalid.append(f"{line.strip()}: {summary['invalid']}")
                continue
            rows.setdefault((summary['model'], summary['task']), {})[summary['arm']] = summary
            grouped.setdefault((summary['model'], summary['arm']), []).append(summary)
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
    print('\nCommand counts per model and way. Agent entries show runs with a command / measured runs (shell calls); '
          'generate includes the direct generator, check means check.sh. Scripts are counted as check calls, without expanding their subprocesses. '
          'After-edit flags also use check.sh evidence of a build or test.')
    print('\n| Model | Way | Fully passed | Agent commands | Harness command calls | Build after last edit | Test after last edit |')
    print('|---|---|---|---|---|---|---|')
    for (model, arm), summaries in sorted(grouped.items()):
        passed = f"{sum(summary['all_pass'] for summary in summaries)}/{len(summaries)}"
        measured = [summary['build_runs'] for summary in summaries if summary.get('build_runs') is not None]
        if arm == 'c':
            values = ['not applicable'] * 4
        elif not measured:
            values = ['not measured'] * 4
        else:
            count = len(measured)
            agent = ', '.join(f"{name} {sum(item['agent'][name] > 0 for item in measured)}/{count} "
                              f"({sum(item['agent'][name] for item in measured)})" for name in BUILD_COMMANDS)
            harness = {name: (sum(item['harness'][name] for item in measured)
                             if all(item['harness'][name] is not None for item in measured) else None)
                       for name in BUILD_COMMANDS}
            values = [agent, command_counts(harness)] + [
                f"{sum(item[name + '_after_last_edit'] for item in measured)}/{count}" for name in ('build', 'test')]
        print(f"| {model} | {WAYS[arm]} | {passed} | " + ' | '.join(values) + ' |')
    if failures:
        print('\nFailure classes: ' + ', '.join(f'{name} {count}' for name, count in sorted(failures.items())))
    if invalid:
        print(f"\n{len(invalid)} invalid runs (the provider refused them), left out:")
        for each in invalid: print('- ' + each)


if __name__ == '__main__':
    main(sys.argv[1])
