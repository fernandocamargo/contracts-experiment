# Scores one checkout run into summary.json, and prints one line.
#   score.py <run dir> <arm> <model> <task id> <agent exit> <build exit> <seconds>
#   score.py --measures <run dir> [...]   refresh measures without rerunning the build or hidden checks
import json, os, sys, glob, collections, re, shlex
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / 'runner'))
from failure_taxonomy import agent_phase, hidden_events
sys.path.insert(0, str(Path(__file__).resolve().parent))
from qualify.verdict import shell_actions, shell_commands, test_output, verdict


BUILD_COMMANDS = ('build', 'vet', 'test', 'generate', 'check')


def build_command(args, arm):
    executable, rest = Path(args[0]).name, args[1:]
    if arm in ('a', 'bp') and (executable == 'check.sh' or
            (executable in ('sh', 'bash', 'zsh') and rest and Path(rest[0]).name == 'check.sh')):
        return 'check'
    if executable == 'generate' and '-slots' not in rest:
        return 'generate'
    if executable == 'go':
        if rest[:1] == ['-C']:
            rest = rest[2:]
        if rest and rest[0] in BUILD_COMMANDS[:-1]:
            return rest[0]
        if rest[:1] == ['run'] and '-slots' not in rest and any(
                re.search(r'(?:^|/)cmd/generate(?:/main\.go)?/?$', arg) for arg in rest[1:]):
            return 'generate'


def build_runs(run, arm):
    if arm == 'c':
        return None
    agent = dict.fromkeys(BUILD_COMMANDS, 0)
    harness = dict.fromkeys(BUILD_COMMANDS, 0)
    events = []
    for path in sorted(Path(run, 'agent').glob('*.jsonl')):
        for line in lines(path, errors='replace'):
            try: event = json.loads(line)
            except ValueError: continue
            if not isinstance(event, dict) or event.get('type') != 'tool_use': continue
            part = event.get('part')
            if not isinstance(part, dict): continue
            state = part.get('state')
            state = state if isinstance(state, dict) else {}
            moment = event.get('timestamp') or (state.get('time') or {}).get('end') or len(events)
            events.append((moment, len(events), event))
    transcript = '\n'.join(json.dumps(event) for _, _, event in sorted(events))
    calls = verdict(transcript, [], [], 0)['tool_calls']
    edited = False
    after_edit = {'build': False, 'test': False}
    hook_reports = []
    for call in calls:
        if call['error']: continue
        output, marker, report = str(call['output']).partition('[harness post-edit check]')
        if marker and call['tool'] in ('edit', 'write', 'patch', 'apply_patch'):
            hook_reports.append((call['input'], report.strip()))
        if call['tool'] not in ('bash', 'shell'):
            if call['edit']:
                edited = True
                after_edit = dict.fromkeys(after_edit, False)
            continue
        command = call['input'].get('command')
        if not isinstance(command, str): continue
        actions, counted = [], set()
        for args in shell_commands(command):
            if any(kind == 'edit' for kind, _ in shell_actions(shlex.join(args))):
                actions.append('edit')
            kind = build_command(args, arm)
            if kind and (kind != 'test' or test_output(output)):
                counted.add(kind)
                actions.append(kind)
                if kind == 'check':
                    passed = 'ALL CHECKS PASSED' in output
                    if arm == 'a' or passed or re.search(r'=== FAIL: (?:go (?:build|vet|test)|contractcheck|unfinished)', output):
                        actions.append('build')
                    if passed or re.search(r'=== FAIL: go test\b', output):
                        actions.append('test')
        for kind in counted:
            agent[kind] += 1
        for kind in actions:
            if kind == 'edit':
                edited = True
                after_edit = dict.fromkeys(after_edit, False)
            elif kind in after_edit and edited:
                after_edit[kind] = True
        if 'edit' in actions:
            # Combined output cannot prove repeated checks on both sides of an edit.
            last_edit = max(index for index, kind in enumerate(actions) if kind == 'edit')
            for kind in after_edit:
                if kind in actions[:last_edit]: after_edit[kind] = False

    if arm in ('a', 'bp'):
        loop = Path(run, 'agent', 'loop-events.ndjson')
        seen = set()
        if loop.exists():
            for line in lines(loop, errors='replace'):
                try: event = json.loads(line)
                except ValueError: continue
                if not isinstance(event, dict) or event.get('event') != 'check_finish': continue
                identity = (event.get('round'), event.get('log'), event.get('ts_ms'))
                if identity not in seen:
                    harness['check'] += 1
                    seen.add(identity)
        else:
            if Path(run, 'agent', 'check.log').exists():
                # An overwritten log alone cannot give the number of executions.
                harness['check'] = None
            if arm == 'a':
                try: footer = Path(run, 'agent.out').read_text(encoding='utf-8', errors='replace')
                except OSError: footer = ''
                passed = re.search(r'(?m)^\[way-a\] Checks passed after Phase 1 \+ (\d+) repair round\(s\)', footer)
                exhausted = re.search(r'(?m)^\[way-a\] Exhausted (\d+) repair rounds\.', footer)
                if passed and re.search(r'(?m)^\[way-a\] Run complete ', footer):
                    harness['check'] = int(passed[1]) + 2  # Each loop attempt, then the final check.
                elif exhausted:
                    harness['check'] = int(exhausted[1]) + 1

        hooks = Path(run, 'agent', 'hook-events.ndjson')
        if hooks.exists():
            for line in lines(hooks, errors='replace'):
                try: event = json.loads(line)
                except ValueError: continue
                if not isinstance(event, dict): continue
                for step in event.get('steps', []):
                    for args in shell_commands(step.get('name', '')):
                        kind = build_command(args, arm)
                        if kind: harness[kind] += 1
        else:
            for given, report in hook_reports:
                paths = [given.get('path', ''), given.get('filePath', '')]
                paths += re.findall(r'(?m)^\*\*\* (?:Update File|Add File|Delete File|Move to): (.+)$',
                                    given.get('patchText', '') or given.get('patch', ''))
                tests = any(str(path).endswith('_test.go') for path in paths)
                if arm == 'a':
                    harness['test' if tests or report.startswith('go test ') else 'build'] += 1
                else:
                    harness['generate'] += 1
                    if re.match(r'go generate .* FAILED:', report): continue
                    harness['build'] += 1
                    if tests and not re.match(r'go build .* FAILED:', report):
                        harness['test'] += 1
    return {'agent': agent, 'harness': harness, 'edited': edited,
            'build_after_last_edit': after_edit['build'], 'test_after_last_edit': after_edit['test']}


