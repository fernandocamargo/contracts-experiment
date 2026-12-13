import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import time
import unittest

from model_settings import SETTINGS, opencode_models, provider_for
from token_scan import scan


ROOT = Path(__file__).resolve().parents[2]
RUNNER = ROOT / 'checkout/runner'
SCRIPT = (RUNNER / 'run.sh').read_text()
CONFIG = 'opencode_settings() {' + SCRIPT.split('opencode_settings() {', 1)[1].split('\nPY\n}', 1)[0] + '\nPY\n}\n'
MODELS = ('openai/gpt-6.3-astra', 'google/gemini-4-carbon', 'claude-agent/claude-opus-5-5')


class ConfigTests(unittest.TestCase):
    def test_only_the_selected_provider_is_enabled_with_the_same_step_budget(self):
        for arm in ('0', 'a', 'b', 'bp'):
            for model in (*MODELS, 'ollama/fixture', 'fixture:local'):
                with self.subTest(arm=arm, model=model), tempfile.TemporaryDirectory() as temporary:
                    path = Path(temporary) / 'opencode.json'
                    if arm == 'a':
                        path.write_bytes((ROOT / 'arms/a/harness/opencode.json').read_bytes())
                    auth = Path(temporary) / 'fake auth'
                    subprocess.run(['bash', '-uc', CONFIG + 'opencode_settings "$1" "$2"',
                                    'test', str(path), arm], check=True, capture_output=True,
                                   env={**os.environ, 'ROOT': str(ROOT), 'STEPS': '37',
                                        'MODEL': model, 'FRONTIER_AUTH': str(auth)})
                    config = json.loads(path.read_text())
                    provider = provider_for(model)
                    self.assertEqual(config['enabled_providers'], [provider])
                    self.assertNotIn('google-vertex', config['enabled_providers'])
                    self.assertEqual(set(config['provider']), {'ollama'} if provider == 'ollama' else set())
                    if arm in ('0', 'b'):
                        self.assertEqual(config['agents']['build']['steps'], 37)
                    self.assertEqual(config['permission']['external_directory'], 'deny')
                    if provider == 'claude-agent':
                        self.assertEqual(config['providers']['claude-agent']['settings']['configDir'], str(auth / 'claude'))
                    else:
                        self.assertNotIn('providers', config)

    def test_frontier_rows_have_no_options_and_never_enter_the_local_catalog(self):
        for model in MODELS:
            self.assertEqual(SETTINGS[model]['opencode_options'], {})
        self.assertEqual({provider_for(model) for model in SETTINGS if '/' in model}, {'openai', 'google', 'anthropic', 'claude-agent'})
        for model, settings in SETTINGS.items():
            if provider_for(model) != 'ollama':
                self.assertEqual(settings['opencode_options'], {})
                self.assertNotIn(model, opencode_models())
        for name in ('openai-local:fixture', 'google-vertex/fixture', 'claude/fixture'):
            self.assertEqual(provider_for(name), 'ollama')


def executable(path, text):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)
    path.chmod(0o755)


