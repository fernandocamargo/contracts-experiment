import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

RUNNER = Path(__file__).resolve().parent


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, RUNNER / filename)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


score = load('measure_score', 'score.py')
report = load('measure_report', 'report.py')
smoke = load('measure_smoke', 'smoke-c.py')

CONTRACT_ERRORS = '''the build stopped
features/example (feature example):
  - type Output is missing. Output is the answer.
  - Steps has the wrong signature.
      Declare it as: func Steps(ctx context.Context, env factory.Env, input Input) (Output, error)
  - Input.ID: "other" is not a parameter of the route
exit status 1
features/generate.go:3: running "go": exit status 1
'''
TAG_ERROR = '''go generate ./features FAILED:
the build stopped
features/example (feature example):
  - Input.ID: a path or query parameter must be a string, an int or an int64
'''


def tool(command='', output='', *, name='shell', stamp=1, call_id=None, status='completed'):
    return {'type': 'tool_use', 'timestamp': stamp,
            'part': {'callID': call_id, 'tool': name,
                     'state': {'status': status, 'input': {'command': command}, 'output': output}}}


def write_events(run, events, name='transcript.jsonl'):
    (run / 'agent').mkdir(exist_ok=True)
    (run / 'agent' / name).write_text(''.join(json.dumps(event) + '\n' for event in events), encoding='utf-8')


def score_run(run, arm):
    (run / 'agent').mkdir(exist_ok=True)
    for name in ('diff.numstat', 'outside.txt', 'rules.txt', 'agent.out'):
        (run / name).write_text('', encoding='utf-8')
    (run / 'hidden.jsonl').write_text(json.dumps({'Action': 'pass', 'Test': 'TestHidden/example'}) + '\n', encoding='utf-8')
    with mock.patch.object(sys, 'argv', ['score.py', str(run), arm, 'local', 'example', '0', '0', '5']), contextlib.redirect_stdout(io.StringIO()):
        score.main(expected=['example'])
    return json.loads((run / 'summary.json').read_text(encoding='utf-8'))


class TrainingGapTest(unittest.TestCase):
    def test_successful_generator_and_compiler_or_test_failures_have_zero_vocabulary_errors(self):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            write_events(run, [tool('go generate ./features', ''),
                               tool('bash checkout/arms/b/plus/scripts/check.sh', '''=== FAIL: go build ./... ===
features/example/contracts.go:12:8: undefined: Input
FAIL example [build failed]
''', stamp=2), tool('go test ./...', '--- FAIL: TestInput\nSteps has the wrong signature.', stamp=3)])
            self.assertEqual(score.training_gap(run), {'counts': [0, 0], 'first': 0, 'last': 0, 'slope': 0, 'truncated': False})

    def test_falling_counts_in_time_order_with_post_edit_report_and_duplicate_call(self):
        for arm in ('b', 'bp'):
            with self.subTest(arm=arm), tempfile.TemporaryDirectory() as temporary:
                run = Path(temporary)
                first = tool('cd checkout/arms/b && go generate ./features', CONTRACT_ERRORS, stamp=10, call_id='one')
                write_events(run, [tool('go -C checkout/arms/b generate ./features', '', stamp=30)], 'phase2.jsonl')
                write_events(run, [first, first, tool(output='Edit applied\n[harness post-edit check]\n' + TAG_ERROR,
                                                     name='edit', stamp=20), {'type': 'text', 'part': {'text': CONTRACT_ERRORS}}], 'phase1.jsonl')
                summary = score_run(run, arm)
                self.assertEqual(summary['training_gap'], {'counts': [3, 1, 0], 'first': 3, 'last': 0, 'slope': -1.5, 'truncated': False})

    def test_absent_and_single_generator_have_no_slope(self):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            write_events(run, [tool('echo "go generate ./features"', CONTRACT_ERRORS),
                               tool('cat checkout/arms/b/plus/scripts/check.sh', CONTRACT_ERRORS),
                               tool('go generate ./features', CONTRACT_ERRORS, status='running')])
            self.assertEqual(score.training_gap(run), {'counts': [], 'first': None, 'last': None, 'slope': None, 'truncated': False})
            write_events(run, [tool('env CHECK_MAX_LINES=60 ./checkout/arms/b/plus/scripts/check.sh', CONTRACT_ERRORS)])
            self.assertEqual(score.training_gap(run)['counts'], [3])
            self.assertIsNone(score.training_gap(run)['slope'])

    def test_feature_fields_decoder_and_type_name_conflict(self):
        output = '''the build stopped
features/example/feature.json:
  - kind must be http, saga, consumer or projection, not "invented"
  - resource.param "other" is not a parameter of the route
  - the folder name "Example" must be lower case words joined by -
features/other/feature.json: json: unknown field "retries"
features/third/feature.json: json: cannot unmarshal string into Go struct field Feature.status of type int
features/duplicate/feature.json: example already answers GET /example
features/example (feature example):
  - type Steps has the name of the contract Steps. Give the type another name.
  - Validate is missing. Validate checks the input.
      Declare it as: func Validate(input Input) error
  - Input must be a struct
features/broken/contracts.go:2:1: expected 'package', found 'func'
features/broken/feature.json: invalid character 'x' looking for beginning of value
'''
        self.assertEqual(score.vocabulary_errors(output), 8)
        self.assertEqual(score.vocabulary_errors('contracts.go:10:2: undefined: Output\n  - Steps has the wrong signature.'), 0)

    def test_loop_checks_interleave_and_copied_logs_do_not_count(self):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            write_events(run, [tool('go generate ./features', CONTRACT_ERRORS, stamp=10),
                               tool(name='write', output='[harness post-edit check]\ngo generate: OK | go build: OK', stamp=30)])
            agent = run / 'agent'
            (agent / 'check-round-1.log').write_text(TAG_ERROR, encoding='utf-8')
            (agent / 'check.log').write_text(TAG_ERROR, encoding='utf-8')
            (agent / 'check-final.log').write_text(TAG_ERROR, encoding='utf-8')
            (agent / 'loop-events.ndjson').write_text(json.dumps({'ts_ms': 20, 'event': 'check_finish', 'log': 'check-round-1.log'}) + '\n', encoding='utf-8')
            (agent / 'hook-events.ndjson').write_text(json.dumps({'ts_ms': 30, 'steps': [{'name': 'go generate', 'ok': True}]}) + '\n', encoding='utf-8')
            self.assertEqual(score.training_gap(run)['counts'], [3, 1, 0])

    def test_truncation_is_marked_and_continuation_is_not_an_error(self):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            write_events(run, [tool('go run ./cmd/generate', CONTRACT_ERRORS + '... (12 more lines)')])
            self.assertTrue(score.training_gap(run)['truncated'])
            self.assertEqual(score.training_gap(run)['counts'], [3])

    def test_separate_failure_blocks_in_one_shell_result(self):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            write_events(run, [tool("bash -lc 'go generate ./features; go generate ./features'", CONTRACT_ERRORS * 2)])
            self.assertEqual(score.training_gap(run)['counts'], [3, 3])

    def test_recorded_run_refresh_preserves_existing_scores(self):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            write_events(run, [tool('go generate ./features', CONTRACT_ERRORS)])
            (run / 'summary.json').write_text(json.dumps({'arm': 'b', 'hidden_pass': 7, 'keep': 'unchanged'}), encoding='utf-8')
            subprocess.run([sys.executable, '-I', str(RUNNER / 'score.py'), '--measures', str(run)], check=True, capture_output=True)
            summary = json.loads((run / 'summary.json').read_text(encoding='utf-8'))
            self.assertEqual(summary['hidden_pass'], 7)
            self.assertEqual(summary['keep'], 'unchanged')
            self.assertEqual(summary['training_gap']['counts'], [3])


