"""Diagnostics derived from recorded Go test events; primary scores stay independent."""
import json
from pathlib import Path


def hidden_events(path, expected=None, build_ok=True):
    try:
        text = Path(path).read_text(encoding='utf-8', errors='replace')
    except OSError:
        text = ''
    events, malformed = [], False
    for line in text.splitlines():
        if not line.strip():
            continue
        try:
            event = json.loads(line)
            if not isinstance(event, dict):
                raise ValueError('not an event')
            events.append(event)
            if event.get('Action') not in ('start', 'run', 'pause', 'cont', 'pass', 'bench', 'fail', 'output', 'skip'):
                malformed = True
        except ValueError:
            malformed = True
    outcomes = {}
    for event in events:
        name, action = event.get('Test', ''), event.get('Action')
        if not isinstance(name, str):
            continue
        if expected is not None:
            if name.startswith('TestHidden/') and name.count('/') == 1 and action in ('pass', 'fail'):
                outcomes[name.split('/', 1)[1]] = action
        elif name.count('/') >= 2 and action in ('pass', 'fail'):
            outcomes[name] = action
    if expected is not None:
        outcomes = {name: outcomes[name] for name in expected if name in outcomes}
    started = {event.get('Test') for event in events if event.get('Action') == 'run'
               and isinstance(event.get('Test'), str) and event['Test'].count('/') >= 2}
    unfinished = expected is None and bool(started - outcomes.keys())
    failed = sum(value == 'fail' for value in outcomes.values())
    not_run = len(expected) - len(outcomes) if expected is not None else None
    outputs = '\n'.join(str(event.get('Output', '')) for event in events) + '\n' + text
    timed_out = 'test timed out after' in outputs
    panic = 'panic:' in outputs
    if timed_out:
        phase = 'timeout'
    # shortcut: raw Go build errors use known prefixes; record the test exit to remove this inference.
    elif malformed and (build_ok or events or not text.lstrip().startswith(('# ', 'FAIL\t'))):
        phase = 'evaluator_error'
    elif panic:
        phase = 'evaluator_error'
    elif not outcomes and build_ok and any(event.get('Action') == 'fail' and not event.get('Test') for event in events):
        phase = 'evaluator_error'
    elif not outcomes:
        phase = 'not_run'
    elif not_run or unfinished:
        phase = 'incomplete'
    elif failed:
        phase = 'failed'
    else:
        phase = 'passed'
    return events, {'status': phase, 'hidden_failed': failed, 'hidden_not_run': not_run}


def agent_phase(status, invalid=False):
    if invalid:
        return 'invalidated'
    # The runners use signal termination for their watchdogs; external termination is indistinguishable.
    if int(status) in (124, 137, 143, -9, -15):
        return 'timeout'
    return 'ok' if int(status) == 0 else 'exit_error'