def lines(path, errors='strict'):
    with open(path, encoding='utf-8', errors=errors) as source:
        yield from source


def generator_command(command):
    try:
        lexer = shlex.shlex(command, posix=True, punctuation_chars=';&|()\n')
        lexer.whitespace = ' \t\r'
        lexer.whitespace_split = True
        parts, args = [], []
        for token in lexer:
            if token and all(char in ';&|()\n' for char in token):
                parts.append(args)
                args = []
            else:
                args.append(token)
        parts.append(args)
    except ValueError:
        return False
    for args in parts:
        while args and (re.match(r'^[A-Za-z_][A-Za-z0-9_]*=', args[0]) or args[0] in ('env', 'command')):
            args = args[1:]
        if not args:
            continue
        executable, rest = Path(args[0]).name, args[1:]
        if executable == 'check.sh' or (executable in ('bash', 'sh') and rest and Path(rest[0]).name == 'check.sh'):
            return True
        if executable in ('bash', 'sh', 'zsh') and len(rest) > 1 and rest[0] in ('-c', '-lc'):
            if generator_command(rest[1]): return True
        if executable == 'go':
            if rest[:1] == ['-C']:
                rest = rest[2:]
            if rest[:1] == ['generate'] or (rest[:2] == ['run', './cmd/generate'] and '-slots' not in rest):
                return True
    return False


def vocabulary_errors(output):
    count, section = 0, None
    for line in output.splitlines():
        if re.match(r'^\S.* \(feature [^)]+\):$', line):
            section = 'contracts'
        elif re.match(r'^\S.*feature\.json:', line):
            section = 'feature'
            # Decoder and duplicate route/topic diagnostics are single lines, without bullets.
            if re.search(r'json: (?:unknown field|cannot unmarshal .* into Go struct field)| already (?:answers|consumes) ', line):
                count += 1
        elif line.startswith('  - ') and section:
            message = line[4:]
            if section == 'feature':
                count += not message.startswith('the folder name ')
            elif re.match(r'(?:type \w+ (?:is missing\.|has the name of the contract )|\w+ (?:is missing\.|has the wrong signature\.)|Input(?: must be a struct|\.\w+:))', message):
                count += 1
        elif line and not line[0].isspace():
            section = None
    return count


