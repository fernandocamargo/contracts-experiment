#!/bin/bash
# Twenty exercises, ten fill calls and one residency record.
set -eu
exec python3 "$(dirname "$0")/candidate.py" "$@"
