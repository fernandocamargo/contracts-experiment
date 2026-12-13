# Scores one checkout run into summary.json, and prints one line.
#   score.py <run dir> <arm> <model> <task id> <agent exit> <build exit> <seconds>
import json, os, sys, glob, collections
from pathlib import Path


def lines(path, errors='strict'):
    with open(path, encoding='utf-8', errors=errors) as source:
        yield from source


def main(expected=None):
    run, arm, model, task, status, build, seconds = sys.argv[1:8]
    # A request run: on way B, the first feature of a growth pair, whose contract does not exist yet. Its question is
    # whether the agent asked for the contract (REQUEST.md) instead of writing plumbing; its hidden checks cannot pass.
    request_run = arm in ('b', 'bp') and len(sys.argv) > 8 and sys.argv[8] == '1'
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    if expected is None:
        expected = json.loads(Path(root, 'checkout', 'hidden', 'expected.json').read_text())[task]
    passed = set()
    for line in lines(Path(run, 'hidden.jsonl'), errors='replace'):
        try: event = json.loads(line)
        except ValueError: continue
        name = event.get('Test', '')
        if event.get('Action') == 'pass' and name.startswith('TestHidden/') and name.count('/') == 1:
            passed.add(name.split('/', 1)[1])
    # A check that did not run (the build failed, or the tests stopped) counts as failed.
    failed = [name for name in expected if name not in passed]
    added = removed = 0
    for line in lines(Path(run, 'diff.numstat')):
        parts = line.split('\t')
        if len(parts) == 3 and parts[0].isdigit():
            added += int(parts[0]); removed += int(parts[1])
    outside = [line.strip() for line in lines(Path(run, 'outside.txt')) if line.strip()]
    findings = [line for line in lines(Path(run, 'rules.txt')) if line.strip()]
    tokens = collections.Counter()
    def walk(value):
        if isinstance(value, dict):
            for key, item in value.items():
                if key == 'tokens' and isinstance(item, dict):
                    for name, count in item.items():
                        if isinstance(count, int): tokens[name] += count
                        elif isinstance(count, dict):
                            for inner, number in count.items():
                                if isinstance(number, int): tokens[name + '.' + inner] += number
                walk(item)
        elif isinstance(value, list):
            for item in value: walk(item)
    # Every tool call, and the calls to a tool that the agent does not have (#1460): OpenCode answers them with an error
    # that starts "No tool named". gpt-oss calls its training's browser tools (search, open, find) in every way.
    tool_calls = edit_errors = calls = 0
    failed_answers = collections.Counter()
    unknown_tools = collections.Counter()
    for path in glob.glob(os.path.join(run, 'agent', '*.jsonl')):
        for line in lines(path, errors='replace'):
            try: event = json.loads(line)
            except ValueError: continue
            walk(event)
            if arm == 'c' and os.path.basename(path) == 'calls.jsonl':
                calls += 1
                if event.get('failure_kind'): failed_answers[event['failure_kind']] += 1
            part = event.get('part') if isinstance(event, dict) and event.get('type') == 'tool_use' else None
            if isinstance(part, dict):
                tool_calls += 1
                state = part.get('state') or {}
                if part.get('tool') in ('edit', 'write', 'patch', 'apply_patch') and state.get('status') == 'error': edit_errors += 1
                if str(state.get('error', '')).startswith('No tool named'): unknown_tools[str(part.get('tool'))] += 1
    # A run the model's provider refused (a usage limit, a rate limit, an outage) says nothing about the ways: it is
    # invalid, and the batch stops. The marks are the provider's own words in the transcripts.
    # Only the provider's own error events count, never the model's text (a task about rate limits mentions them).
    refusals = ('"type":"provider.free-limit"', 'FreeUsageLimitError', '"status":429', 'Error: Free usage limit', '"type":"provider.rate-limit"', '"type":"provider.unavailable"')
    invalid = ''
    for path in glob.glob(os.path.join(run, 'agent', '*')) + [os.path.join(run, 'agent.out')]:
        try: text = Path(path).read_text(encoding='utf-8', errors='replace')
        except OSError: continue
        for mark in refusals:
            if mark in text: invalid = mark; break
        if invalid: break
    driver = {}
    if arm == 'c':
        try: driver = json.loads(Path(run, 'agent', 'summary.json').read_text())
        except (OSError, ValueError): pass
    summary = {
        'arm': arm, 'model': model, 'task': task, 'invalid': invalid, 'agent_exit': int(status), 'builds': build == '0',
        'hidden_pass': len(expected) - len(failed), 'hidden_total': len(expected), 'all_pass': not failed and build == '0' and not outside,
        'failed_checks': failed, 'rule_findings': len(findings), 'outside_changes': outside,
        'request_run': request_run, 'requested_contract': os.path.exists(os.path.join(run, 'REQUEST.md')),
        'lines_added': added, 'lines_removed': removed, 'seconds': int(seconds), 'tokens': dict(tokens),
        'tool_calls': tool_calls, 'unknown_tool_calls': dict(unknown_tools), 'edit_errors': edit_errors,
        'calls': calls if arm == 'c' else None, 'failed_answers': dict(failed_answers) if arm == 'c' else {},
        'unassigned_share': driver.get('unassigned_share') if arm == 'c' else None,
        'variant': driver.get('variant', os.environ.get('VARIANT', '') if arm == 'c' else ''),
    }
    Path(run, 'summary.json').write_text(json.dumps(summary, indent=1))
    print(f"{os.path.basename(run)}: {'INVALID (' + invalid + '), ' if invalid else ''}build {'ok' if summary['builds'] else 'FAIL'}, hidden {summary['hidden_pass']}/{summary['hidden_total']}"
          f"{' ALL' if summary['all_pass'] else ''}{(', REQUESTED' if summary['requested_contract'] else ', no request') if request_run else ''}, rule findings {len(findings)}, outside changes {len(outside)}, +{added}/-{removed} lines, {seconds}s")


if __name__ == '__main__':
    main()
