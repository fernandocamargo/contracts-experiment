import json
import os
from pathlib import Path
import shlex
import shutil
import signal
import subprocess
import sys
import tempfile
import unittest

from model_settings import DENIED_TOOLS, SETTINGS, VLLM_MODELS, provider_for
from test_frontier import CONFIG, ROOT, RUNNER, RunnerFixture, executable


class ConfigTests(unittest.TestCase):
    def test_isolation_check_uses_the_selected_server_and_config(self):
        script = (RUNNER / 'linux/check-isolation.sh').read_text()
        function = 'check_server() {' + script.split('check_server() {', 1)[1].split('\n}', 1)[0] + '\n}\n'
        for serving, model, url in (('vllm', 'vllm/qwen3-14b', 'http://127.0.0.1:8000/v1/models'),
                                    ('ollama', '', 'http://127.0.0.1:11434/api/version')):
            with self.subTest(serving=serving):
                result = subprocess.run(['bash', '-uc', 'must() { shift; printf "%s\\n" "$@"; }\n' + function
                                         + 'check_server\nprintf "model=%s\\n" "$MODEL"'],
                                        env={**os.environ, 'SERVING': serving, 'VLLM_MODEL': 'qwen3-14b'},
                                        capture_output=True, text=True, check=True)
                self.assertEqual(result.stdout.splitlines(), ['curl', '-fsS', url, 'model=' + model])

    def config(self, arm, model):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / 'opencode.json'
            if arm == 'a':
                path.write_bytes((ROOT / 'arms/a/harness/opencode.json').read_bytes())
            subprocess.run(['bash', '-uc', CONFIG + 'opencode_settings "$1" "$2"', 'test', str(path), arm],
                           env={**os.environ, 'ROOT': str(ROOT), 'STEPS': '37', 'MODEL': model},
                           capture_output=True, text=True, check=True)
            return json.loads(path.read_text())

    def test_native_provider_keeps_each_ways_permissions_tools_and_steps(self):
        for arm in ('0', 'a', 'b', 'bp'):
            baseline = self.config(arm, 'ollama/fixture')
            for name in VLLM_MODELS:
                with self.subTest(arm=arm, name=name):
                    config = self.config(arm, 'vllm/' + name)
                    self.assertEqual(provider_for('vllm/' + name), 'vllm')
                    self.assertEqual(config['enabled_providers'], ['vllm'])
                    self.assertEqual(set(config['provider']), {'vllm'})
                    provider = config['provider']['vllm']
                    self.assertEqual(provider['npm'], '@ai-sdk/openai-compatible')
                    self.assertEqual(provider['options']['baseURL'], 'http://127.0.0.1:8000/v1')
                    self.assertEqual(set(provider['models']), {name})
                    self.assertEqual(provider['models'][name]['limit'], {'context': 32768, 'output': 8192})
                    self.assertTrue(provider['models'][name]['tool_call'])
                    self.assertEqual(config['permission'], baseline['permission'])
                    for tool in DENIED_TOOLS:
                        self.assertEqual(config['permission'][tool], 'deny')
                    for field in ('provider', 'enabled_providers'):
                        config.pop(field)
                    self.assertEqual(config, {k: v for k, v in baseline.items()
                                              if k not in ('provider', 'enabled_providers')})


