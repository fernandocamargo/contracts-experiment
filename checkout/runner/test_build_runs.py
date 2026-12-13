import contextlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from test_measures import RUNNER, report, score, score_run, tool, write_events


def edit(stamp=1, **given):
    event = tool(name='edit', stamp=stamp)
    event['part']['state']['input'] = given or {'path': 'feature.go'}
    return event


class BuildRunsTest(unittest.TestCase):
    def measure(self, events, arm='0'):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            write_events(run, events)
            return score.measures(run, arm)['build_runs']

    def test_no_command_in_any_agent_way_and_no_agent_in_c(self):
        for arm in ('0', 'a', 'b', 'bp'):
            with self.subTest(arm=arm):
                result = self.measure([edit(), {'type': 'text', 'part': {'text': 'go test ./...'}}], arm)
                self.assertEqual(result['agent'], dict.fromkeys(score.BUILD_COMMANDS, 0))
                self.assertEqual(result['harness'], result['agent'])
                self.assertFalse(result['build_after_last_edit'])
                self.assertFalse(result['test_after_last_edit'])
        self.assertIsNone(self.measure([tool('go build ./...')], 'c'))

    def test_test_after_last_edit_counts_even_when_tests_fail(self):
        result = self.measure([edit(), tool('go test ./...', 'FAIL example\n', stamp=2)])
        self.assertEqual(result['agent']['test'], 1)
        self.assertTrue(result['test_after_last_edit'])
        self.assertFalse(result['build_after_last_edit'])

    def test_test_only_before_last_edit_does_not_get_after_edit_credit(self):
        result = self.measure([tool('go test ./...', 'ok example 0.1s\n'), edit(2)])
        self.assertEqual(result['agent']['test'], 1)
        self.assertFalse(result['test_after_last_edit'])
        result = self.measure([edit(), tool('go test ./...', 'FAIL\n', stamp=2), edit(3)])
        self.assertFalse(result['test_after_last_edit'])

    def test_failed_edit_does_not_reset_after_edit_credit(self):
        failed = edit(3)
        failed['part']['state'].update(status='error', error='permission denied')
        result = self.measure([edit(), tool('go build ./...; go test ./...', 'FAIL\n', stamp=2), failed])
        self.assertTrue(result['build_after_last_edit'])
        self.assertTrue(result['test_after_last_edit'])

    def test_shell_wrappers_and_silent_builds(self):
        for shell in ('sh', 'bash'):
            with self.subTest(shell=shell):
                result = self.measure([edit(), tool(shell + " -c 'go build ./...'", stamp=2)])
                self.assertEqual(result['agent']['build'], 1)
                self.assertTrue(result['build_after_last_edit'])
        result = self.measure([tool("bash -lc 'env GOPROXY=off command go -C src vet ./...'")])
        self.assertEqual(result['agent']['vet'], 1)

    def test_skipped_prose_and_unproven_tests_do_not_count(self):
        for command, output in (
                ('false && go test ./...', ''),
                ("sh -c 'false && go build ./...'", ''),
                ('if false; then go test ./...; else echo FAIL; fi', 'FAIL\n'),
                ('true || go generate ./features', ''),
                ('echo "go build ./...; go test ./..."', 'FAIL\n'),
                ('cat ./arms/a/harness/scripts/check.sh', 'ALL CHECKS PASSED'),
                ('go test ./...', 'permission denied'),
        ):
            with self.subTest(command=command):
                result = self.measure([edit(), tool(command, output, stamp=2)], 'a')
                self.assertEqual(result['agent'], dict.fromkeys(score.BUILD_COMMANDS, 0))

    def test_generators_and_way_check_scripts(self):
        for command in ('go generate ./features', 'go -C src generate ./features',
                        'go run ./cmd/generate', 'go run ./checkout/arms/b/cmd/generate',
                        'go run ./cmd/generate/main.go', './bin/generate'):
            with self.subTest(command=command):
                self.assertEqual(self.measure([tool(command)], 'b')['agent']['generate'], 1)
        self.assertEqual(self.measure([tool('go run ./cmd/generate -slots')], 'b')['agent']['generate'], 0)
        for arm in ('0', 'a', 'b', 'bp'):
            for command in ('./scripts/check.sh', 'bash ./scripts/check.sh', "sh -c './scripts/check.sh'"):
                with self.subTest(arm=arm, command=command):
                    result = self.measure([tool(command)], arm)
                    self.assertEqual(result['agent']['check'], int(arm in ('a', 'bp')))
                    self.assertEqual(result['agent']['build'], 0)

    def test_counts_are_shell_calls_and_lifecycle_updates_use_final_state(self):
        pending = tool('go test ./...', status='running', call_id='one')
        completed = tool('go test ./...; go test ./...', 'FAIL\n', stamp=2, call_id='one')
        failed = tool('go build ./...', status='error', stamp=3)
        denied = tool('go build ./...', stamp=4)
        denied['part']['state']['error'] = 'permission denied'
        result = self.measure([pending, completed, completed, failed, denied,
                               tool('go test ./...', 'FAIL\n', stamp=5)])
        self.assertEqual(result['agent']['test'], 2)
        self.assertEqual(result['agent']['build'], 0)
        self.assertFalse(result['edited'])
        self.assertFalse(result['test_after_last_edit'])

    def test_agent_check_script_can_prove_builds_and_tests_after_edit(self):
        for arm, output, built, tested in (
                ('a', 'ALL CHECKS PASSED (go build, go vet, go test -race)', True, True),
                ('a', '=== FAIL: go build ./... ===', True, False),
                ('a', 'CONFLICT REPORTED', True, False),
                ('bp', '=== FAIL: go generate ./features ===', False, False),
                ('bp', '=== FAIL: go build ./... ===', True, False),
                ('bp', '=== FAIL: go test -race ./features/... ===', True, True),
                ('bp', 'ALL CHECKS PASSED', True, True),
        ):
            with self.subTest(arm=arm, output=output):
                result = self.measure([edit(), tool('./scripts/check.sh', output, stamp=2)], arm)
                self.assertEqual(result['agent']['check'], 1)
                self.assertEqual(result['agent']['build'], 0)
                self.assertEqual(result['agent']['test'], 0)
                self.assertEqual(result['build_after_last_edit'], built)
                self.assertEqual(result['test_after_last_edit'], tested)

    def test_shell_edits_keep_order_and_combined_output_is_conservative(self):
        for command, built, tested in (
                ("sed -i 's/a/b/' feature.go; go build ./...; go test ./...", True, True),
                ("go build ./...; go test ./...; sed -i 's/a/b/' feature.go", False, False),
                ("go test ./...; sed -i 's/a/b/' feature.go; go test ./...", False, False),
                ("false && sed -i 's/a/b/' feature.go; go test ./...", False, False),
        ):
            with self.subTest(command=command):
                result = self.measure([tool(command, 'FAIL example\n')])
                self.assertEqual(result['build_after_last_edit'], built)
                self.assertEqual(result['test_after_last_edit'], tested)

    def test_phase_timestamps_order_edits_and_malformed_events_are_ignored(self):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            write_events(run, [tool('go test -json ./...', '{"Action":"fail","Package":"example"}\n', stamp=20)], 'phase1.jsonl')
            write_events(run, [edit(10)], 'phase2.jsonl')
            with (run / 'agent/phase1.jsonl').open('a') as output:
                output.write('not json\n[]\n{"type":"tool_use","part":null}\n')
            result = score.build_runs(run, '0')
            self.assertTrue(result['test_after_last_edit'])

    def test_harness_loop_and_hooks_are_separate_and_copied_logs_are_ignored(self):
        for arm in ('a', 'bp'):
            with self.subTest(arm=arm), tempfile.TemporaryDirectory() as temporary:
                run = Path(temporary)
                changed = edit()
                changed['part']['state']['output'] = '[harness post-edit check]\ngo build ./...: OK'
                write_events(run, [changed])
                agent = run / 'agent'
                finish = {'event': 'check_finish', 'round': 1, 'ts_ms': 2, 'exit': 1, 'log': 'check-round-1.log'}
                (agent / 'loop-events.ndjson').write_text('\n'.join(json.dumps(event) for event in (
                    {'event': 'check_start'}, finish, finish,
                    {**finish, 'round': 2, 'ts_ms': 3, 'log': 'check-round-2.log'})))
                for name in ('check.log', 'check-final.log', 'check-round-1.log', 'check-round-2.log'):
                    (agent / name).write_text('ALL CHECKS PASSED\n')
                (agent / 'hook-events.ndjson').write_text(json.dumps({'steps': [
                    {'name': 'go generate ./features', 'ok': True},
                    {'name': 'go build ./...', 'ok': False}]}))
                result = score.build_runs(run, arm)
                self.assertEqual(result['agent'], dict.fromkeys(score.BUILD_COMMANDS, 0))
                self.assertEqual(result['harness'], {'build': 1, 'vet': 0, 'test': 0, 'generate': 1, 'check': 2})
                self.assertFalse(result['build_after_last_edit'])
                self.assertFalse(result['test_after_last_edit'])

    def test_legacy_loop_count_is_unknown_and_hook_short_circuits_are_respected(self):
        for arm, given, output, expected in (
                ('a', {'path': 'feature.go'}, 'rulecheck (./feature) VIOLATIONS:', (1, 0, 0)),
                ('a', {'path': 'feature_test.go'}, 'go test -run=^$ ./feature: OK', (0, 1, 0)),
                ('a', {'patchText': '*** Update File: feature.go\n*** Move to: feature_test.go'},
                 'rulecheck (./feature) VIOLATIONS:', (0, 1, 0)),
                ('bp', {'path': 'feature.go'}, 'go generate ./features FAILED:', (0, 0, 1)),
                ('bp', {'path': 'feature_test.go'}, 'go build ./... FAILED:', (1, 0, 1)),
                ('bp', {'path': 'feature_test.go'}, 'go generate: OK | go build: OK | contractcheck: 0 findings', (1, 1, 1)),
        ):
            with self.subTest(arm=arm, output=output), tempfile.TemporaryDirectory() as temporary:
                run = Path(temporary)
                changed = edit(**given)
                if 'patchText' in given: changed['part']['tool'] = 'patch'
                changed['part']['state']['output'] = '[harness post-edit check]\n' + output
                write_events(run, [changed])
                (run / 'agent/check.log').write_text('ALL CHECKS PASSED\n')
                result = score.build_runs(run, arm)
                self.assertEqual(tuple(result['harness'][name] for name in ('build', 'test', 'generate')), expected)
                self.assertIsNone(result['harness']['check'])

    def test_way_a_footer_recovers_completed_loop_and_final_checks(self):
        for footer, expected in (
                ('[way-a] Checks passed after Phase 1 + 0 repair round(s) (turns=5/250).\n'
                 '[way-a] Run complete (turns=5/250). Transcripts saved in: /agent', 2),
                ('[way-a] Checks passed after Phase 1 + 2 repair round(s) (turns=5/250).\n'
                 '[way-a] Run complete (turns=5/250). Transcripts saved in: /agent', 4),
                ('[way-a] Exhausted 3 repair rounds. Latest check output:', 4),
                ('[way-a] Checks passed after Phase 1 + 2 repair round(s) (turns=5/250).', None),
        ):
            with self.subTest(footer=footer), tempfile.TemporaryDirectory() as temporary:
                run = Path(temporary)
                write_events(run, [])
                (run / 'agent/check.log').write_text('recorded check\n')
                (run / 'agent.out').write_text(footer)
                result = score.build_runs(run, 'a')
                self.assertEqual(result['harness']['check'], expected)
                self.assertEqual(result['agent']['check'], 0)

    def test_refresh_backfills_all_ways_and_preserves_scores(self):
        with tempfile.TemporaryDirectory() as temporary:
            base = Path(temporary)
            runs = []
            for arm in report.WAYS:
                run = base / arm
                run.mkdir()
                write_events(run, [edit(), tool('go build ./...; go test ./...', 'FAIL\n', stamp=2)])
                (run / 'summary.json').write_text(json.dumps({'arm': arm, 'all_pass': False, 'keep': 'unchanged'}))
                runs.append(str(run))
            subprocess.run([sys.executable, '-I', str(RUNNER / 'score.py'), '--measures', *runs],
                           check=True, capture_output=True)
            for run in runs:
                summary = json.loads(Path(run, 'summary.json').read_text())
                self.assertFalse(summary['all_pass'])
                self.assertEqual(summary['keep'], 'unchanged')
                if summary['arm'] == 'c':
                    self.assertIsNone(summary['build_runs'])
                else:
                    self.assertEqual(summary['build_runs']['agent']['build'], 1)
                    self.assertTrue(summary['build_runs']['test_after_last_edit'])

    def test_report_groups_by_model_and_way_with_pass_rates_and_command_frequencies(self):
        with tempfile.TemporaryDirectory() as temporary:
            base = Path(temporary)
            names = []
            for name, arm, model, events in (
                    ('tested', '0', 'local', [edit(), tool('go build ./...; go test ./...', 'FAIL\n', stamp=2)]),
                    ('skipped', '0', 'local', []),
                    ('other', '0', 'other', []),
                    ('driver', 'c', 'local', []),
                    ('invalid', '0', 'local', [tool('go test ./...', 'FAIL\n')]),
                    ('legacy', 'a', 'local', []),
                    ('loop', 'bp', 'local', []),
            ):
                run = base / name
                run.mkdir()
                write_events(run, events)
                if name == 'loop': (run / 'agent/check.log').write_text('ALL CHECKS PASSED\n')
                summary = score_run(run, arm)
                summary['model'] = model
                if name == 'invalid': summary['invalid'] = 'provider unavailable'
                if name == 'skipped': summary['all_pass'] = False
                if name == 'legacy': del summary['build_runs']
                (run / 'summary.json').write_text(json.dumps(summary))
                names.append(name)
            (base / 'batches').mkdir()
            (base / 'batches/handmade.txt').write_text('\n'.join(names))
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                report.main('handmade', runs=str(base))
            table = output.getvalue()
            self.assertIn('agent commands (build 1, vet 0, test 1, generate 0, check 0)',
                          report.cell(json.loads((base / 'tested/summary.json').read_text())))
            self.assertIn('| local | 0 | 1/2 | build 1/2 (1), vet 0/2 (0), test 1/2 (1), generate 0/2 (0), check 0/2 (0)', table)
            self.assertIn('| other | 0 | 1/1 | build 0/1 (0)', table)
            self.assertIn('| local | C | 1/1 | not applicable | not applicable | not applicable | not applicable |', table)
            self.assertIn('| local | A | 1/1 | not measured |', table)
            self.assertIn('harness commands (build 0, vet 0, test 0, generate 0, check unknown)', table)
            self.assertIn('| build 0, vet 0, test 0, generate 0, check 0 | 1/2 | 1/2 |', table)
            self.assertIn('1 invalid runs', table)


if __name__ == '__main__':
    unittest.main()