class DriverMeasuresTest(unittest.TestCase):
    def test_driver_summary_is_authoritative_and_in_the_shared_table(self):
        with tempfile.TemporaryDirectory() as temporary:
            base = Path(temporary)
            cell = base / 'fixture-c'
            (cell / 'agent').mkdir(parents=True)
            failures = dict(zip(('transport', 'output_limit', 'not_json', 'schema', 'go_parse', 'refused'), (1, 2, 3, 4, 5, 6)))
            driver = {'calls': 27, 'failed_answers': failures, 'repeated_helpers': 4, 'dropped_quotes': 2, 'edit_errors': 3,
                      'status': 'call budget exhausted | stopped', 'unassigned_share': .25, 'variant': 'C-bare'}
            (cell / 'agent/summary.json').write_text(json.dumps(driver), encoding='utf-8')
            write_events(cell, [{'failure_kind': 'schema', 'tokens': {'input': 10, 'output': 2}}], 'calls.jsonl')
            summary = score_run(cell, 'c')
            for key in ('calls', 'failed_answers', 'repeated_helpers', 'dropped_quotes', 'edit_errors', 'unassigned_share', 'variant'):
                self.assertEqual(summary[key], driver[key])
            self.assertEqual(summary['driver_status'], driver['status'])
            self.assertEqual(summary['tokens'], {'input': 10, 'output': 2})
            for arm in ('0', 'a', 'b', 'bp'):
                other = base / ('fixture-' + arm)
                other.mkdir()
                score_run(other, arm)
            (base / 'batches').mkdir()
            (base / 'batches/handmade.txt').write_text('\n'.join('fixture-' + arm for arm in report.WAYS), encoding='utf-8')
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                report.main('handmade', runs=str(base))
            table = output.getvalue()
            self.assertIn('| Way 0 | Way A | Way B | Way B+ | Way C |', table)
            for text in ('27 calls', '3 edit errors', 'repeated helpers 4', 'status call budget exhausted \\| stopped', 'unassigned 25.0%', 'Way C: 1/1'):
                self.assertIn(text, table)
            for kind, count in failures.items():
                self.assertIn(json.dumps(kind) + ': ' + str(count), table)


