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
    lines = (root / 'arms/a/harness/AGENTS.md').read_text(encoding="utf-8").splitlines(keepends=True)
    for number, expected in (
        (17, '| Concern (TEAM-RULES.md) | Kit Helper | Reference Example |\n'),
        (30, '| Cross-service DAG saga, reverse undo, 1 deadline, recovery (R24–28) | `kit/saga` (`NewRunner`, `Execute`, `Retry`, `Service.Recover`) | `examples/ordersaga/ordersaga.go` |\n'),
    ):
        if len(lines) < number or lines[number - 1] != expected:
            raise ValueError(f'arms/a/harness/AGENTS.md line {number} does not match the expected example map')
    for name in PATHS:
        source, target = root / name, work / name
        target.parent.mkdir(parents=True, exist_ok=True)
        if source.is_dir():
            shutil.copytree(source, target)
        else:
            shutil.copyfile(source, target)
    with (work / 'arms/a/harness/KIT-API.md').open('a', encoding="utf-8") as output:
        output.write('\n' + lines[12] + '\n')
        output.write(''.join(lines[16:30]))
    (work / 'opencode.json').write_text('{}\n', encoding="utf-8")


if __name__ == '__main__':
    setup(*sys.argv[1:3])
