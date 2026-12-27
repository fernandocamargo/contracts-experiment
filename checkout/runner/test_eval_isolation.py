import os
import pathlib
import subprocess
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[2]
RUNNER = ROOT / 'checkout/runner'


class EvaluationIsolationTest(unittest.TestCase):
    def test_shell_syntax(self):
        subprocess.run(['bash', '-n', *(str(RUNNER / name) for name in
                        ('run.sh', 'eval-sandbox.sh', 'linux/check-isolation.sh', 'linux/setup.sh'))], check=True)

    def test_evaluation_order_and_parent_redirection(self):
        script = (RUNNER / 'run.sh').read_text()
        self.assertLess(script.index('git diff --cached --numstat'), script.index('cp -R "$ROOT/checkout/tasks"'))
        self.assertIn('(cd "$EVAL_WORK" && eval_sandboxed go build ./...) > "$RUN/build.txt" 2>&1; BUILD=$?', script)
        self.assertIn('(cd "$EVAL_WORK" && eval_sandboxed go test -race -count=1 -timeout 600s -json ./checkout/zzcheck/) > "$RUN/hidden.jsonl" 2>&1', script)
        self.assertIn('EVAL_USER=${EVAL_USER:-$AGENT_USER}', script)
        self.assertIn('if [ "$(uname)" != Darwin ]; then', script)

    def test_diff_capture_records_candidate_changes(self):
        script = (RUNNER / 'run.sh').read_text()
        function = 'record_diff() {' + script.split('record_diff() {', 1)[1].split('\n  }', 1)[0] + '\n}'
        with tempfile.TemporaryDirectory() as temporary:
            work = pathlib.Path(temporary) / 'work'
            work.mkdir()
            subprocess.run(['git', 'init', '-q'], cwd=work, check=True)
            (work / 'feature.go').write_text('before\n')
            subprocess.run(['git', 'add', '.'], cwd=work, check=True)
            subprocess.run(['git', '-c', 'user.name=fixture', '-c', 'user.email=fixture@example.test',
                            'commit', '-qm', 'baseline'], cwd=work, check=True)
            (work / 'feature.go').write_text('after\n')
            (work / 'outside').write_text('outside\n')
            result = subprocess.run(['bash', '-c', function + '''
OWNED=(feature.go); ALLOWED='^feature.go$'
record_diff 3> "$1/numstat" 4> "$1/patch" 5> "$1/outside.txt"
''', 'test', str(work.parent)], cwd=work, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn('feature.go', (work.parent / 'numstat').read_text())
            self.assertIn('+after', (work.parent / 'patch').read_text())
            self.assertIn('outside', (work.parent / 'outside.txt').read_text())
            for name in ('numstat', 'patch', 'outside.txt'):
                (work.parent / name).unlink()

    def test_mock_evaluation_preserves_status_and_output(self):
        for system, network in (('Linux', '0'), ('Linux', '1'), ('Darwin', '0')):
            with self.subTest(system=system, network=network), tempfile.TemporaryDirectory() as temporary:
                base = pathlib.Path(temporary)
                bindir = base / 'bin'
                bindir.mkdir()
                scripts = {
                    'uname': '#!/bin/sh\necho ' + system + '\n',
                    'runuser': '#!/bin/bash\nprintf "runuser:%s\\n" "$2" >> "$TRACE"\nshift 3\nexec "$@"\n',
                    'unshare': '#!/bin/bash\nprintf "unshare\\n" >> "$TRACE"\nshift\nexec "$@"\n',
                    'ip': '#!/bin/sh\nexit 0\n',
                    'sandbox-exec': '#!/bin/sh\nshift 2\nexec "$@"\n',
                    'go': '#!/bin/sh\nif [ "$1" = build ]; then echo build-error >&2; exit 23; fi\necho "{\\"Action\\":\\"pass\\"}"\n',
                }
                for name, contents in scripts.items():
                    path = bindir / name
                    path.write_text(contents)
                    path.chmod(0o755)
                # The wrapper deliberately clears environment; the mocks get their trace location as a literal.
                for name in ('runuser', 'unshare'):
                    path = bindir / name
                    path.write_text(path.read_text().replace('"$TRACE"', '"' + str(base / 'trace') + '"'))
                result = subprocess.run(['bash', '-c', '''
. "$1/eval-sandbox.sh"
EVAL_USER=evaluator EVAL_NET="$2" EVAL_TMP="$3" PROFILE=fixture
(eval_sandboxed go build ./...) > "$3/build.txt" 2>&1; BUILD=$?
(eval_sandboxed go test -json ./checkout/zzcheck/) > "$3/hidden.jsonl" 2>&1
printf '%s' "$BUILD"
''', 'test', str(RUNNER), network, str(base)], env={**os.environ, 'PATH': str(bindir) + ':' + os.environ['PATH']},
                                        capture_output=True, text=True, check=True)
                self.assertEqual(result.stdout, '23')
                self.assertIn('build-error', (base / 'build.txt').read_text())
                self.assertEqual((base / 'hidden.jsonl').read_text(), '{"Action":"pass"}\n')
                if system == 'Linux':
                    trace = (base / 'trace').read_text()
                    self.assertIn('runuser:evaluator', trace)
                    self.assertEqual('unshare' in trace, network == '1')


if __name__ == '__main__':
    unittest.main()
