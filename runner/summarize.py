# Summarizes one run into summary.json, and prints one line.
import json, sys, os, collections
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parent))
from failure_taxonomy import agent_phase, hidden_events
run, arm, model, index, status, build, seconds = sys.argv[1:8]
passed, failed = collections.Counter(), collections.Counter()
events, hidden = hidden_events(os.path.join(run, 'hidden.jsonl'), build_ok=build == '0')
for event in events:
    test = event.get('Test', '')
    if event.get('Action') in ('pass', 'fail') and test.count('/') >= 2:
        rule = test.split('/')[1]
        (passed if event['Action'] == 'pass' else failed)[rule] += 1
total_pass, total_fail = sum(passed.values()), sum(failed.values())
added = removed = 0
for line in open(os.path.join(run, 'diff.numstat'), encoding='utf-8'):
    parts = line.split('\t')
    if len(parts) == 3 and parts[0].isdigit():
        added += int(parts[0]); removed += int(parts[1])
findings = [l for l in open(os.path.join(run, 'rules.txt'), encoding='utf-8') if l.strip() and 'exit status' not in l]
tokens = collections.Counter()
for line in open(os.path.join(run, 'transcript.jsonl'), encoding='utf-8', errors='replace'):
    try: event = json.loads(line)
    except ValueError: continue
    def walk(value):
        if isinstance(value, dict):
            for key, item in value.items():
                if key == 'tokens' and isinstance(item, dict):
                    for name, count in item.items():
                        if isinstance(count, int): tokens[name] += count
                walk(item)
        elif isinstance(value, list):
            for item in value: walk(item)
    walk(event)
summary = {'arm': arm, 'model': model, 'task': int(index), 'agent_exit': int(status), 'builds': build == '0',
  'hidden_pass': total_pass, 'hidden_fail': total_fail, 'all_pass': total_fail == 0 and total_pass > 0,
  'by_rule_fail': dict(failed), 'rule_findings': len(findings), 'lines_added': added, 'lines_removed': removed,
  'seconds': int(seconds), 'tokens': dict(tokens)}
agent = agent_phase(status)
phases = {'agent': agent, 'build': 'ok' if build == '0' else 'skipped' if build == 'skipped' else 'failed', 'hidden_tests': hidden['status']}
# Precedence follows the recorded phases, then evaluator and test outcomes.
signals = [('timeout', agent == 'timeout'), ('agent_exit', agent == 'exit_error'),
           ('build_fail', build not in ('0', 'skipped')), ('evaluator_error', hidden['status'] in ('evaluator_error', 'timeout')),
           ('hidden_not_run', hidden['status'] in ('not_run', 'incomplete')),
           ('hidden_test_fail', bool(total_fail))]
reasons = [name for name, present in signals if present]
summary.update(phase_outcomes=phases, failure_class=reasons[0] if reasons else 'ok',
               failure_reasons=reasons, hidden_diagnostics=hidden)
json.dump(summary, open(os.path.join(run, 'summary.json'), 'w'), indent=1)
print(f"{os.path.basename(run)}: build {'ok' if summary['builds'] else 'FAIL'}, hidden {total_pass}/{total_pass+total_fail}, rule findings {len(findings)}, +{added}/-{removed} lines, {seconds}s")