class RunnerFixture(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix='frontier-test-')
        self.addCleanup(self.temporary.cleanup)
        self.base = Path(self.temporary.name)
        self.root = self.base / 'repository'
        self.runner = self.root / 'checkout/runner'
        self.runner.mkdir(parents=True)
        for name in ('run.sh', 'smoke.sh', 'batch.sh', 'token_scan.py', 'model_settings.py'):
            shutil.copyfile(RUNNER / name, self.runner / name)
        for path in self.runner.glob('*.sh'):
            path.chmod(0o755)
        settings = self.root / 'checkout/arms/c/driver/model-settings.json'
        settings.parent.mkdir(parents=True)
        settings.write_text(json.dumps(SETTINGS))
        self.home = self.base / 'author-home'
        self.home.mkdir()
        self.auth = (self.base / 'fake auth').resolve()  # the runner resolves it: the sandbox matches real paths
        self.database = self.auth / 'home/.local/share/opencode/opencode.db'
        self.database.parent.mkdir(parents=True)
        self.connection = sqlite3.connect(self.database)
        self.addCleanup(self.connection.close)
        self.connection.execute('PRAGMA journal_mode=WAL')
        self.connection.execute('CREATE TABLE fixture (value TEXT)')
        self.connection.execute("INSERT INTO fixture VALUES ('fixture-row')")
        self.connection.execute('CREATE TABLE credential (id TEXT PRIMARY KEY, integration_id TEXT, label TEXT NOT NULL, value TEXT NOT NULL, '
                                'connector_id TEXT, method_id TEXT, active INTEGER, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL)')
        self.connection.execute("INSERT INTO credential VALUES ('rotating', 'openai', 'fixture', 'before-refresh', NULL, NULL, 1, 1, 1)")
        self.connection.commit()
        (self.auth / 'claude/projects/previous').mkdir(parents=True)
        (self.auth / 'claude/projects/previous/session.json').write_text('{}')
        (self.auth / 'claude/settings.json').write_text('{"fixture":true}')
        (self.root / 'go.mod').write_text('module fixture\n')
        (self.root / 'checkout/platform').mkdir()
        (self.root / 'checkout/TEAM-RULES.md').write_text('Fixture rules\n')
        (self.root / 'checkout/arms/b/features/probe').mkdir(parents=True)
        harness = self.root / 'arms/a/harness'
        harness.mkdir(parents=True)
        (harness / 'opencode.json').write_bytes((ROOT / 'arms/a/harness/opencode.json').read_bytes())
        executable(harness / 'scripts/setup-workspace.sh', '#!/bin/sh\ncp arms/a/harness/opencode.json opencode.json\n')
        executable(self.root / 'checkout/arms/b/plus/scripts/setup-workspace.sh', '#!/bin/sh\nexit 0\n')
        (self.runner / 'setup-way0.py').write_text('import pathlib, sys\npathlib.Path(sys.argv[2], "opencode.json").write_text("{}")\n')
        self.bin = self.base / 'bin'
        executable(self.bin / 'uname', '#!/bin/sh\nprintf "%s\\n" "${FAKE_OS:-Darwin}"\n')
        executable(self.bin / 'go', f'#!{sys.executable}\n' + '''import pathlib, sys
if sys.argv[1:3] == ['build', '-o']:
    target = pathlib.Path(sys.argv[3])
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text("#!/bin/sh\\ncase \\"$1\\" in\\njson) echo '{\\"name\\":\\"probe\\"}' ;;\\ntext) echo Fixture ;;\\nfolders) echo probe ;;\\nesac\\n")
    target.chmod(0o755)
''')
        executable(self.bin / 'sandbox-exec', f'#!{sys.executable}\n' + '''import os, pathlib, sys
pathlib.Path('sandbox-profile.txt').write_text(sys.argv[2])
os.execvp(sys.argv[3], sys.argv[3:])
''')
        executable(self.bin / 'opencode', f'#!{sys.executable}\n' + '''import json, os, pathlib, sqlite3, sys, time
home = pathlib.Path(os.environ['HOME'])
database = home / '.local/share/opencode/opencode.db'
expected = os.environ.get('EXPECT_AUTH', '1') == '1'
assert database.is_file() == expected
if expected:
    with sqlite3.connect(database) as connection:
        assert connection.execute('SELECT value FROM fixture').fetchall() == [('fixture-row',)]
        connection.execute("INSERT INTO fixture VALUES ('run-only')")
        connection.execute("UPDATE credential SET value = 'after-refresh', time_updated = 2 WHERE id = 'rotating'")
    with sqlite3.connect(database) as connection:
        connection.execute('PRAGMA wal_checkpoint(TRUNCATE)')  # the fixture sidecar below must not hide the update
    database.with_name('opencode.db-wal').write_bytes(b'fixture-sidecar')
observed = {'home': str(home), 'disabled': os.environ.get('OPENCODE_DISABLE_CLAUDE_CODE'),
            'claude_dir': os.environ.get('CLAUDE_CONFIG_DIR'), 'args': sys.argv[1:]}
pathlib.Path('observed.json').write_text(json.dumps(observed))
if os.environ.get('CLAUDE_CONFIG_DIR'):
    projects = pathlib.Path(os.environ['CLAUDE_CONFIG_DIR']) / 'projects/current'
    projects.mkdir(parents=True, exist_ok=True)
    (projects / 'session.json').write_text('{}')
pathlib.Path('smokecheck').mkdir(exist_ok=True)
pathlib.Path('smokecheck/smoke.go').write_text('package smokecheck\\nconst Ready = true\\n')
if os.environ.get('FAKE_LEAK'):
    print(os.environ['FAKE_LEAK'])
if os.environ.get('FAKE_SLEEP'):
    time.sleep(30)
sys.exit(int(os.environ.get('FAKE_EXIT', '0')))
''')
        self.env = {**os.environ, 'RUNNER_PASS_ENV': 'EXPECT_AUTH FAKE_LEAK FAKE_SLEEP FAKE_EXIT ROOT',
                    'PATH': str(self.bin) + os.pathsep + os.environ['PATH'],
                    'HOME': str(self.home), 'FRONTIER_AUTH': str(self.auth),
                    'WORKROOT': str(self.base / 'cells with "quotes"'),
                    'SHARED_GO': str(self.base / 'go-cache'), 'AGENT': 'smoke', 'LIMIT': '10', 'STEPS': '37',
                    'OPENCODE_DISABLE_CLAUDE_CODE': '1'}
        for name in ('VARIANT', 'CLAUDE_CONFIG_DIR', 'EXPECT_AUTH', 'FAKE_EXIT', 'FAKE_LEAK', 'FAKE_SLEEP', 'FAKE_OS'):
            self.env.pop(name, None)

    def run_smoke(self, model=MODELS[0], arm='b', **env):
        return subprocess.run(['bash', str(self.runner / 'run.sh'), arm, model, 'fixture'],
                              env={**self.env, **env}, capture_output=True, text=True, timeout=15)

    def record(self):
        return next((self.root / 'runs/checkout').iterdir())

    def assert_clean(self, refreshed=True):
        self.assertFalse(list((self.base / 'cells with "quotes"').rglob('opencode.db*')))
        self.assertEqual(self.connection.execute('SELECT value FROM fixture').fetchall(), [('fixture-row',)])
        # A refreshed sign-in goes back to the experiment's folder; nothing else of the run's database does (#1541).
        expected = 'after-refresh' if refreshed else 'before-refresh'  # no run copy, nothing to write back
        self.assertEqual(self.connection.execute('SELECT value FROM credential').fetchall(), [(expected,)])
        self.assertEqual((self.auth / 'claude/settings.json').read_text(), '{"fixture":true}')


