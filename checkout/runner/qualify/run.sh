#!/bin/bash
# One bare qualification run, on the Linux pod as root.
set -eu
exec python3 "$(dirname "$0")/run.py" "$@"
