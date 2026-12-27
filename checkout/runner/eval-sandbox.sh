#!/bin/bash
# Shared by run.sh and the Linux isolation check. EVAL_NET is set once before evaluation.
eval_network() {
  EVAL_NET=0
  if command -v ip >/dev/null 2>&1 && unshare -n sh -c 'ip link set lo up' >/dev/null 2>&1; then
    EVAL_NET=1
  else
    echo "warning: evaluation network isolation unavailable; outbound connections are not blocked" >&2
  fi
}
eval_sandboxed() {
  if [ "$(uname)" = Darwin ]; then
    env -i PATH="$PATH" HOME="$EVAL_TMP" TMPDIR="$EVAL_TMP" GOPATH="$EVAL_TMP/gopath" \
      GOCACHE="$EVAL_TMP/gocache" GOPROXY=off sandbox-exec -p "$PROFILE" "$@"
  elif [ "$EVAL_NET" = 1 ]; then
    unshare -n bash -c 'ip link set lo up || exit 1; exec runuser -u "$1" -- env -i PATH="$2" HOME="$3" TMPDIR="$3" GOPATH="$3/gopath" GOCACHE="$3/gocache" GOPROXY=off "${@:4}"' bash "$EVAL_USER" "$PATH" "$EVAL_TMP" "$@"
  else
    runuser -u "$EVAL_USER" -- env -i PATH="$PATH" HOME="$EVAL_TMP" TMPDIR="$EVAL_TMP" \
      GOPATH="$EVAL_TMP/gopath" GOCACHE="$EVAL_TMP/gocache" GOPROXY=off "$@"
  fi
}