class LifecycleTests(RunnerFixture):
    def test_consistent_backup_is_available_only_in_the_fresh_home_then_removed(self):
        result = self.run_smoke()
        self.assertEqual(result.returncode, 0, result.stderr)
        run = self.record()
        observed = json.loads((run / 'work/observed.json').read_text())
        self.assertEqual(observed['disabled'], '1')
        self.assertFalse(Path(observed['home']).exists())
        self.assertEqual(json.loads((run / 'budget.json').read_text()), {'steps': 37, 'seconds': 10})
        self.assertEqual(json.loads((run / 'summary.json').read_text())['token_scan'], 0)
        self.assertTrue((run / 'token-scan.txt').is_file())
        self.assertTrue((self.auth / 'claude/projects/previous/session.json').is_file())
        self.assert_clean()

    def test_claude_uses_its_folder_and_removes_only_projects(self):
        result = self.run_smoke(MODELS[2])
        self.assertEqual(result.returncode, 0, result.stderr)
        work = self.record() / 'work'
        observed = json.loads((work / 'observed.json').read_text())
        self.assertIsNone(observed['disabled'])
        self.assertEqual(observed['claude_dir'], str(self.auth / 'claude'))
        self.assertIn(f'(subpath "{self.auth / "claude"}")', (work / 'sandbox-profile.txt').read_text())
        self.assertFalse((self.auth / 'claude/projects').exists())
        self.assert_clean()

    def test_failed_agent_also_cleans_credentials_and_scans_its_record(self):
        result = self.run_smoke(MODELS[2], FAKE_EXIT='7')
        self.assertEqual(result.returncode, 7, result.stderr)
        self.assertFalse((self.auth / 'claude/projects').exists())
        self.assertEqual(json.loads((self.record() / 'summary.json').read_text())['token_scan'], 0)
        self.assert_clean()

    def test_failed_backup_is_quiet_and_cleans_up(self):
        executable(self.bin / 'sqlite3', '#!/bin/sh\nexit 1\n')
        result = self.run_smoke(MODELS[2])
        self.assertEqual(result.returncode, 1)
        self.assertIn('backup failed', result.stderr)
        self.assertFalse((self.auth / 'claude/projects').exists())
        self.assertEqual(json.loads((self.record() / 'summary.json').read_text())['token_scan'], 0)
        self.assert_clean(refreshed=False)

    def test_signal_cleans_up_after_stopping_the_agent(self):
        process = subprocess.Popen(['bash', str(self.runner / 'run.sh'), 'b', MODELS[2], 'fixture'],
                                   env={**self.env, 'FAKE_SLEEP': '1'}, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        try:
            deadline = time.monotonic() + 10
            while not list((self.base / 'cells with "quotes"').glob('*/work/observed.json')):
                if process.poll() is not None or time.monotonic() > deadline:
                    self.fail('fixture agent did not start')
                time.sleep(.02)
            process.terminate()
            _, errors = process.communicate(timeout=10)
            self.assertEqual(process.returncode, 143, errors)
            self.assertFalse((self.auth / 'claude/projects').exists())
            self.assert_clean()
        finally:
            if process.poll() is None:
                process.kill()
                process.communicate()

    def test_timeout_keeps_the_budget_and_cleans_up(self):
        result = self.run_smoke(MODELS[2], FAKE_SLEEP='1', LIMIT='1')
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.auth / 'claude/projects').exists())
        self.assertEqual(json.loads((self.record() / 'budget.json').read_text()), {'steps': 37, 'seconds': 1})
        self.assert_clean()

    @unittest.skipUnless(sys.platform == 'darwin' and shutil.which('sandbox-exec'), 'requires the macOS sandbox')
    def test_real_sandbox_denies_auth_except_the_selected_session_folder(self):
        probe = subprocess.run(['/usr/bin/sandbox-exec', '-p', '(version 1)(allow default)', '/usr/bin/true'],
                               capture_output=True, text=True)
        if probe.returncode and 'sandbox_apply' in probe.stderr:
            self.skipTest('the outer sandbox does not permit a nested sandbox')
        self.assertEqual(probe.returncode, 0, probe.stderr)
        self.env['WORKROOT'] = str(self.base / 'sandbox-cells')
        for model in (MODELS[0], MODELS[2]):
            result = self.run_smoke(model)
            self.assertEqual(result.returncode, 0, result.stderr)
            run = Path(result.stdout.strip().splitlines()[-1])
            profile = (run / 'work/sandbox-profile.txt').read_text()
            command = '''
if cat "$1" >/dev/null 2>&1; then exit 10; fi
if [ "$3" = 1 ]; then
  cat "$2/settings.json" >/dev/null || exit 11
  touch "$2/probe" || exit 12
  rm "$2/probe" || exit 13
else
  if cat "$2/settings.json" >/dev/null 2>&1; then exit 14; fi
fi
'''
            checked = subprocess.run(['/usr/bin/sandbox-exec', '-p', profile, '/bin/sh', '-c', command,
                                      'test', str(self.database), str(self.auth / 'claude'),
                                      '1' if model.startswith('claude-agent/') else '0'],
                                     env=self.env, capture_output=True, text=True)
            self.assertEqual(checked.returncode, 0, checked.stderr)

    def test_local_run_never_copies_credentials_or_cleans_the_sign_in_folder(self):
        result = self.run_smoke('ollama/fixture', EXPECT_AUTH='0')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((self.auth / 'claude/projects/previous/session.json').is_file())
        work = self.record() / 'work'
        self.assertEqual(json.loads((work / 'opencode.json').read_text())['enabled_providers'], ['ollama'])
        self.assertIn(f'(subpath "{self.auth}")', (work / 'sandbox-profile.txt').read_text())
        self.assert_clean(refreshed=False)

    def test_default_auth_location_uses_the_auth_home_not_the_fresh_home(self):
        default = self.home / '.contracts-experiment-auth'
        self.connection.close()
        self.auth.rename(default)
        self.env.pop('FRONTIER_AUTH')
        result = self.run_smoke()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((default / 'home/.local/share/opencode/opencode.db').is_file())

    def test_missing_database_fails_before_invoking_the_agent(self):
        result = self.run_smoke(FRONTIER_AUTH=str(self.base / 'absent'))
        self.assertEqual(result.returncode, 1)
        self.assertIn('database is missing', result.stderr)
        self.assertFalse(list((self.base / 'cells with "quotes"').rglob('observed.json')))

    def test_linux_and_way_c_refuse_before_creating_a_record(self):
        for model in MODELS:
            for arm, operating_system, message in (('b', 'Linux', 'require macOS'), ('c', 'Darwin', 'way C refuses')):
                with self.subTest(model=model, arm=arm):
                    result = self.run_smoke(model, arm, FAKE_OS=operating_system)
                    self.assertEqual(result.returncode, 2)
                    self.assertIn(message, result.stderr)
                    self.assertFalse((self.root / 'runs').exists())


