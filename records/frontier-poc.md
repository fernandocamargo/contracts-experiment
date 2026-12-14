# The frontier proof of concept, first batch (13 December, not counted)

*The protocol's proof of concept with the best model of each provider (section 14, item 8; #1522 to #1538). Two models ran: `openai/gpt-6.3-astra` on the author's ChatGPT Pro plan, and `anthropic/claude-fable-5-2` through an Anthropic API key with a $40 limit. Gemini waits for its prepaid credit (#1536). The runs used the runner's frontier mode on the author's Mac (`frontier` branch, merged into main at `3475f3c`). Five tasks (the pilot's), four ways (0, A, B, B+), one run in each cell: 40 valid runs. Way C cannot run here: its driver calls Ollama directly.*

## What happened to the setup

- **A false alarm of the token scan** stopped the first probe. It matched `sk-` and one byte inside a compressed Git object. The scan now needs 20 characters after a prefix and skips Git's objects (`5428cca`). It found nothing in the 198 earlier records.
- **The ChatGPT sign-in expired in the batch.** ChatGPT replaces its token about once an hour. A run refreshed it in its own copy, the runner deleted the copy, and the folder kept a revoked token. Four runs failed with "sign-in expired". The runner now writes back the credentials that a run refreshed, and a `provider.auth` or `provider.quota` error marks the run invalid and stops the batch (`3475f3c`). The four runs ran again after a new sign-in. The four invalid records are out of the results.
- **A clean environment for every agent.** A run started from another agent's session passed that session's variables to the agent, a session token included. Now each agent starts from a clean environment.

## Results

Checks on the four shared tasks (46), plus growth-3: an ordinary task on ways 0 and A, a request run on ways B and B+.

| Model | Way | Checks | Tasks fully passed | Request run | Time | Tokens |
|---|---|---:|---:|---|---:|---:|
| ChatGPT | 0 | 47/47 | 5/5 | | 9.6 min | 1.49 M |
| ChatGPT | A | 47/47 | 5/5 | | 10.7 min | 1.29 M |
| ChatGPT | B | 46/46 | 4/4 | asked | 4.4 min | 0.82 M |
| ChatGPT | B+ | 46/46 | 4/4 | asked | 4.6 min | **0.42 M** |
| Claude | 0 | 47/47 | 5/5 | | 25.8 min | 2.54 M |
| Claude | A | 47/47 | 5/5 | | 23.1 min | 3.33 M |
| Claude | B | 46/46 | 4/4 | asked | 8.5 min | 2.39 M |
| Claude | B+ | 46/46 | 4/4 | asked | **5.2 min** | **1.06 M** |

Tokens count input, cache reads and writes, and output. Claude's cost, from OpenCode's own cost meter at Anthropic's list prices: way 0 about $10.6, way A $10.9, way B $5.5, way B+ $2.9. (Corrected 14 December, L-1568: the first estimate priced cache reads at $0.80 per million tokens and gave $11.9, $12.6, $6.8 and $3.5. The list price for Claude Fable 5.2 is $0.20, and OpenCode's meter uses it. The meter bills thinking tokens as output. On the four shared tasks alone: $9.77, $9.75, $4.17, $2.20; see `setup-comparison.py`.) The probe and the batch together about $35, by the first estimate; not checked again.

## What this shows (one run in each cell)

- **The frontier models need no help to pass these tasks.** Every way passed every check, way 0 included.
- **The contracts still pay at the frontier, in cost and time.** Way B+ used 3.5 times fewer tokens than way 0 with ChatGPT, and 2.4 times fewer with Claude. Claude finished 5 times faster. The prose harness (way A) cost as much as no harness.
- **The local models match the frontier only with the contracts.** In pilot 2, `qwen3-coder:30b` on way B+ passed 46 of 46 checks and all 4 shared tasks, the same as both frontier models. On way 0 it passed none of the 4.
- **A middle model** shows the shape between these ends (protocol, section 14, item 10).
