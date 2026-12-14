#!/usr/bin/env bash
set -euo pipefail
# The Go framework's linters, at pinned versions: golangci-lint (with staticcheck and every one of its checks inside,
# configured in .golangci.yml) and staticcheck on its own. `go run pkg@version` builds each tool in the module cache,
# so go.mod and the agents' workspaces stay as they are. The first run needs the network; later runs use the cache.
cd "$(dirname "$0")"
FRAMEWORK=(./checkout/arms/b/factory/... ./checkout/arms/b/cmd/... ./checkout/arms/b/service/... ./checkout/arms/b/features/...)
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run "${FRAMEWORK[@]}"
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 -checks all "${FRAMEWORK[@]}"
echo "LINT PASSED"
