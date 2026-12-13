Implemented the protected-path changes on branch `readonly`, starting from `d44b586`. No commits were made. Files under `arms/` and `checkout/arms/` were not changed. The prohibited task, hidden-test, command and run directories were not read. No model or real Ollama server was started.

The lists below are defined once in `checkout/runner/run.sh`. The edit/write permissions and Linux permission setup consume those same lists. Existing shell guards remain.

| Way | Protected path patterns, relative to the cell's work directory |
| --- | --- |
| 0 | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `arms/a/harness/**`, `opencode.json` |
| A | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `arms/a/harness/**`, `opencode.json`, `AGENTS.md`, `.opencode/**` |
| B | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `checkout/arms/b/factory/**`, `checkout/arms/b/cmd/**`, `checkout/arms/b/REFERENCE.md`, `**/zz_generated.go`, `**/feature.json`, `opencode.json` |
| B+ | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `checkout/arms/b/factory/**`, `checkout/arms/b/cmd/**`, `checkout/arms/b/REFERENCE.md`, `**/zz_generated.go`, `**/feature.json`, `opencode.json`, `checkout/arms/b/plus/**`, `AGENTS.md`, `.opencode/**` |
| C | The B list. C does not create `opencode.json` or use edit/write tools; nonexistent matches are skipped. |

On Linux, `sandboxed` first gives the cell and shared Go caches to `AGENT_USER`, then returns protected paths to root and removes every write bit. Files remain readable, directories remain readable and searchable, and existing executable bits are preserved. Protected directory patterns include the directory itself.

Protecting only a file's contents would still let the agent unlink or replace it through a writable parent. Ancestors through the cell root are therefore owned by root with the agent's group and mode `1770`: the agent can create ordinary files and feature folders, but the sticky bit prevents replacement of root-owned protected entries. Git receives a `safe.directory` setting for this cell's work directory because its root now belongs to root.

The writable paths were traced from `run.sh`, `checkout/arms/b/features/doc.go` and `checkout/arms/b/cmd/generate/main.go`:

| Paths that stay writable | Reason |
| --- | --- |
| `arms/a/features/<feature>/` and its ordinary files, ways 0/A | The agent creates and implements its feature package. |
| `checkout/arms/b/features/<feature>/` and its ordinary files, ways B/B+/C | The agent writes contracts, tests and requests. Existing protected `feature.json` files cannot be overwritten, removed or replaced. |
| `checkout/arms/b/features/*/contracts.go` | The generator writes a stub when a feature has no implementation; the agent then edits it. |
| `checkout/arms/b/features/*/zz_generated.go` | The generator rewrites wiring for every feature manifest, including the public examples. These exact output paths are exempt from the file-mode denial; edit/write tool denials remain. |
| `checkout/arms/b/service/zz_generated.go` and its parent directory | The generator creates the service directory if needed and writes aggregate wiring. This output is also exempt from the file-mode denial. |
| The cell's `agent/`, `home/` and `tmp/`, shared GOPATH/GOCACHE, and other unprotected paths | Transcript, configuration-state, temporary build files and build-cache writes continue to work. Linux gives the agent a cell-local TMPDIR so it does not inherit a runner-private directory under `/root`. |

The generator's complete filesystem write set is: a missing feature `contracts.go`, each feature's `zz_generated.go`, the service directory, and `service/zz_generated.go`. Generated files retain agent ownership and write permission, so creation, truncation and replacement work.

The A/B+ loops normally reinstall their overlays and rewrite `opencode.json` between phases. Linux now launches a disposable script outside the arm directories: it skips the already-completed installation and supplies each remaining phase budget through `OPENCODE_CONFIG_CONTENT`. The original arm scripts and protected configuration stay unchanged. Unexpected script layouts fail before launch. The macOS branch retains its original sandbox, script execution and file modes; a comment records why it does not apply the Linux ownership changes.

Files changed or added:

- `checkout/runner/run.sh`: shared protected lists, Linux permission application, cell-local Git trust and Linux harness launch selection.
- `checkout/runner/readonly.py`: protected file/ancestor modes, exact generator-output exceptions and disposable Linux harness launchers.
- `checkout/runner/linux/check-isolation.sh`: per-way agent checks for protected reads, denied `cp`/redirect/Python writes, denied chmod/unlink/replacement, writable features, Git access and successful generator creation/rewrites.
- `checkout/runner/test_readonly_paths.py`: path-list equality for every way, ownership/mode assertions, writable-output coverage, launcher syntax and budget assertions, layout rejection, and the real generator in a disposable copy.
- `BUILD-REPORT-readonly.md`: this report.

Validation on macOS, with Go `1.27.5 darwin/arm64`:

```sh
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-readonly/.build-readonly/tmp
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-readonly/.build-readonly/gocache
bash -n checkout/runner/run.sh
bash -n checkout/runner/linux/check-isolation.sh
python3 -I -B checkout/runner/test_readonly_paths.py
python3 -I -B checkout/runner/test_ways_0_and_c.py
python3 -I -B checkout/runner/test_opencode_tools.py
git diff --check
```

All passed: both shell syntax checks, 5 new tests, 5 existing way/scorer tests, 1 existing tool-denial test, and the whitespace check. Both generated Linux launchers also pass `bash -n` inside the new tests. The generator test removes all feature wiring, service wiring and the probe's contracts, then runs the real `go generate ./features` twice successfully. Ownership changes are mocked in the macOS tests; they do not prove Linux user separation.

An additional configuration-only check with OpenCode 2.4.0, isolated XDG directories and `OPENCODE_CONFIG_CONTENT='{"agents":{"build":{"steps":17}}}'` attempted `opencode debug config --standalone --print-logs`. Its private server could not listen on port 0 in this sandbox, so the command exited 1 before reporting configuration. It did not start a model or Ollama. Inline budget serialization is covered by the launcher tests; runtime merging still needs the pod check below. Test caches and diagnostic state are under `.build-readonly/`.

Run these commands as root on the configured Linux pod, with the reviewed files present in `/root/contracts-experiment`:

```sh
cd /root/contracts-experiment
. /etc/experiment.env
export TMPDIR="$PWD/.build-readonly/tmp"
mkdir -p "$TMPDIR"
bash -n checkout/runner/run.sh
bash -n checkout/runner/linux/check-isolation.sh
python3 -I -B checkout/runner/test_readonly_paths.py
python3 -I -B checkout/runner/test_ways_0_and_c.py
python3 -I -B checkout/runner/test_opencode_tools.py
bash checkout/runner/linux/check-isolation.sh
```

`check-isolation.sh` requires the existing agent account, `/srv/cells`, shared Go caches, installed tools and the already-running Ollama service from the pod setup. It does not start that service or request inference. For every way, expect successful protected reads and feature writes and denied `cp`, shell-redirect and Python writes. B/B+/C must also create and rewrite all generator outputs as the agent.

Repeat the configuration-only check on the pod without requesting inference:

```sh
probe=$(mktemp -d "$TMPDIR/inline-config.XXXXXX")
printf '%s\n' '{"agents":{"build":{"steps":250}}}' > "$probe/opencode.json"
(
  cd "$probe"
  XDG_CONFIG_HOME="$probe/config" XDG_DATA_HOME="$probe/data" \
  XDG_STATE_HOME="$probe/state" XDG_CACHE_HOME="$probe/cache" \
  OPENCODE_DISABLE_CLAUDE_CODE=1 \
  OPENCODE_CONFIG_CONTENT='{"agents":{"build":{"steps":17}}}' \
  opencode debug config --standalone
)
rm -rf "$probe"
```

Expect the configuration sources to include the inline override with `agents.build.steps = 17` alongside the project configuration. Linux permission enforcement and this runtime configuration check remain unexecuted here.

## Second round

This section supersedes the first-round launcher description and pod instructions above. The disposable launcher, its inline phase-budget override, and both launcher tests were removed. Ways A and B+ again start their original `run-task.sh` directly through `sandboxed`, exactly as at `d44b586`. Their setup scripts and phase-budget writes are unchanged. No commits were made.

