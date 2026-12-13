#!/bin/bash
# Preflight checks, then up to twenty exercises; --calibrate disables early stop.
set -eu
exec python3 "$(dirname "$0")/candidate.py" "$@"