def training_gap(run):
    checks, seen = [], set()

    def record(moment, output):
        reports = re.split(r'(?m)(?=^the build stopped:?$)', output)
        if len(reports) > 1: reports = reports[1:]
        # shortcut: silent repetitions inside one shell result need per-invocation telemetry to be separated.
        for report in reports:
            checks.append((moment, len(checks), vocabulary_errors(report),
                           bool(re.search(r'\.\.\. \(\d+ more lines', report))))

    for path in sorted(Path(run, 'agent').glob('*.jsonl')):
        for line in lines(path, errors='replace'):
            try: event = json.loads(line)
            except ValueError: continue
            if not isinstance(event, dict) or event.get('type') != 'tool_use': continue
            part = event.get('part') or {}
            state = part.get('state') or {}
            if state.get('status') not in ('completed', 'error'): continue
            call_id = part.get('callID') or part.get('id')
            if call_id and call_id in seen: continue
            if call_id: seen.add(call_id)
            moment = (state.get('time') or {}).get('end') or event.get('timestamp') or len(checks)
            output = state.get('output') or state.get('error') or ''
            output, marker, report = output.partition('[harness post-edit check]')
            if part.get('tool') in ('bash', 'shell') and generator_command((state.get('input') or {}).get('command', '')):
                record(moment, output)
            if marker and part.get('tool') in ('edit', 'write', 'patch', 'apply_patch'):
                record(moment, report)
    # Loop checks have their own log; check.log and check-final.log are copies, not additional executions.
    path = Path(run, 'agent', 'loop-events.ndjson')
    if path.exists():
        for line in lines(path, errors='replace'):
            try: event = json.loads(line)
            except ValueError: continue
            if event.get('event') != 'check_finish': continue
            log = Path(run, 'agent', Path(event.get('log', '')).name)
            if log.is_file():
                record(event.get('ts_ms', len(checks)), log.read_text(encoding='utf-8', errors='replace'))
    checks.sort()
    counts = [check[2] for check in checks]
    center = (len(counts) - 1) / 2
    slope = (sum((index - center) * count for index, count in enumerate(counts)) /
             sum((index - center) ** 2 for index in range(len(counts)))) if len(counts) > 1 else None
    return {'counts': counts, 'slope': slope, 'first': counts[0] if counts else None,
            'last': counts[-1] if counts else None, 'truncated': any(check[3] for check in checks)}


def measures(run, arm):
    result = {'build_runs': build_runs(run, arm)}
    if arm in ('b', 'bp'):
        result['training_gap'] = training_gap(run)
    if arm == 'c':
        try: driver = json.loads(Path(run, 'agent', 'summary.json').read_text(encoding='utf-8'))
        except (OSError, ValueError): driver = {}
        result.update({key: driver[key] for key in ('calls', 'failed_answers', 'edit_errors', 'unassigned_share', 'variant') if key in driver})
        result.update(repeated_helpers=driver.get('repeated_helpers'), dropped_quotes=driver.get('dropped_quotes'), driver_status=driver.get('status'))
    return result


