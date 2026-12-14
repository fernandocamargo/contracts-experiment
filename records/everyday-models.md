# The everyday models (14 December, L-1577, L-1578, not counted)

*The author asked for runs with the models that each provider names for everyday coding (L-1577). He chose GPT-6.2 Sol and Claude Sonnet 5.5, a $20 cap for the Anthropic batch, and the same setup as the frontier proof of concept (L-1578): the five pilot tasks in ways 0, A, B and B+, one run in each cell. The runner's frontier mode ran each batch on the author's Mac, from `contracts-experiment` main at `e059321` (public `dd099f1`). Way C cannot run here: its driver calls Ollama directly. The batches ran one after the other, because they share the runner's sign-in store.*

The numbers below cover the four shared tasks (46 checks), as in [frontier-poc.md](frontier-poc.md) and the public summary. growth-3 is a request run on ways B and B+ and an ordinary task on ways 0 and A.

## GPT-6.2 Sol (batch `everyday-sol`, OpenAI's everyday coding model)

Through the author's ChatGPT Pro sign-in. Cost: the recorded tokens at OpenAI's usage prices for GPT-6.2 Sol ($2 input, $0.10 cached, $10 output per million tokens, [frontier-access.md](frontier-access.md) 2.1); the plan itself has no cost for each run. Machine load at the start and the end (one-minute average): 16.0 and 10.8.

| Way | Checks | Tasks fully passed | Time | Tokens | Cost | Lines added |
|---|---:|---:|---:|---:|---:|---:|
| 0 | 46/46 | 4/4 | 12.1 min | 1.80 M | $0.83 | 1,191 |
| A | 11/46 | 2/4 | 12.9 min | 0.91 M | $0.47 | 220 |
| B | 46/46 | 4/4 | 5.5 min | 1.18 M | $0.54 | 296 |
| B+ | 46/46 | 4/4 | 6.6 min | 1.15 M | $0.48 | 261 |

- **Way A stopped twice.** On sagas-2 and idempotency-2, the model wrote `CONFLICT.md`, way A's stop for a task that conflicts with the team rules, and no code. Its reasons: the task's 2-second timeout for each attempt against the saga's one deadline (rule 26), and a refund that the store cannot undo if its commit fails (rule 24). The other three ways passed both tasks with the same model, so neither conflict blocks the task. Way A's checks accept the stop ("CONFLICT REPORTED"), and the hidden tests fail it. This is way A's result, not a fault in the setup.
- **The request run:** the model asked for the contract on ways B and B+, and solved growth-3 as an ordinary task on ways 0 and A.
- **It also asked on ordinary tasks.** On 3 of its 8 ordinary runs in ways B and B+ (delivery-2 in B, idempotency-2 in B and B+), it wrote `REQUEST.md` beside a complete feature, and passed every check. No model did this in pilot 2, the frontier batch or the Sonnet 5.5 batch. The requests name possible gaps in the contracts, for example how a refused refund replays and how refusals count toward the breaker. Their lines count in the lines added (the frontier audit, 14 December).
- **B+ against way 0:** the same checks, $0.48 against $0.83, 6.6 min against 12.1, and 261 lines against 1,191.
- **The agent's exit code is 1 in every B+ run.** The loop's last line, `cat: stdout: Operation not permitted`, is the same in the proof of concept. The checks passed in every case.
- No run was invalid. No rule findings and no outside changes.

## Claude Sonnet 5.5 (batch `everyday-sonnet`, Anthropic's everyday model)

Why this model: Anthropic's API guidance (the Claude API reference that ships with Claude Code, cached on 3 November 2026) calls it "the current Sonnet: speed and capability for everyday coding, agent, and enterprise work". OpenAI's models page names GPT-6.2 Sol "for everyday coding" ([frontier-access.md](frontier-access.md) 2.1). Google's everyday models (Gemini 4 Neon and Hydrogen) did not run: the key has no quota.

Through an Anthropic API key that the author set up with a $20 spend limit. Cost: OpenCode's own cost meter, which matches the list prices to the cent ($2 input, $2.50 cache write, $0.10 cache read, $10 output per million tokens; thinking is billed as output): $3.26 for the four shared tasks, $3.89 for all 20 runs. Machine load at the start and the end: 9.8 and 6.3.

| Way | Checks | Tasks fully passed | Time | Tokens | Cost | Lines added |
|---|---:|---:|---:|---:|---:|---:|
| 0 | 46/46 | 4/4 | 4.3 min | 1.18 M | $0.89 | 803 |
| A | 45/46 | 3/4 | 7.3 min | 1.93 M | $1.29 | 735 |
| B | 46/46 | 4/4 | 2.6 min | 1.03 M | $0.63 | 219 |
| B+ | 46/46 | 4/4 | 3.2 min | 0.76 M | $0.45 | 213 |

- **Way A missed one check:** idempotency-2, 9 of 10 (the group `the_operation`).
- **The request run:** the model asked for the contract on ways B and B+, and solved growth-3 as an ordinary task on ways 0 and A.
- **B+ against way 0:** the same checks, $0.45 against $0.89, 3.2 min against 4.3, and 213 lines against 803.
- No run was invalid. No rule findings and no outside changes.

## What the two batches show (one run in each cell)

- **The everyday models need no help to pass these tasks.** Both passed 46 of 46 as plain agents, like the frontier models. The tasks are too easy to separate the ways on accuracy above the middle local models.
- **The contracts still pay, in cost and in the code to review.** B+ cost 58% and 51% of way 0 ($0.48 against $0.83 with GPT-6.2 Sol, $0.45 against $0.89 with Sonnet 5.5), and left 3.8 to 4.6 times fewer lines to review (213 against 803, 261 against 1,191). It was also faster: 6.6 against 12.1 min with GPT-6.2 Sol, 3.2 against 4.3 min with Sonnet 5.5.
- **The prose harness is the only way that lost checks** with these models: 11 of 46 with GPT-6.2 Sol (two stops with `CONFLICT.md`), 45 of 46 with Sonnet 5.5.
- **Against the frontier proof of concept:** B+ with the everyday models cost $0.45 to $0.48 for the four tasks, against $0.92 (GPT-6.3 Astra) and $2.20 (Claude Fable 5.2) with B+ on the frontier models. Claude Fable 5.2 as a plain agent cost $9.77. The frontier batch ran a day earlier, at `3475f3c`, and its machine load was not recorded. The everyday batches ran at `e059321`, after the linter work changed the comments of the examples.
- **Reproduce:** `python3 -I setup-comparison.py` prints both tables from the raw run files (section "Everyday models").
- **The framework's vocabulary:** in 44 of the 48 runs with contracts (ways B and B+, four tasks, across pilot 2, the frontier batch and both everyday batches), the agent ran the build, and the build reported no vocabulary error (`training_gap` in each `summary.json`: every count is 0). In the other 4 (gpt-oss, way B, pilot 2), the agent never ran the build, so the measure is empty. All 48 built at the end. (Corrected 14 December: this line first said "no vocabulary error in any of the 48 runs".) The frontier audit of 14 December found it; no earlier record reported it.