class TokenScanTests(unittest.TestCase):
    def test_all_patterns_in_nested_text_and_binary_files_without_recording_matches(self):
        secrets = ('sk-fixture-value-0123456789abcdef', 'sk-ant-fixture-value-0123456789abcdef', 'AIzaFixtureValue0123456789abcdef',
                   'ya29.fixture-value-0123456789abcdef',
                   'eyJmaXh0dXJl.eyJwYXlsb2Fk.c2lnbmF0dXJl', 'Bearer ' + 'x' * 40)
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            (run / 'agent').mkdir()
            (run / 'work/.git/objects').mkdir(parents=True)
            (run / 'agent/transcript.jsonl').write_text('\n'.join(secrets[:3]))
            (run / 'work/blob.bin').write_bytes(b'\x00' + '\n'.join(secrets[3:]).encode() + b'\xff')
            # Git's objects are compressed: a scan of their bytes finds only chance matches, so it skips them.
            (run / 'work/.git/objects/fixture').write_bytes(b'\x00' + '\n'.join(secrets).encode() + b'\xff')
            (run / 'agent/short.txt').write_text('sk-j and AIza1 are too short to be keys')
            (run / 'summary.json').write_text('{"arm":"b"}')
            self.assertEqual(scan(run), 6)
            report = (run / 'token-scan.txt').read_text()
            self.assertEqual(json.loads(report), {'count': 6, 'files': ['agent/transcript.jsonl', 'work/blob.bin']})
            self.assertTrue(all(secret not in report for secret in secrets))
            self.assertEqual(json.loads((run / 'summary.json').read_text()), {'arm': 'b', 'token_scan': 6})
            self.assertEqual(scan(run), 6)

    def test_clean_record_and_unrelated_text(self):
        with tempfile.TemporaryDirectory() as temporary:
            run = Path(temporary)
            (run / 'fixture.txt').write_text('Bearer short\neyJonly.one-part\nordinary text\nrun-task-script\n')
            self.assertEqual(scan(run), 0)
            self.assertEqual(json.loads((run / 'token-scan.txt').read_text()), {'count': 0, 'files': []})


