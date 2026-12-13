"""One driver run on a public example; a recorded non-pass is a valid smoke result."""
import importlib.util
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parents[2]


def check_record(agent):
    summary = json.loads((agent / 'summary.json').read_text(encoding='utf-8'))
    calls = [json.loads(line) for line in (agent / 'calls.jsonl').read_text(encoding='utf-8').splitlines() if line.strip()]
    if not calls or not summary.get('calls'):
        raise ValueError('the driver gave no call record')
    if summary.get('failed_answers', {}).get('transport') or any(call.get('failure_kind') == 'transport' for call in calls):
        raise ValueError('the record shows a transport failure')


def main(model):
    if model.startswith('vllm/'):
        print('way C refuses vllm models: its driver calls Ollama directly', file=sys.stderr)
        return 2
    run = pathlib.Path(tempfile.mkdtemp(prefix='contracts-smoke-c-'))
    try:
        with (run / 'setup.out').open('w') as output:
            subprocess.run(['go', 'build', '-o', str(run / 'drive'), './cmd/drive'],
                           cwd=ROOT / 'checkout/arms/c', stdout=output, stderr=subprocess.STDOUT, check=True)
        spec = importlib.util.spec_from_file_location('public_examples', ROOT / 'checkout/arms/c/examples-dry-run.py')
        examples = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(examples)
        cell, work = examples.prepare(run, 'capture-payment')
        with (cell / 'driver.out').open('w') as output:
            subprocess.run([str(run / 'drive'), '-root', str(work), '-model', model,
                            '-record', str(cell / 'agent'), '-calls', '20', '-timeout', '300s',
                            str(cell / 'example.md'), 'checkout/arms/b/features/capture-payment'],
                           cwd=work, stdout=output, stderr=subprocess.STDOUT, env={**os.environ, 'VARIANT': ''})
        check_record(cell / 'agent')
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        print(f'c: FAIL ({run}): {error}')
        return 1
    print(f'c: ok ({run})')
    shutil.rmtree(run)
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1]))
