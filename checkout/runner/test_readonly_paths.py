import importlib.util
import json
import os
import pathlib
import shutil
import stat
import subprocess
import tempfile
import unittest
from unittest import mock


ROOT = pathlib.Path(__file__).resolve().parents[2]
RUNNER = (ROOT / 'checkout/runner/run.sh').read_text()
SETTINGS = 'opencode_settings() {' + RUNNER.split('opencode_settings() {', 1)[1].split('\nPY\n}', 1)[0] + '\nPY\n}\n'
spec = importlib.util.spec_from_file_location('readonly', ROOT / 'checkout/runner/readonly.py')
readonly = importlib.util.module_from_spec(spec)
spec.loader.exec_module(readonly)


def settings(path, arm):
    result = subprocess.run(
        ['bash', '-c', SETTINGS + 'opencode_settings "$1" "$2"', 'test', str(path), arm],
        env={**os.environ, 'ROOT': str(ROOT), 'STEPS': '250'}, check=True, capture_output=True, text=True,
    )
    return result.stdout.splitlines()


class ReadonlyPathsTest(unittest.TestCase):
    def test_every_way_keeps_permission_denials_and_excludes_loop_writes_from_modes(self):
        plain = {'checkout/platform/**', 'checkout/TEAM-RULES.md', 'arms/a/harness/**', 'opencode.json'}
        factory = {'checkout/platform/**', 'checkout/TEAM-RULES.md', 'checkout/arms/b/factory/**',
                   'checkout/arms/b/cmd/**', 'checkout/arms/b/REFERENCE.md', '**/zz_generated.go',
                   '**/feature.json', 'opencode.json'}
        expected = {'0': plain, 'a': plain | {'AGENTS.md', '.opencode/**'}, 'b': factory,
                    'bp': factory | {'checkout/arms/b/plus/**', 'AGENTS.md', '.opencode/**'}, 'c': factory}
        for arm, wanted in expected.items():
            with self.subTest(arm=arm), tempfile.TemporaryDirectory() as temporary:
                path = pathlib.Path(temporary) / 'opencode.json'
                if arm == 'a':
                    path.write_bytes((ROOT / 'arms/a/harness/opencode.json').read_bytes())
                permission_paths = set(settings('--permission-paths', arm))
                self.assertEqual(permission_paths, wanted)
                self.assertEqual(set(settings('--file-mode-paths', arm)),
                                 permission_paths - {'opencode.json', 'AGENTS.md', '.opencode/**'})
                settings(path, arm)
                config = json.loads(path.read_text())
                for kind in ('edit', 'write'):
                    self.assertEqual({key for key, value in config['permission'][kind].items() if value == 'deny'}, permission_paths)

    def test_modes_protect_files_and_parents_but_leave_generator_outputs_writable(self):
        for arm in ('0', 'a', 'b', 'bp', 'c'):
            with self.subTest(arm=arm), tempfile.TemporaryDirectory() as temporary:
                cell = pathlib.Path(temporary)
                work = cell / 'work'
                files = ('checkout/platform/api.go', 'checkout/TEAM-RULES.md', 'opencode.json',
                         'arms/a/harness/run.sh', 'AGENTS.md', '.opencode/plugin.ts',
                         'checkout/arms/b/factory/core.go', 'checkout/arms/b/cmd/generate/main.go',
                         'checkout/arms/b/REFERENCE.md', 'checkout/arms/b/plus/run.sh',
                         'checkout/arms/b/features/probe/feature.json', 'checkout/arms/b/features/probe/contracts.go',
                         'checkout/arms/b/features/probe/zz_generated.go', 'checkout/arms/b/features/example/zz_generated.go',
                         'checkout/arms/b/service/zz_generated.go', 'unrelated/zz_generated.go',
                         'arms/a/features/probe/main.go', 'go.mod')
                for name in files:
                    path = work / name
                    path.parent.mkdir(parents=True, exist_ok=True)
                    path.write_text('fixture\n')
                executable = work / ('arms/a/harness/run.sh' if arm in ('0', 'a') else 'checkout/arms/b/plus/run.sh')
                executable.chmod(0o755)
                patterns = settings('--file-mode-paths', arm)
                with mock.patch.object(readonly.os, 'chown') as chown:
                    readonly.protect(cell, '\n'.join(patterns))
                for name in files:
                    path = work / name
                    denied = any(path in (work / pattern[:-3]).rglob('*') if pattern.endswith('/**')
                                 else path in work.glob(pattern) for pattern in patterns)
                    generated = name.startswith('checkout/arms/b/features/') and name.endswith('/zz_generated.go')
                    generated |= name == 'checkout/arms/b/service/zz_generated.go'
                    protected = denied and not generated
                    # A protected path: root keeps the only write bit (#1514). Any other path: the agent can write it.
                    if protected:
                        self.assertFalse(path.stat().st_mode & 0o022, name)
                    else:
                        self.assertTrue(path.stat().st_mode & 0o200, name)
                    if protected:
                        self.assertEqual(path.stat().st_mode & 0o444, 0o444, name)
                        chown.assert_any_call(path, 0, 0)
                        for parent in path.parents:
                            if parent.stat().st_mode & 0o022:
                                self.assertTrue(parent.stat().st_mode & stat.S_ISVTX, parent)
                                chown.assert_any_call(parent, 0, cell.stat().st_gid)
                            if parent == cell:
                                break
                self.assertEqual(executable.stat().st_mode & 0o111, 0o111)
                for path in work.rglob('*'):
                    if path.is_dir():
                        self.assertTrue(path.stat().st_mode & stat.S_IXGRP, path)
                        path.chmod(0o755)
                cell.chmod(0o755)

    def test_generator_can_create_and_overwrite_outputs_after_protection(self):
        with tempfile.TemporaryDirectory() as temporary:
            cell = pathlib.Path(temporary)
            work = cell / 'work'
            work.mkdir()
            shutil.copyfile(ROOT / 'go.mod', work / 'go.mod')
            base = work / 'checkout/arms/b'
            for name in ('cmd/generate', 'features', 'service'):
                shutil.copytree(ROOT / 'checkout/arms/b' / name, base / name)
            probe = base / 'features/readonly-probe'
            probe.mkdir()
            (probe / 'feature.json').write_text('{"route":"GET /readonly-probe"}\n')

            def generate():
                result = subprocess.run(
                    ['go', 'generate', './features'], cwd=base,
                    env={**os.environ, 'GOCACHE': os.environ.get('GOCACHE', str(cell / 'gocache'))},
                    capture_output=True, text=True,
                )
                self.assertEqual(result.returncode, 0, result.stderr)

            generate()
            with mock.patch.object(readonly.os, 'chown'):
                readonly.protect(cell, '\n'.join(settings('--file-mode-paths', 'b')))
            for path in base.glob('features/*/zz_generated.go'):
                path.unlink()
            (base / 'service/zz_generated.go').unlink()
            (probe / 'contracts.go').unlink()
            generate()
            generate()
            self.assertTrue((base / 'service/zz_generated.go').is_file())
            self.assertTrue((probe / 'contracts.go').is_file())
            for manifest in base.glob('features/*/feature.json'):
                wiring = manifest.with_name('zz_generated.go')
                self.assertTrue(wiring.is_file(), wiring)
                self.assertTrue(wiring.stat().st_mode & stat.S_IWUSR, wiring)
            for path in work.rglob('*'):
                if path.is_dir():
                    path.chmod(0o755)
            cell.chmod(0o755)


if __name__ == '__main__':
    unittest.main()
