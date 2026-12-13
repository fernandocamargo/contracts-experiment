"""Run the driver on public examples only, rebuilding each missing contracts.go."""
import json
import os
import pathlib
import shutil
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parents[3]
B = pathlib.Path('checkout/arms/b')
NAMES = (
    'capture-payment', 'change-address', 'hold-seats', 'show-product', 'import-catalogue',
    'payment-events', 'customer-orders', 'list-customer-orders', 'place-order',
)


def prepare(base, name):
    cell = base / name
    work = cell / 'work'
    if cell.exists():
        raise SystemExit(f'already exists: {cell}')
    work.mkdir(parents=True)
    for path in ('go.mod', 'checkout/platform', str(B)):
        source, target = ROOT / path, work / path
        target.parent.mkdir(parents=True, exist_ok=True)
        if source.is_dir():
            shutil.copytree(source, target)
        else:
            shutil.copyfile(source, target)
    folder = work / B / 'features' / name
    (folder / 'contracts.go').unlink()
    (folder / 'zz_generated.go').unlink()
    tests = folder / 'feature_test.go'
    task = f'Rebuild the public example {name}, satisfying its feature settings and existing public tests.\n\n'
    task += (folder / 'feature.json').read_text() + '\n\n'
    manifest = json.loads(subprocess.check_output(
        ['go', 'run', './cmd/generate', '-slots', f'features/{name}'], cwd=work / B))
    task += 'The public vocabulary describes its declarations and decisions:\n\n'
    for entry in manifest:
        for declared in entry['types']:
            task += declared['name'] + '\n' + declared['comment'] + '\n\n'
        for slot in entry['slots']:
            task += slot['signature'] + '\n' + slot['comment'] + '\n\n'
    if tests.exists():
        task += tests.read_text()
    (cell / 'example.md').write_text(task)
    return cell, work


def main():
    binary, base = pathlib.Path(sys.argv[1]).resolve(), pathlib.Path(sys.argv[2]).resolve()
    names = sys.argv[3:] or NAMES
    if any(name not in NAMES for name in names):
        raise SystemExit('only the nine public examples are allowed')
    base.mkdir(parents=True, exist_ok=True)
    for name in names:
        cell, work = prepare(base, name)
        with (cell / 'driver.out').open('w') as output:
            result = subprocess.run([
                str(binary), '-root', str(work), '-model', 'ollama/qwen3-coder:30b-64k',
                '-record', str(cell / 'agent'), '-calls', '250', '-timeout', '60m',
                str(cell / 'example.md'), str(B / 'features' / name),
            ], cwd=work, stdout=output, stderr=subprocess.STDOUT, env=os.environ.copy())
        record = cell / 'agent/summary.json'
        summary = json.loads(record.read_text()) if record.exists() else {}
        with (cell / 'checks.out').open('w') as output:
            checked = subprocess.run(['bash', str(B / 'plus/scripts/check.sh')], cwd=work,
                                     stdout=output, stderr=subprocess.STDOUT, env=os.environ.copy())
        end_check = {'exit': checked.returncode, 'passes': checked.returncode == 0}
        (cell / 'end-check.json').write_text(json.dumps(end_check) + '\n')
        print(json.dumps({'example': name, 'exit': result.returncode, **summary,
                          'end_checks_pass': end_check['passes']}), flush=True)


if __name__ == '__main__':
    main()
