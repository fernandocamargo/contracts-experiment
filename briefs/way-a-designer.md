# Brief: design way A, the strongest harness

You are the designer of way A in a public experiment. You design. You do not run the experiment.

## The experiment

The experiment compares two environments for a coding agent. The task is the same in both: add one new HTTP endpoint to a small Go service.

- **Way A (yours):** the agent writes the full endpoint. The team rules live in instructions and in tools around the agent.
- **Way B (not yours):** a build step writes the endpoint's plumbing. The agent writes three small functions only.

Three open models run in both environments: `qwen3-coder:30b` (local, Ollama), `deepseek-v4.1-flash-free` (OpenCode free tier) and `qwen2.5-coder:1.5b` (local, Ollama). The agent tool is OpenCode in every run.

The protocol is in `PROTOCOL.md`. Read it first.

## Your goal

Design the strongest harness that you can make for way A, with tools that exist today. Make it as strong as possible. The experiment is fair only if way A is strong.

## What you get

- The service: `platform/`, `arms/a/` (8 example endpoints and the route table) and `go.mod`.
- The team rules, in section 4 of the protocol.
- One example task, as the agent reads it: run `go run ./cmd/tasks 0`.

You do not get the hidden tests or the other tasks.

## What you can use

You can use any of these, and any other tool that exists today and is free:

- instruction files (`AGENTS.md`, and OpenCode's own configuration and rules).
- examples, and retrieval over the code.
- OpenCode commands, agents and plugins.
- hooks that run after an edit: `go build`, `go vet`, `gofmt`, a linter (for example `golangci-lint` with custom rules), and tests that you write.
- a plan, act and review loop.
- a scaffold script or a template.

## The limits

1. The agent writes the endpoint. Your harness must not write the endpoint's code for the agent. You can give the agent a template or a scaffold to fill in. Tell us clearly where your harness writes code.
2. Your harness must work with all three models. One of them is very small.
3. No paid service. No account. No internet during a run, except the model's API.
4. One run has a limit of 20 minutes or 30 model turns.
5. You cannot see the hidden tests. Do not try to get them.

## What you give us

Write your design into `arms/a/harness/`:

1. `DESIGN.md`: what each part does, and why. Keep it short.
2. Every file of the harness: instructions, configuration, hooks, scripts and their tests.
3. `run.md`: the exact steps to start one run, from a fresh copy of the repository and one task text.

We freeze your design before the pilot. After that, we change only broken scripts, and we log each change. We publish your design and your name as its designer, with the results, win or lose.
