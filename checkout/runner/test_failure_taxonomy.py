import contextlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

from test_measures import RUNNER, score, tool, write_events

ROOT = RUNNER.parents[1]


def event(action, name):
    return {'Action': action, 'Test': name}


class FailureTaxonomyTest(unittest.TestCase):
    def checkout(self, events, status='0', build='0', agent_events=(), agent_out='', driver=None, outside=''):
        with tempfile.TemporaryDirectory() as directory:
            run = Path(directory)
            write_events(run, agent_events)
            for name in ('diff.numstat', 'outside.txt', 'rules.txt'):
                (run / name).write_text('')
            (run / 'agent.out').write_text(agent_out)
            (run / 'outside.txt').write_text(outside)
            if events is not None:
                (run / 'hidden.jsonl').write_text(events if isinstance(events, str) else ''.join(json.dumps(e) + '\n' for e in events))
            arm = 'c' if driver else '0'
            if driver:
                (run / 'agent/summary.json').write_text(json.dumps(driver))
                (run / 'agent/calls.jsonl').write_text(json.dumps({'failure_kind': 'transport'}) + '\n')
            with mock.patch.object(sys, 'argv', ['score.py', str(run), arm, 'local', 'example', status, build, '5']), contextlib.redirect_stdout(io.StringIO()):
                score.main(expected=['one', 'two'])
            return json.loads((run / 'summary.json').read_text())

    def original(self, events, status='0', build='0'):
        with tempfile.TemporaryDirectory() as directory:
            run = Path(directory)
            for name in ('diff.numstat', 'rules.txt', 'transcript.jsonl'):
                (run / name).write_text('')
            if events is not None:
                (run / 'hidden.jsonl').write_text(events if isinstance(events, str) else ''.join(json.dumps(e) + '\n' for e in events))
            subprocess.run([sys.executable, '-I', str(ROOT / 'runner/summarize.py'), str(run), 'a', 'local', '0', status, build, '5'], check=True, capture_output=True, text=True)
            return json.loads((run / 'summary.json').read_text())

    def test_checkout_phases_and_primary_scores(self):
        one = event('pass', 'TestHidden/one')
        two = event('pass', 'TestHidden/two')
        fail = event('fail', 'TestHidden/two')
        cases = [
            ([one, two], '0', '0', 'none', 'passed', 2, 0, 0, True),
            ([], '0', '1', 'build_fail', 'not_run', 0, 0, 2, False),
            ([one, two], '143', '0', 'agent_timeout', 'passed', 2, 0, 0, True),
            ([one, two], '2', '0', 'agent_error', 'passed', 2, 0, 0, True),
            (None, '0', '0', 'hidden_not_run', 'not_run', 0, 0, 2, False),
            ('broken json\n', '0', '0', 'evaluator_error', 'evaluator_error', 0, 0, 2, False),
            ([{}], '0', '0', 'evaluator_error', 'evaluator_error', 0, 0, 2, False),
            ([one], '0', '0', 'hidden_not_run', 'incomplete', 1, 0, 1, False),
            ([one, fail], '0', '0', 'hidden_test_fail', 'failed', 1, 1, 0, False),
            ([one, {'Action': 'output', 'Output': 'panic: test timed out after 10m'}], '0', '0', 'evaluator_error', 'timeout', 1, 0, 1, False),
            ([one, {'Action': 'output', 'Output': 'panic: crash'}], '0', '0', 'evaluator_error', 'evaluator_error', 1, 0, 1, False),
        ]
        for events, status, build, cls, phase, passed, failed, missing, all_pass in cases:
            with self.subTest(cls=cls, phase=phase):
                result = self.checkout(events, status, build)
                self.assertEqual((result['failure_class'], result['phase_outcomes']['hidden_tests']), (cls, phase))
                self.assertEqual((result['hidden_pass'], result['hidden_total'], result['all_pass']), (passed, 2, all_pass))
                self.assertEqual((result['hidden_diagnostics']['hidden_failed'], result['hidden_diagnostics']['hidden_not_run']), (failed, missing))
                self.assertEqual(len(result['failed_checks']), 2 - passed)

    def test_skipped_build_is_distinct(self):
        for result in (self.checkout([], build='skipped'), self.original([], build='skipped')):
            self.assertEqual(result['phase_outcomes']['build'], 'skipped')
            self.assertEqual(result['failure_class'], 'hidden_not_run')
            self.assertFalse(result['builds'])

    def test_outside_changes_remain_a_primary_failure(self):
        result = self.checkout([event('pass', 'TestHidden/one'), event('pass', 'TestHidden/two')], outside='other.go\n')
        self.assertFalse(result['all_pass'])
        self.assertEqual(result['failure_class'], 'outside_changes')

    def test_checkout_multiple_signals_and_invalidations(self):
        failure = [event('fail', 'TestHidden/one'), event('pass', 'TestHidden/two')]
        unknown = tool()
        unknown['part']['state']['error'] = 'No tool named search'
        for call in (unknown, {'type': 'tool_use', 'part': None}):
            result = self.checkout(failure, agent_events=[call])
            self.assertEqual(result['failure_reasons'], ['malformed_tool_call', 'hidden_test_fail'])
        result = self.checkout('broken json\n', build='1')
        self.assertEqual(result['failure_reasons'], ['build_fail', 'evaluator_error', 'hidden_not_run'])
        self.assertEqual(self.checkout('# package\ncompile error\n', build='1')['phase_outcomes']['hidden_tests'], 'not_run')
        result = self.checkout(failure, status='1', build='1', agent_out='FreeUsageLimitError')
        self.assertEqual(result['failure_reasons'], ['provider_invalidated', 'agent_error', 'build_fail', 'hidden_test_fail'])
        self.assertEqual(result['phase_outcomes']['agent'], 'invalidated')
        self.assertEqual(self.checkout(failure, driver={'status': 'transport error'})['failure_class'], 'provider_invalidated')
        self.assertEqual(self.checkout(failure, status='1', driver={'status': 'context deadline exceeded'})['failure_class'], 'agent_timeout')

    def test_original_classification_preserves_counts(self):
        one = event('pass', 'TestHidden/rule/one')
        fail = event('fail', 'TestHidden/rule/two')
        cases = [([one], '0', '0', 'ok', True), ([], '0', '1', 'build_fail', False),
                 ([one], '143', '0', 'timeout', True), ([one], '2', '0', 'agent_exit', True),
                 (None, '0', '0', 'hidden_not_run', False), ('bad\n', '0', '0', 'evaluator_error', False),
                 ([one, fail], '0', '0', 'hidden_test_fail', False),
                 ([one, event('run', 'TestHidden/rule/two')], '0', '0', 'hidden_not_run', True),
                 ([{'Action': 'output', 'Output': 'panic: test timed out after 1m'}], '0', '0', 'evaluator_error', False)]
        for events, status, build, cls, passed in cases:
            with self.subTest(cls=cls, events=events):
                result = self.original(events, status, build)
                self.assertEqual(result['failure_class'], cls)
                self.assertEqual(result['all_pass'], passed)
                self.assertEqual(result['hidden_pass'], int(isinstance(events, list) and one in events))
                self.assertEqual(result['hidden_fail'], int(isinstance(events, list) and fail in events))


if __name__ == '__main__':
    unittest.main()
