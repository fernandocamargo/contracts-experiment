"""Copy the bare plain-Go workspace's explicit allowlist."""
import pathlib
import shutil
import sys


PATHS = (
    'go.mod', 'checkout/platform', 'checkout/TEAM-RULES.md',
    'arms/a/harness/kit', 'arms/a/harness/KIT-API.md', 'arms/a/harness/examples',
)


def setup(root, work):
    root, work = pathlib.Path(root), pathlib.Path(work)
    for name in PATHS:
        source, target = root / name, work / name
        target.parent.mkdir(parents=True, exist_ok=True)
        if source.is_dir():
            shutil.copytree(source, target)
        else:
            shutil.copyfile(source, target)
    lines = (root / 'arms/a/harness/AGENTS.md').read_text().splitlines(keepends=True)
    with (work / 'arms/a/harness/KIT-API.md').open('a') as output:
        output.write('\n')
        output.write(''.join(lines[16:30]))
    (work / 'opencode.json').write_text('{}\n')


if __name__ == '__main__':
    setup(*sys.argv[1:3])