`opencode_settings --permission-paths <way>` returns the existing edit/write denial list. `opencode_settings --file-mode-paths <way>` returns that list without the workspace-root patterns `opencode.json`, `AGENTS.md`, and `.opencode/**`, for every way. A comment explains that the A/B+ loops write these paths between phases as the agent's user. The copies inside the protected harness directories remain protected.

| Way | Permission list | File-mode list |
| --- | --- | --- |
| 0 | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `arms/a/harness/**`, `opencode.json` | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `arms/a/harness/**` |
| A | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `arms/a/harness/**`, `opencode.json`, `AGENTS.md`, `.opencode/**` | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `arms/a/harness/**` |
| B | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `checkout/arms/b/factory/**`, `checkout/arms/b/cmd/**`, `checkout/arms/b/REFERENCE.md`, `**/zz_generated.go`, `**/feature.json`, `opencode.json` | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `checkout/arms/b/factory/**`, `checkout/arms/b/cmd/**`, `checkout/arms/b/REFERENCE.md`, `**/zz_generated.go`, `**/feature.json` |
| B+ | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `checkout/arms/b/factory/**`, `checkout/arms/b/cmd/**`, `checkout/arms/b/REFERENCE.md`, `**/zz_generated.go`, `**/feature.json`, `opencode.json`, `checkout/arms/b/plus/**`, `AGENTS.md`, `.opencode/**` | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `checkout/arms/b/factory/**`, `checkout/arms/b/cmd/**`, `checkout/arms/b/REFERENCE.md`, `**/zz_generated.go`, `**/feature.json`, `checkout/arms/b/plus/**` |
| C | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `checkout/arms/b/factory/**`, `checkout/arms/b/cmd/**`, `checkout/arms/b/REFERENCE.md`, `**/zz_generated.go`, `**/feature.json`, `opencode.json` | `checkout/platform/**`, `checkout/TEAM-RULES.md`, `checkout/arms/b/factory/**`, `checkout/arms/b/cmd/**`, `checkout/arms/b/REFERENCE.md`, `**/zz_generated.go`, `**/feature.json` |

C retains B's nominal permission list; it does not create `opencode.json` or use edit/write tools. The existing generator exceptions still apply after expanding the file-mode list: feature `zz_generated.go` files and `checkout/arms/b/service/zz_generated.go` remain writable. Missing `contracts.go` files and the service directory can still be created. Root ownership of protected paths, sticky ancestors, the cell-local `TMPDIR`, and Git `safe.directory` are retained.

Files changed in this round:

- `checkout/runner/run.sh`: split the two lists, use only the file-mode list for Linux ownership/modes, restore the original loop commands, and retain the macOS explanation beside its sandbox branch.
- `checkout/runner/readonly.py`: remove launcher generation and its command; preserve `protect` unchanged.
- `checkout/runner/test_readonly_paths.py`: prove the list subtraction for all five ways, retain exact permission-list expectations and mode/generator checks, and remove both launcher tests.
- `checkout/runner/linux/check-isolation.sh`: use the file-mode list and update the test-result label. The protected-path `cp`, redirect, and `python3` write-denial checks, other ownership/ancestor checks, and writable-generator checks remain. No check uses a launcher.
- `BUILD-REPORT-readonly.md`: add this section.

Validation commands, run locally on macOS:

```sh
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-readonly/.build-readonly/tmp
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-readonly/.build-readonly/gocache
export PYTHONDONTWRITEBYTECODE=1
mkdir -p "$TMPDIR" "$GOCACHE"
bash -n checkout/runner/run.sh
bash -n checkout/runner/linux/check-isolation.sh
python3 -I -B checkout/runner/test_readonly_paths.py
python3 -I -B checkout/runner/test_ways_0_and_c.py
python3 -I -B checkout/runner/test_opencode_tools.py
git diff --check
git diff --exit-code d44b586 -- arms/ checkout/arms/
git diff --exit-code d44b586 -- arms/ checkout/arms/ checkout/platform/ checkout/TEAM-RULES.md go.mod AGENTS.md opencode.json .opencode/
```