class DriverSmokeTest(unittest.TestCase):
    def test_shell_entrypoint_with_stubbed_build_and_driver(self):
        driver = '''#!/usr/bin/env python3
import json, os, pathlib, sys
args = sys.argv[1:]
assert args[args.index('-calls') + 1] == '20'
assert args[-1] == 'checkout/arms/b/features/capture-payment'
assert os.environ.get('VARIANT') == ''
with open(os.environ['SMOKE_TRACE'], 'a') as trace:
    trace.write('driver\\n')
kind = os.environ['SMOKE_RESULT']
if kind == 'missing':
    sys.exit(1)
agent = pathlib.Path(args[args.index('-record') + 1])
agent.mkdir()
failure = {'transport': 1} if kind == 'transport' else {'schema': 1}
(agent / 'summary.json').write_text(json.dumps({'calls': 20, 'status': 'call budget exhausted', 'failed_answers': failure}))
(agent / 'calls.jsonl').write_text(json.dumps({'failure_kind': next(iter(failure))}) + '\\n')
sys.exit(1)
'''
        with tempfile.TemporaryDirectory() as temporary:
            base = Path(temporary)
            stub = base / 'go'
            stub.write_text('''#!/usr/bin/env python3
import pathlib, sys
if sys.argv[1] == 'build':
    target = pathlib.Path(sys.argv[sys.argv.index('-o') + 1])
    target.write_text(''' + repr(driver) + ''')
    target.chmod(0o755)
else:
    assert sys.argv[1:4] == ['run', './cmd/generate', '-slots']
    print('[]')
''', encoding='utf-8')
            stub.chmod(0o755)
            trace = base / 'trace'
            for kind, expected in (('budget', 0), ('transport', 1), ('missing', 1)):
                with self.subTest(result=kind):
                    result = subprocess.run(['bash', str(RUNNER / 'smoke.sh'), 'local', 'c'], capture_output=True, text=True,
                                            env={**os.environ, 'PATH': str(base) + os.pathsep + os.environ['PATH'],
                                                 'TMPDIR': str(base), 'SMOKE_TRACE': str(trace), 'SMOKE_RESULT': kind,
                                                 'VARIANT': 'C-whole'})
                    self.assertEqual(result.returncode, expected, result.stdout + result.stderr)
                    self.assertIn('c: ok' if expected == 0 else 'c: FAIL', result.stdout)
            self.assertEqual(trace.read_text(encoding='utf-8').splitlines(), ['driver'] * 3)

    def test_record_gate_accepts_non_pass_and_rejects_missing_or_transport(self):
        with tempfile.TemporaryDirectory() as temporary:
            agent = Path(temporary)
            with self.assertRaises(OSError): smoke.check_record(agent)
            (agent / 'summary.json').write_text(json.dumps({'calls': 20, 'status': 'call budget exhausted', 'failed_answers': {'schema': 2}}), encoding='utf-8')
            (agent / 'calls.jsonl').write_text(json.dumps({'failure_kind': 'schema'}) + '\n', encoding='utf-8')
            smoke.check_record(agent)
            for summary, calls, error in (
                ({'calls': 20, 'failed_answers': {'transport': 1}}, [{}], 'transport'),
                ({'calls': 20}, [{'failure_kind': 'transport'}], 'transport'),
                ({'calls': 0}, [], 'no call record'),
            ):
                with self.subTest(summary=summary):
                    (agent / 'summary.json').write_text(json.dumps(summary), encoding='utf-8')
                    (agent / 'calls.jsonl').write_text(''.join(json.dumps(call) + '\n' for call in calls), encoding='utf-8')
                    with self.assertRaisesRegex(ValueError, error): smoke.check_record(agent)

    def test_smoke_prepares_public_example_and_limits_one_driver_run(self):
        invocations = []

        def fake_run(command, **kwargs):
            invocations.append(command)
            if '-record' in command:
                agent = Path(command[command.index('-record') + 1])
                agent.mkdir()
                (agent / 'summary.json').write_text(json.dumps({'calls': 20, 'status': 'call budget exhausted'}), encoding='utf-8')
                (agent / 'calls.jsonl').write_text('{}\n', encoding='utf-8')
            return subprocess.CompletedProcess(command, 1 if '-record' in command else 0)

        with mock.patch.object(smoke.subprocess, 'run', side_effect=fake_run), \
             mock.patch.object(smoke.subprocess, 'check_output', return_value=b'[]'), contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(smoke.main('local'), 0)
        self.assertEqual(len(invocations), 2)
        command = invocations[1]
        self.assertEqual(command[command.index('-calls') + 1], '20')
        self.assertEqual(command[command.index('-model') + 1], 'local')
        self.assertEqual(command[-1], 'checkout/arms/b/features/capture-payment')


if __name__ == '__main__':
    unittest.main()
