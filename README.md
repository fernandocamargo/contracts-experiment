# contracts-experiment

A pilot experiment with one question: does a framework's contracts let cheaper models write correct features?

The service is a checkout backend in Go. A Go framework (`checkout/arms/b`) writes the plumbing of each feature: HTTP, transactions, locks, idempotency, retries, the circuit breaker, queues, sagas, logs and traces. The developer, or the model, writes only small functions with fixed signatures, one decision each. The experiment compares that setup with a plain coding agent and with a prose harness, on tasks with hidden tests.

These are pilot results: one run in each cell, on tasks that we wrote. They show a direction, not a result.

## What is here

| Path | What it holds |
|---|---|
| `checkout/platform` | The platform that every setup gets: a store with transactions, a queue, clients for five services, and test doubles that fail on cue. |
| `checkout/TEAM-RULES.md` | The 28 team rules that every setup gets. |
| `checkout/tasks`, `checkout/hidden` | The task generator (60 tasks) and the hidden tests. |
| `checkout/arms/b` | The Go framework: its runtime, its build, its reference and nine examples. `plus/` is the harness of setup B+. |
| `arms/a` | The prose harness of setup A, designed by another vendor's model as its advocate. |
| `checkout/arms/c` | Setup C, where a driver writes the code from one JSON answer per job. |
| `checkout/runner` | The runner that builds each workspace, runs the agent in a sandbox and scores the run. |
| `results/` | The records of every run behind the published numbers. The agents' workspace copies are left out. Each run's `diff.patch` holds its changes. |
| `records/` | The current protocol, the analysis of each batch, and a script that prints every table from `results/`. |
| `PROTOCOL.md` | An earlier draft of the protocol. The current one is `records/protocol.md`. |

Setup H, which writes a whole function at once instead of editing text, is being built on its own branch. It is not here yet.

## Reproduce the tables

```bash
python3 -I records/setup-comparison.py
```

## Checks

```bash
./lint.sh
go vet ./checkout/arms/b/...
go test -race -count=1 ./checkout/arms/b/... ./selfcheck/...
```
