# Summarizes one run into summary.json, and prints one line.
import json, sys, os, collections
run, arm, model, index, status, build, seconds = sys.argv[1:8]
passed, failed = collections.Counter(), collections.Counter()
for line in open(os.path.join(run, 'hidden.jsonl'), encoding='utf-8', errors='replace'):
    try: event = json.loads(line)
    except ValueError: continue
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
json.dump(summary, open(os.path.join(run, 'summary.json'), 'w'), indent=1)
print(f"{os.path.basename(run)}: build {'ok' if summary['builds'] else 'FAIL'}, hidden {total_pass}/{total_pass+total_fail}, rule findings {len(findings)}, +{added}/-{removed} lines, {seconds}s")