class SmokeAndBatchTests(RunnerFixture):
    def test_smoke_accepts_each_frontier_provider_in_all_four_ways(self):
        for model in MODELS:
            with self.subTest(model=model):
                result = subprocess.run(['bash', str(self.runner / 'smoke.sh'), model],
                                        env=self.env, capture_output=True, text=True, timeout=30)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                for arm in ('0', 'a', 'b', 'bp'):
                    self.assertIn(f'{arm}: ok', result.stdout)
                self.assert_clean()

    def test_smoke_refuses_linux_and_way_c_before_the_driver(self):
        for ways, operating_system, message in (('b', 'Linux', 'require macOS'), ('c', 'Darwin', 'way C refuses')):
            result = subprocess.run(['bash', str(self.runner / 'smoke.sh'), MODELS[0], ways],
                                    env={**self.env, 'FAKE_OS': operating_system}, capture_output=True, text=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn(message, result.stderr)
            self.assertFalse((self.root / 'runs').exists())

    def test_smoke_rejects_a_secret_and_keeps_the_record(self):
        result = subprocess.run(['bash', str(self.runner / 'smoke.sh'), MODELS[0], 'b'],
                                env={**self.env, 'FAKE_LEAK': 'sk-fixture-leak-0123456789abcdef'}, capture_output=True, text=True, timeout=15)
        self.assertEqual(result.returncode, 4)
        self.assertNotIn('sk-fixture-leak-0123456789abcdef', result.stdout + result.stderr)
        self.assertEqual(json.loads((self.record() / 'summary.json').read_text())['token_scan'], 1)

    def test_batch_does_not_retry_a_smoke_scan_failure(self):
        trace = self.base / 'smoke-count'
        executable(self.runner / 'smoke.sh', '#!/bin/sh\nprintf x >> "$SMOKE_TRACE"\nexit 4\n')
        result = subprocess.run(['bash', str(self.runner / 'batch.sh'), 'fixture', MODELS[0], '1', 'one'],
                                env={**self.env, 'WAYS': 'b', 'SMOKE_TRACE': str(trace)}, capture_output=True, text=True)
        self.assertEqual(result.returncode, 4, result.stdout + result.stderr)
        self.assertEqual(trace.read_text(), 'x')
        self.assertFalse(list((self.base / 'cells with "quotes"').glob('*/work/observed.json')))

    def test_batch_stops_at_the_first_positive_or_missing_scan(self):
        executable(self.runner / 'smoke.sh', '#!/bin/sh\nexit 0\n')
        executable(self.runner / 'run.sh', f'#!{sys.executable}\n' + '''import json, os, pathlib
root = pathlib.Path(__file__).resolve().parents[2]
counter = root / 'run-count'
count = int(counter.read_text()) + 1 if counter.exists() else 1
counter.write_text(str(count))
run = root / 'runs/checkout' / str(count)
run.mkdir(parents=True)
summary = {} if os.environ.get('MISSING_SCAN') else {'token_scan': int(os.environ['SCAN_COUNT'])}
(run / 'summary.json').write_text(json.dumps(summary))
print(f'{count}: build ok')
''')
        for missing in (False, True):
            with self.subTest(missing=missing):
                counter = self.root / 'run-count'
                counter.unlink(missing_ok=True)
                shutil.rmtree(self.root / 'runs', ignore_errors=True)
                result = subprocess.run(['bash', str(self.runner / 'batch.sh'), 'fixture', MODELS[0], '1', 'one', 'two'],
                                        env={**self.env, 'WAYS': 'b', 'SCAN_COUNT': '1', 'MISSING_SCAN': '1' if missing else ''},
                                        capture_output=True, text=True)
                self.assertEqual(result.returncode, 4, result.stdout + result.stderr)
                self.assertEqual(counter.read_text(), '1')
                self.assertIn('batch stops here', result.stdout)