def main(expected=None):
    run, arm, model, task, status, build, seconds = sys.argv[1:8]
    # A request run: on way B, the first feature of a growth pair, whose contract does not exist yet. Its question is
    # whether the agent asked for the contract (REQUEST.md) instead of writing plumbing; its hidden checks cannot pass.
    request_run = arm in ('b', 'bp') and len(sys.argv) > 8 and sys.argv[8] == '1'
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    if expected is None:
        expected = json.loads(Path(root, 'checkout', 'hidden', 'expected.json').read_text())[task]
    events, hidden = hidden_events(Path(run, 'hidden.jsonl'), expected, build == '0')
    passed = {event.get('Test', '').split('/', 1)[1] for event in events
              if event.get('Action') == 'pass' and isinstance(event.get('Test'), str)
              and event['Test'].startswith('TestHidden/') and event['Test'].count('/') == 1}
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
    malformed_tool = False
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
            if isinstance(event, dict) and event.get('type') == 'tool_use':
                if not isinstance(part, dict) or not isinstance(part.get('tool'), str) or not isinstance(part.get('state'), dict) or not isinstance(part['state'].get('input'), dict):
                    malformed_tool = True
            if isinstance(part, dict):
                tool_calls += 1
                state = part.get('state')
                state = state if isinstance(state, dict) else {}
                if part.get('tool') in ('edit', 'write', 'patch', 'apply_patch') and state.get('status') == 'error': edit_errors += 1
                if str(state.get('error', '')).startswith('No tool named'): unknown_tools[str(part.get('tool'))] += 1
    # A run the model's provider refused (a usage limit, a rate limit, an outage) says nothing about the ways: it is
    # invalid, and the batch stops. The marks are the provider's own words in the transcripts.
    # Only the provider's own error events count, never the model's text (a task about rate limits mentions them).
    refusals = ('"type":"provider.free-limit"', 'FreeUsageLimitError', '"status":429', 'Error: Free usage limit', '"type":"provider.rate-limit"', '"type":"provider.unavailable"',
                '"type":"provider.auth"', '"type":"provider.quota"')  # an expired sign-in or an empty prepaid account (#1541)
    invalid = ''
    for path in glob.glob(os.path.join(run, 'agent', '*')) + [os.path.join(run, 'agent.out')]:
        try: text = Path(path).read_text(encoding='utf-8', errors='replace')
        except OSError: continue
        for mark in refusals:
            if mark in text: invalid = mark; break
        if invalid: break
    measured = measures(run, arm)
    summary = {
        'arm': arm, 'model': model, 'task': task, 'invalid': invalid, 'agent_exit': int(status), 'builds': build == '0',
        'hidden_pass': len(expected) - len(failed), 'hidden_total': len(expected), 'all_pass': not failed and build == '0' and not outside,
        'failed_checks': failed, 'rule_findings': len(findings), 'outside_changes': outside,
        'request_run': request_run, 'requested_contract': os.path.exists(os.path.join(run, 'REQUEST.md')),
        'lines_added': added, 'lines_removed': removed, 'seconds': int(seconds), 'tokens': dict(tokens),
        'tool_calls': tool_calls, 'unknown_tool_calls': dict(unknown_tools), 'edit_errors': edit_errors,
        'calls': calls if arm == 'c' else None, 'failed_answers': dict(failed_answers) if arm == 'c' else {},
        'unassigned_share': measured.get('unassigned_share') if arm == 'c' else None,
        'variant': measured.get('variant', os.environ.get('VARIANT', '') if arm == 'c' else ''),
    }
    driver_status = measured.get('driver_status') or ''
    driver_timeout = arm == 'c' and 'context deadline exceeded' in driver_status.lower()
    driver_invalid = arm == 'c' and not driver_timeout and driver_status != 'passed' and bool(driver_status) and any(
        failed_answers[kind] for kind in ('transport', 'refused'))
    exit_phase = 'timeout' if driver_timeout else agent_phase(status)
    agent = 'invalidated' if invalid or driver_invalid else exit_phase
    phases = {'agent': agent, 'build': 'ok' if build == '0' else 'skipped' if build == 'skipped' else 'failed', 'hidden_tests': hidden['status']}
    # Precedence: provider, agent, tool calls, build, evaluator, missing checks, failed checks, outside changes.
    signals = [
        ('provider_invalidated', agent == 'invalidated'), ('agent_timeout', exit_phase == 'timeout'),
        ('agent_error', exit_phase == 'exit_error'), ('malformed_tool_call', malformed_tool or bool(unknown_tools)),
        ('build_fail', build not in ('0', 'skipped')), ('evaluator_error', hidden['status'] in ('evaluator_error', 'timeout')),
        ('hidden_not_run', bool(hidden['hidden_not_run'])), ('hidden_test_fail', bool(hidden['hidden_failed'])),
        ('outside_changes', bool(outside)),
    ]
    reasons = [name for name, present in signals if present]
    summary.update(phase_outcomes=phases, failure_class=reasons[0] if reasons else 'none',
                   failure_reasons=reasons, hidden_diagnostics=hidden)
    summary.update(measured)
    Path(run, 'summary.json').write_text(json.dumps(summary, indent=1))
    print(f"{os.path.basename(run)}: {'INVALID (' + invalid + '), ' if invalid else ''}build {'ok' if summary['builds'] else 'FAIL'}, hidden {summary['hidden_pass']}/{summary['hidden_total']}"
          f"{' ALL' if summary['all_pass'] else ''}{(', REQUESTED' if summary['requested_contract'] else ', no request') if request_run else ''}, rule findings {len(findings)}, outside changes {len(outside)}, +{added}/-{removed} lines, {seconds}s")


if __name__ == '__main__':
    if sys.argv[1:2] == ['--measures']:
        for run in sys.argv[2:]:
            path = Path(run, 'summary.json')
            summary = json.loads(path.read_text(encoding='utf-8'))
            summary.update(measures(run, summary['arm']))
            path.write_text(json.dumps(summary, indent=1), encoding='utf-8')
            print(path)
    else:
        main()
