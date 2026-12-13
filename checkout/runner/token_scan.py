"""Record possible secret counts and filenames without recording matched bytes."""
import json
from pathlib import Path
import re
import sys


TOKEN = re.compile(
    rb"(?<![A-Za-z0-9_])(?:(?:sk-ant-|sk-|AIza|ya29\.)[A-Za-z0-9_-]{20,}"
    rb"|eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+"
    rb"|(?i:Bearer)[ \t]+[A-Za-z0-9._~+/-]{20,}=*)"
)


def scan(run):
    run = Path(run)
    report = run / 'token-scan.txt'
    count, files = 0, []
    for path in sorted(run.rglob('*')):
        # Git's objects are compressed, so their bytes match short patterns by chance (a pilot run's work/.git did).
        if path == report or path.is_symlink() or not path.is_file() or '.git/objects' in path.as_posix():
            continue
        matches = sum(1 for _ in TOKEN.finditer(path.read_bytes()))
        if matches:
            count += matches
            files.append(str(path.relative_to(run)))
    report.write_text(json.dumps({'count': count, 'files': files}, indent=2) + '\n', encoding='utf-8')
    summary_path = run / 'summary.json'
    summary = json.loads(summary_path.read_text(encoding='utf-8')) if summary_path.exists() else {}
    summary['token_scan'] = count
    summary_path.write_text(json.dumps(summary, indent=1) + '\n', encoding='utf-8')
    return count


def check(run):
    try:
        count = json.loads(Path(run, 'summary.json').read_text(encoding='utf-8'))['token_scan']
        if type(count) is not int or count < 0:
            raise ValueError('invalid count')
    except (OSError, ValueError, KeyError, TypeError):
        print('token scan is missing or invalid', file=sys.stderr)
        return 2
    if count:
        print(f'token scan found {count} possible secret(s); see token-scan.txt', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    if sys.argv[1:2] == ['--check']:
        sys.exit(check(sys.argv[2]))
    try:
        scan(sys.argv[1])
    except (OSError, ValueError, TypeError):
        print('token scan failed', file=sys.stderr)
        sys.exit(1)