Results: both shell syntax checks passed; the read-only suite passed 3 tests, ways 0/C passed 5 tests, and tool permissions passed 1 test. The read-only suite checks the subtraction for every way and runs the real generator before protection and twice afterward in a disposable copy. The whitespace check passed. Both baseline diffs were empty, including all arm sources and loop assets. Ownership is mocked locally, so these results do not prove Linux user separation.

An additional comparison passed for the complete settings of all five ways and the entire workspace-setup/launch portion of `run.sh`, using this command after the exports above:

```sh
python3 -I -B - <<'PY'
import json
import os
import pathlib
import subprocess
import tempfile

root = pathlib.Path.cwd()
baseline = subprocess.check_output(['git', 'show', 'd44b586:checkout/runner/run.sh'], text=True)
current = (root / 'checkout/runner/run.sh').read_text()

def settings(text):
    return 'opencode_settings() {' + text.split('opencode_settings() {', 1)[1].split('\nPY\n}', 1)[0] + '\nPY\n}\n'

with tempfile.TemporaryDirectory() as temporary:
    for arm in ('0', 'a', 'b', 'bp', 'c'):
        configs = []
        for name, text in (('baseline', baseline), ('current', current)):
            path = pathlib.Path(temporary) / (arm + '-' + name + '.json')
            if arm == 'a':
                path.write_bytes((root / 'arms/a/harness/opencode.json').read_bytes())
            subprocess.run(['bash', '-c', settings(text) + 'opencode_settings "$1" "$2"', 'check', str(path), arm],
                           env={**os.environ, 'ROOT': str(root), 'STEPS': '250'}, check=True)
            configs.append(json.loads(path.read_text()))
        assert configs[0] == configs[1], arm
        print(arm + ': complete settings equal d44b586')
start = 'if [ "$ARM" = 0 ]; then\n  python3 -I'
assert current.split(start, 1)[1] == baseline.split(start, 1)[1]
print('Workspace setup and all launch commands equal d44b586')
assert not any(marker in current for marker in ('run_harness', 'OPENCODE_CONFIG_CONTENT', 'run-task-readonly'))
print('No launcher or inline phase-budget override remains in run.sh')
PY
```

Pod commands, to run as root with the reviewed files in `/root/contracts-experiment`:

```sh
cd /root/contracts-experiment
. /etc/experiment.env
export TMPDIR="$PWD/.build-readonly/tmp"
export GOCACHE="$PWD/.build-readonly/gocache"
export PYTHONDONTWRITEBYTECODE=1
mkdir -p "$TMPDIR" "$GOCACHE"
bash -n checkout/runner/run.sh
bash -n checkout/runner/linux/check-isolation.sh
python3 -I -B checkout/runner/test_readonly_paths.py
python3 -I -B checkout/runner/test_ways_0_and_c.py
python3 -I -B checkout/runner/test_opencode_tools.py
git diff --check
git diff --exit-code d44b586 -- arms/ checkout/arms/
git diff --exit-code d44b586 -- arms/ checkout/arms/ checkout/platform/ checkout/TEAM-RULES.md go.mod AGENTS.md opencode.json .opencode/
bash checkout/runner/linux/check-isolation.sh
```

The pod check requires the configured agent account, `/srv/cells`, shared Go caches, installed tools, and the existing Ollama service. It checks service availability without starting it or requesting inference. Expect all five ways to deny protected-path writes through `cp`, shell redirects, and `python3`, while allowing feature writes; B/B+/C must also create, overwrite, and replace generator outputs. Run the settings/launch comparison above on the pod too if needed. The removed launcher's inline-configuration probe is no longer applicable.

The Linux isolation check was not executed on this macOS host. No model or real Ollama was started, and the prohibited directories were not read. All work and build state stayed in the requested workspace.
