import contextlib
import importlib.util
import io
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

ROOT = pathlib.Path(__file__).resolve().parents[2]


def load(name, file):
    spec = importlib.util.spec_from_file_location(name, ROOT / 'checkout/runner' / file)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class WorkspaceTest(unittest.TestCase):
    def test_way0_allowlist_and_verbatim_example_map(self):
        setup = load('setup_way0', 'setup-way0.py')
        with tempfile.TemporaryDirectory() as temporary:
            work = pathlib.Path(temporary)
            setup.setup(ROOT, work)
            source = (ROOT / 'arms/a/harness/AGENTS.md').read_text().splitlines(keepends=True)
            expected = (ROOT / 'arms/a/harness/KIT-API.md').read_text() + '\n' + ''.join(source[16:30])
            self.assertEqual((work / 'arms/a/harness/KIT-API.md').read_text(), expected)
            wanted = {'opencode.json'}
            for path in setup.PATHS:
                original = ROOT / path
                if original.is_dir():
                    wanted.update(str(file.relative_to(ROOT)) for file in original.rglob('*') if file.is_file())
                else:
                    wanted.add(path)
            self.assertEqual({str(file.relative_to(work)) for file in work.rglob('*') if file.is_file()}, wanted)
            self.assertFalse(list(work.rglob('AGENTS.md')))
            self.assertFalse(list(work.rglob('.opencode')))

    def test_way0_configuration_is_bare_and_protects_allowlist(self):
        runner = (ROOT / 'checkout/runner/run.sh').read_text()
        script = runner.split("<<'PY'\n", 1)[1].split('\nPY\n', 1)[0]
        with tempfile.TemporaryDirectory() as temporary:
            path = pathlib.Path(temporary) / 'opencode.json'
            subprocess.run([sys.executable, '-I', '-c', script, str(path), '0',
                            str(ROOT / 'arms/a/harness/opencode.json'), '250'], check=True)
            config = json.loads(path.read_text())
        self.assertEqual(config['agents']['build']['steps'], 250)
        self.assertFalse(set(config) & {'instructions', 'plugin', 'plugins', 'skills'})
        self.assertEqual(config['permission']['external_directory'], 'deny')
        for kind in ('edit', 'write'):
            for path in ('checkout/platform/**', 'checkout/TEAM-RULES.md', 'arms/a/harness/**', 'opencode.json'):
                self.assertEqual(config['permission'][kind][path], 'deny')
        self.assertIn('sandboxed "$CELL/bin/drive"', runner)


class ScorerTest(unittest.TestCase):
    def test_new_arms_and_call_failure_measures(self):
        scorer = load('way_score', 'score.py')
        for arm in ('0', 'c'):
            with self.subTest(arm=arm), tempfile.TemporaryDirectory() as temporary:
                run = pathlib.Path(temporary)
                (run / 'agent').mkdir()
                for name in ('diff.numstat', 'outside.txt', 'rules.txt', 'agent.out'):
                    (run / name).write_text('')
                (run / 'hidden.jsonl').write_text(json.dumps({'Action': 'pass', 'Test': 'TestHidden/example'}) + '\n')
                if arm == 'c':
                    failures = ('transport', 'output_limit', 'not_json', 'schema', 'go_parse', 'refused')
                    records = [{'stage': 'fill', 'owner': 'example#Steps', 'failure_kind': kind,
                                'tokens': {'input': 10, 'output': 2}} for kind in failures]
                    (run / 'agent/calls.jsonl').write_text(''.join(json.dumps(record) + '\n' for record in records))
                    (run / 'agent/summary.json').write_text(json.dumps({'unassigned_share': .25, 'variant': 'C-bare'}))
                else:
                    event = {'type': 'tool_use', 'part': {'tool': 'edit', 'state': {'status': 'error'}}}
                    (run / 'agent/transcript.jsonl').write_text(json.dumps(event) + '\n')
                arguments = ['score.py', temporary, arm, 'local', 'example', '0', '0', '5']
                with mock.patch.object(sys, 'argv', arguments), contextlib.redirect_stdout(io.StringIO()):
                    scorer.main(expected=['example'])
                summary = json.loads((run / 'summary.json').read_text())
                self.assertTrue(summary['all_pass'])
                if arm == 'c':
                    self.assertEqual(summary['calls'], 6)
                    self.assertEqual(summary['failed_answers'], dict.fromkeys(failures, 1))
                    self.assertEqual(summary['tokens'], {'input': 60, 'output': 12})
                    self.assertEqual(summary['unassigned_share'], .25)
                    self.assertEqual(summary['variant'], 'C-bare')
                    self.assertEqual(summary['edit_errors'], 0)
                    (run / 'agent/summary.json').unlink()
                    with mock.patch.dict(os.environ, {'VARIANT': 'perfect'}), mock.patch.object(sys, 'argv', arguments), contextlib.redirect_stdout(io.StringIO()):
                        scorer.main(expected=['example'])
                    self.assertEqual(json.loads((run / 'summary.json').read_text())['variant'], 'perfect')
                else:
                    self.assertEqual(summary['edit_errors'], 1)


if __name__ == '__main__':
    unittest.main()
