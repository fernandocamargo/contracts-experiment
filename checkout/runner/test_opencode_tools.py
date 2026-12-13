import json
import os
import pathlib
import subprocess
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[2]


class OpenCodeToolsTest(unittest.TestCase):
    def test_all_opencode_ways_deny_unrestricted_tools(self):
        runner = (ROOT / 'checkout/runner/run.sh').read_text()
        function = 'opencode_settings() {' + runner.split('opencode_settings() {', 1)[1]
        function = function.split('\nPY\n}', 1)[0] + '\nPY\n}\n'
        source = ROOT / 'arms/a/harness/opencode.json'
        for arm in ('0', 'a', 'b', 'bp'):
            with self.subTest(arm=arm), tempfile.TemporaryDirectory() as temporary:
                path = pathlib.Path(temporary) / 'opencode.json'
                if arm == 'a':
                    path.write_bytes(source.read_bytes())
                subprocess.run(
                    ['bash', '-c', function + 'opencode_settings "$1" "$2"', 'test', str(path), arm],
                    env={**os.environ, 'ROOT': str(ROOT), 'STEPS': '250'}, check=True,
                )
                config = json.loads(path.read_text())
                for tool in ('execute', 'webfetch', 'websearch', 'subagent'):
                    with self.subTest(tool=tool):
                        self.assertEqual(config['permission'].get(tool), 'deny')


if __name__ == '__main__':
    unittest.main()
