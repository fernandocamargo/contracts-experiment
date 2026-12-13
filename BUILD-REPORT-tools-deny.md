# Tool denial verification (#1493)

Completed on branch `tools-deny`, using OpenCode v2.4.0. No commit was made.

`opencode_settings` now adds these global permissions to every configuration it writes for ways `0`, `a`, `b` and `bp`:

```json
{
  "execute": "deny",
  "webfetch": "deny",
  "websearch": "deny",
  "subagent": "deny"
}
```

In this version, each permission removes the corresponding tool from the available tool list. A forced call to an omitted tool returns a tool-state error:

```text
No tool named "<tool>" is currently available. Please use a tool from the available tool list.
```

The mock forced calls even when the requested tool was absent from the advertised list. Thus the proof covers rejection of calls, as well as removal from the list. Setting each entry in `tools` to `false` independently produced the same result. Permission entries alone were sufficient, so the runner does not add a redundant `tools` block. The existing experimental code-mode switches alone did not disable `execute`: the control completed its JavaScript fetch with those switches already false.

Changed files:

- `checkout/runner/run.sh`: one shared permission update, after the way-specific permission construction. The existing way A call updates its workspace copy at run time. Way C does not call this function.
- `checkout/runner/test_opencode_tools.py`: invokes the actual shell function, extracted without executing the runner's task setup, for each of the four ways. It checks all four denial entries in each written JSON file and uses a copy of way A's existing configuration for that case.
- `checkout/runner/linux/check-isolation.sh`: runs that configuration test without a model and propagates failure through the existing `FAIL` result.
- `BUILD-REPORT-tools-deny.md`: this report.

No file in `arms/a/` changed. Parsed before/after configurations were compared for each way: the only differences were the four permission entries. Providers, shell guards, edit/write guards, steps and all other settings were preserved.

The scratch directory is `/private/tmp/claude-502/s/198340477288/scratchpad/opencode-tools`. The supplied mock directory was copied there first. Its copied `server.py` and `run.sh` remain byte-for-byte identical to the originals; the original hardcoded shell driver was not executed. The added `probe-tools.py` reads the copied server and substitutes the requested tool and arguments in memory. It also records proof GETs and answers child requests with plain text. Each resulting server source is retained as `mock-in-memory.py` beside its logs.

Every case used its own HOME and XDG config/data/state/cache folders under scratch, and `TMPDIR` was the requested scratch `tmp` folder. OpenCode and its children ran inside a macOS network sandbox that denies networking except loopback. Every configured transport and proof URL used `127.0.0.1`. The sandbox also denied access to the repository and personal configuration directories during the mock calls. No real model or Ollama was started, and no credentials were read.

The calls were:

| Tool | Requested action | Control observation |
| --- | --- | --- |
| `execute` | JavaScript `fetch` of the mock's `/execute-proof` URL | Completed; matching GET recorded |
| `webfetch` | Fetch the mock's `/webfetch-proof` URL as text | Completed; matching GET recorded |
| `websearch` | Search for `permission-probe` | Tool advertised and handler returned `Web search cancelled`; no search integration was configured |
| `subagent` | Start `general` with the explicit `mock/m` transport | Completed; child session and its request to the mock recorded |

Results for every configuration/tool combination:

| Configuration | `execute` | `webfetch` | `websearch` | `subagent` |
| --- | --- | --- | --- | --- |
| Minimal control, no denial | Completed GET | Completed GET | Handler cancelled | Mock child started |
| Minimal, permission entries only | Denied | Denied | Denied | Denied |
| Minimal, tools entries only | Denied | Denied | Denied | Denied |
| Way `0`, saved before change | Completed GET | Completed GET | Handler cancelled | Mock child started |
| Way `a`, saved before change | Completed GET | Completed GET | Handler cancelled | Mock child started |
| Way `b`, saved before change | Completed GET | Completed GET | Handler cancelled | Mock child started |
| Way `bp`, saved before change | Completed GET | Completed GET | Handler cancelled | Mock child started |
| Way `0`, generated after change | Denied | Denied | Denied | Denied |
| Way `a`, generated after change | Denied | Denied | Denied | Denied |
| Way `b`, generated after change | Denied | Denied | Denied | Denied |
| Way `bp`, generated after change | Denied | Denied | Denied | Denied |

“Denied” means the tool was absent from every request's available-tool list, the forced call received the exact unavailable-tool error above, and there were no proof GETs or child requests. Each denied run exited 0 after reporting the tool error and receiving the mock's final `done` response. The websearch controls exited 1 with the cancellation error; the other controls exited 0.

For generated and saved way configurations, only the provider block was replaced with the loopback mock transport for execution. The original generated configuration is retained separately as `generated-opencode.json`. All permission, agent and experimental settings remained intact. The saved pre-change configurations are in `settings-before/{0,a,b,bp}.json`.

Validation commands, run from the worktree unless an absolute path is shown:

```sh
export TMPDIR=/private/tmp/claude-502/s/198340477288/scratchpad/opencode-tools/tmp
SCRATCH=/private/tmp/claude-502/s/198340477288/scratchpad/opencode-tools
python3 -I checkout/runner/test_opencode_tools.py -v
python3 -I checkout/runner/test_ways_0_and_c.py -v
bash -n checkout/runner/run.sh
bash -n checkout/runner/linux/check-isolation.sh
git diff --check
python3 -I "$SCRATCH/probe-tools.py" control permission tools
python3 -I "$SCRATCH/probe-tools.py" way-0 way-a way-b way-bp --port 18960
python3 -I "$SCRATCH/probe-tools.py" before-0 before-a before-b before-bp --port 18980
python3 -I "$SCRATCH/verify-tools.py"
python3 -I "$SCRATCH/check-config-hook.py"
```

The new test passed, covering 16 denial assertions across the four ways. Before the runner change, it failed on all 16 missing permission entries. All five existing tests in `test_ways_0_and_c.py` passed. Both shell syntax checks and the whitespace check passed. The mock verifier passed all 44 runs: 24 denied calls and 20 controls. It also checked the before/after configuration equality and unchanged copied mock scripts. The isolated Linux hook check passed with the real test and correctly returned failure with a deliberately failing interpreter stub.

Evidence is in `probes/<configuration>/<tool>/`: `transcript.jsonl`, `requests.jsonl`, `requests.jsonl.tools.json`, `summary.json`, `work/opencode.json`, `err.txt`, `server.err`, and proof GET logs where applicable. Configuration names match the probe command arguments above. Aggregate verification is in `verification.txt`; hook verification is in `isolation-config-check.txt`. Probe commands create fresh case directories and intentionally refuse to overwrite existing evidence.

Limits and gaps:

- Websearch controls demonstrated entry into the search handler, not a successful external search. No search integration was configured. Denial was still demonstrated before the handler through the unavailable-tool error.
- The full rented-Linux isolation script was not run on this Mac. Its added configuration check was exercised independently on both success and failure paths; the complete script passed `bash -n`.
- The proof covers OpenCode 2.4.0 with the runner's `--auto --standalone --archived --format json` flags and generated configurations. Complete way A/B+ phase loops and real-model runs were not started.
- An initial setup attempt inherited the wrong `PWD`, reported `Model unavailable: mock/m`, and made no mock request. It is retained under `probes-failed-pwd` and excluded from the 44 verified runs. Final probes explicitly set both their working directory and `PWD`.
