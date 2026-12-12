#!/bin/bash
# From the Mac: copies a rented machine's run records and batch lists into this repository's runs/checkout/.
# checkout/runner/linux/pull.sh <user@host> [port]
set -eu
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
TARGET=$1; PORT=${2:-22}
rsync -a -e "ssh -o StrictHostKeyChecking=accept-new -p $PORT" "$TARGET:/root/contracts-experiment/runs/checkout/" "$ROOT/runs/checkout/"