class LifecycleTests(RunnerFixture):
    def setUp(self):
        super().setUp()
        executable(self.bin / 'chown', '#!/bin/sh\nexit 0\n')
        executable(self.bin / 'runuser', '#!/bin/sh\nshift 3\nexec "$@"\n')
        (self.runner / 'readonly.py').write_text('import sys\nassert sys.argv[1] == "protect"\n')
        self.env.update(FAKE_OS='Linux', EXPECT_AUTH='0')

    def test_linux_smoke_accepts_every_native_model_in_all_four_ways(self):
        for name in VLLM_MODELS:
            with self.subTest(name=name):
                result = subprocess.run(['bash', str(self.runner / 'smoke.sh'), 'vllm/' + name],
                                        env=self.env, capture_output=True, text=True, timeout=30)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                for arm in ('0', 'a', 'b', 'bp'):
                    self.assertIn(f'{arm}: ok', result.stdout)
                self.assert_clean(refreshed=False)

    def test_native_run_uses_the_same_budget_without_credentials(self):
        model = 'vllm/qwen3-14b'
        result = self.run_smoke(model)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        run = self.record()
        self.assertEqual(json.loads((run / 'budget.json').read_text()), {'steps': 37, 'seconds': 10})
        observed = json.loads((run / 'work/observed.json').read_text())
        self.assertEqual(observed['args'][observed['args'].index('--model') + 1], model)
        self.assertEqual(observed['disabled'], '1')
        self.assertIsNone(observed['claude_dir'])
        self.assertEqual(json.loads((run / 'summary.json').read_text())['token_scan'], 0)
        self.assert_clean(refreshed=False)

    def test_way_c_refuses_before_creating_a_record_or_invoking_the_driver(self):
        for name in VLLM_MODELS:
            model = 'vllm/' + name
            for script, args in (('run.sh', ['c', model, 'fixture']),
                                 ('smoke.sh', [model, 'c']), ('smoke.sh', [model, '0', 'c'])):
                with self.subTest(name=name, script=script, args=args):
                    result = subprocess.run(['bash', str(self.runner / script), *args], env=self.env,
                                            capture_output=True, text=True)
                    self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
                    self.assertIn('driver calls Ollama directly', result.stderr)
                    self.assertFalse((self.root / 'runs').exists())
        result = subprocess.run([sys.executable, '-I', str(RUNNER / 'smoke-c.py'), model],
                                env=self.env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertIn('driver calls Ollama directly', result.stderr)

    def test_unknown_native_models_fail_before_creating_a_record(self):
        result = self.run_smoke('vllm/unknown')
        self.assertEqual(result.returncode, 2)
        self.assertIn('unknown vllm model', result.stderr)
        self.assertFalse((self.root / 'runs').exists())

    def test_batch_refuses_mixed_serving_conditions_before_smoke(self):
        for models in ('vllm/qwen3-14b,ollama/fixture', 'fixture:local,vllm/qwen3-14b',
                       'vllm/qwen3-14b,openai/fixture'):
            with self.subTest(models=models):
                result = subprocess.run(['bash', str(self.runner / 'batch.sh'), 'fixture', models, '1', 'one'],
                                        env=self.env, capture_output=True, text=True)
                self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
                self.assertIn('separate serving condition', result.stderr)
                self.assertFalse((self.root / 'runs').exists())


class SetupTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix='native-setup-')
        self.addCleanup(self.temporary.cleanup)
        self.base = Path(self.temporary.name)
        self.runner = self.base / 'repository/checkout/runner'
        (self.runner / 'linux').mkdir(parents=True)
        shutil.copyfile(RUNNER / 'model_settings.py', self.runner / 'model_settings.py')
        settings = self.runner.parent / 'arms/c/driver/model-settings.json'
        settings.parent.mkdir(parents=True)
        settings.write_text(json.dumps(SETTINGS))
        self.pidfile = self.base / 'server.pid'
        self.trace = self.base / 'server.json'
        source = (RUNNER / 'linux/setup-vllm.sh').read_text()
        for before, after in (('/opt/contracts-vllm', str(self.base / 'venv')),
                              ('/run/contracts-vllm.pid', str(self.pidfile)),
                              ('/var/log/vllm.log', str(self.base / 'server.log'))):
            source = source.replace(before, shlex.quote(after))
        self.setup = self.runner / 'linux/setup-vllm.sh'
        self.setup.write_text(source)
        self.bin = self.base / 'bin'
        executable(self.bin / 'python3', f'#!{sys.executable}\n' + '''import os, pathlib, shutil, sys
if sys.argv[1:3] == ['-m', 'venv']:
    folder = pathlib.Path(sys.argv[3]) / 'bin'
    folder.mkdir(parents=True)
    shutil.copyfile(os.environ['FAKE_PIP'], folder / 'python')
    shutil.copyfile(os.environ['FAKE_SERVER'], folder / 'vllm')
    for path in folder.iterdir(): path.chmod(0o755)
else:
    os.execv(sys.executable, [sys.executable, *sys.argv[1:]])
''')
        executable(self.base / 'pip', f'#!{sys.executable}\n' + '''import json, os, pathlib, sys
pathlib.Path(os.environ['INSTALL_TRACE']).write_text(json.dumps(sys.argv[1:]))
''')
        executable(self.base / 'server', f'#!{sys.executable}\n' + '''import json, os, pathlib, sys, time
if os.environ.get('SERVER_MODE') == 'crash': sys.exit(9)
pathlib.Path(os.environ['SERVER_TRACE']).write_text(json.dumps(
    {'args': sys.argv[1:], 'cwd': os.getcwd(), 'cache': os.environ['HF_HOME']}))
time.sleep(30)
''')
        executable(self.bin / 'setsid', f'#!{sys.executable}\n' + '''import os, sys
os.setsid()
os.execvp(sys.argv[1], sys.argv[1:])
''')
        executable(self.bin / 'nohup', '#!/bin/sh\nexec "$@"\n')
        executable(self.bin / 'curl', f'#!{sys.executable}\n' + '''import json, os, pathlib, sys
path = pathlib.Path(os.environ['SERVER_TRACE'])
if not path.exists(): sys.exit(1)
args = json.loads(path.read_text())['args']
name = args[args.index('--served-model-name') + 1]
if os.environ.get('SERVER_MODE') == 'wrong-model': name = 'stale-server'
context = 65536 if os.environ.get('SERVER_MODE') == 'wrong-context' else 32768
print(json.dumps({'data': [{'id': name, 'max_model_len': context}]}))
''')
        executable(self.bin / 'seq', '#!/bin/sh\nprintf "1\\n2\\n3\\n4\\n5\\n"\n')
        executable(self.bin / 'sleep', f'#!{sys.executable}\nimport time\ntime.sleep(.05)\n')
        self.env = {**os.environ, 'PATH': str(self.bin) + os.pathsep + os.environ['PATH'],
                    'FAKE_PIP': str(self.base / 'pip'), 'FAKE_SERVER': str(self.base / 'server'),
                    'INSTALL_TRACE': str(self.base / 'install.json'), 'SERVER_TRACE': str(self.trace)}
        self.env.pop('SERVER_MODE', None)
        self.addCleanup(self.stop_server)

    def stop_server(self):
        if self.pidfile.exists():
            try:
                os.killpg(int(self.pidfile.read_text()), signal.SIGTERM)
            except ProcessLookupError:
                pass
            self.pidfile.unlink()

    def test_install_and_launch_one_model_with_its_parser_context_and_loopback_address(self):
        expected = {
            'devstral-small-2505': ('mistralai/Devstral-Small-2505', 'mistral'),
            'qwen2.5-coder-14b-instruct': ('Qwen/Qwen2.5-Coder-14B-Instruct', 'hermes'),
            'qwen3-14b': ('Qwen/Qwen3-14B', 'hermes'),
        }
        for name, (repository, parser) in expected.items():
            with self.subTest(name=name):
                self.trace.unlink(missing_ok=True)
                result = subprocess.run(['bash', str(self.setup), name], env=self.env,
                                        capture_output=True, text=True, timeout=10)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual(json.loads((self.base / 'install.json').read_text()),
                                 ['-m', 'pip', 'install', 'vllm==0.21.0'])
                observed = json.loads(self.trace.read_text())
                self.assertEqual(observed['cwd'], '/')
                self.assertEqual(observed['cache'], '/opt/contracts-huggingface')
                args = observed['args']
                self.assertEqual(args[:2], ['serve', repository])
                self.assertIn('--enable-auto-tool-choice', args)
                for flag, value in (('--served-model-name', name), ('--tool-call-parser', parser),
                                    ('--max-model-len', '32768'), ('--host', '127.0.0.1'), ('--port', '8000')):
                    self.assertEqual(args[args.index(flag) + 1], value)
                if name.startswith('devstral'):
                    for flag in ('--tokenizer-mode', '--config-format', '--load-format'):
                        self.assertEqual(args[args.index(flag) + 1], 'mistral')
                if name == 'qwen3-14b':
                    self.assertEqual(args[args.index('--reasoning-parser') + 1], 'qwen3')
                    self.assertEqual(json.loads(args[args.index('--default-chat-template-kwargs') + 1]),
                                     {'enable_thinking': False})
                self.stop_server()
                shutil.rmtree(self.base / 'venv')

    def test_unknown_model_installs_and_starts_nothing(self):
        result = subprocess.run(['bash', str(self.setup), 'unknown'], env=self.env,
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 2)
        self.assertFalse((self.base / 'install.json').exists())
        self.assertFalse(self.pidfile.exists())

    def test_startup_exit_or_wrong_model_or_context_fails_readiness(self):
        for mode in ('crash', 'wrong-model', 'wrong-context'):
            with self.subTest(mode=mode):
                result = subprocess.run(['bash', str(self.setup), 'qwen3-14b'],
                                        env={**self.env, 'SERVER_MODE': mode},
                                        capture_output=True, text=True, timeout=10)
                self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
                self.assertIn('see ', result.stderr)
                self.assertFalse(self.pidfile.exists())
                self.trace.unlink(missing_ok=True)
                shutil.rmtree(self.base / 'venv')

    def test_setup_refuses_invalid_selection_before_system_changes(self):
        for selection in ({'SERVING': 'unknown'}, {'SERVING': 'vllm', 'VLLM_MODEL': ''},
                          {'SERVING': 'vllm', 'VLLM_MODEL': 'unknown'}):
            with self.subTest(selection=selection):
                result = subprocess.run(['bash', str(RUNNER / 'linux/setup.sh')],
                                        env={**self.env, **selection}, capture_output=True, text=True, timeout=10)
                self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
                self.assertFalse((self.base / 'install.json').exists())

    def test_push_forwards_setup_selection_with_shell_quoting(self):
        for name in ('git', 'scp'):
            executable(self.bin / name, '#!/bin/sh\nexit 0\n')
        executable(self.bin / 'ssh', f'#!{sys.executable}\n' + '''import os, pathlib, sys
pathlib.Path(os.environ['SSH_TRACE']).write_text(sys.argv[-1])
''')
        model = "qwen3-14b'; touch should-not-exist; #"
        result = subprocess.run(['bash', str(RUNNER / 'linux/push.sh'), 'root@fixture'],
                                env={**self.env, 'SERVING': 'vllm', 'VLLM_MODEL': model,
                                     'SSH_TRACE': str(self.base / 'ssh.txt')}, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        command = (self.base / 'ssh.txt').read_text().split('&& ', 1)[1].splitlines()[0]
        arguments = shlex.split(command)
        self.assertIn('SERVING=vllm', arguments)
        self.assertIn('VLLM_MODEL=' + model, arguments)
        self.assertEqual(arguments[-1], 'checkout/runner/linux/setup.sh')
