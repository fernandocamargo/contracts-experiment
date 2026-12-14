# Scoreboard: which way is winning (#1551)

*An approximate view for the author, updated after each batch. Single runs on our own four tasks. The numbers show a direction, not a result. The records hold the exact data: [pilot-2.md](pilot-2.md), [frontier-poc.md](frontier-poc.md), [step-0-1.md](step-0-1.md).*

## 13 December, after step 1

### Middle local models (gpt-oss 20B, qwen3-coder 30B; 4 tasks, 92 checks in total)

| Way | Checks passed | Full passes | Cost (time, tokens) | Rough score /10 |
|---|---:|---:|---|---:|
| **B+** | 90/92 (98 %) | 6/8 | lowest: 7 min, 1.4 M to 1.9 M | **9** |
| B | 90/92 (98 %) | 6/8 | 9 to 31 min, 2.4 M to 10.1 M | 8 |
| 0 (plain agent) | 71/92 (77 %) | 1/8 | 9 to 11 min, 2.0 M to 3.0 M | 6 |
| A | 63/92 (68 %) | 1/8 | highest: 37 to 50 min, 12 M to 14 M | 4 |
| C repaired | 62/92 (67 %) | 3/8 | 1 to 4 min a task, under 0.2 M | 5 |
| C, frozen | 26/92 (28 %) | 0/8 | low | 2 |

### Frontier models (ChatGPT, Claude; Gemini waits for credit)

Every way passed every check. B+ wins on cost: with Claude, about $2.9 and 5 min against $10.6 and 26 min for way 0 (corrected 14 December: the first estimate priced cache reads 4 times too high; [setup-comparison.py](setup-comparison.py) prints every figure of the setup comparison). With ChatGPT, 0.42 M tokens against 1.49 M. The tasks are too easy to separate the ways on quality at the frontier.

### Everyday models (GPT-6.2 Sol, Claude Sonnet 5.5; 14 December, [everyday-models.md](everyday-models.md))

Ways 0, B and B+ passed every check with both models. B+ cost 58% and 51% of way 0 ($0.48 against $0.83, $0.45 against $0.89 for the four tasks), and left 4.6 and 3.8 times fewer lines to review. The prose harness lost checks: 11/46 with GPT-6.2 Sol, which stopped twice with `CONFLICT.md`, and 45/46 with Sonnet 5.5.

### Small models (14B and below)

Nothing works yet. No candidate passes the qualification with plain tools. qwen3:14b passed 3 of 46 checks in way C repaired. Native parsing on vLLM did not help: qwen3-14b passed 0 of 46 in way 0 and 3 of 46 in B+, with 401 failed edits in four B+ runs. The main obstacle is the edit tool's exact-text match, which way H's slot tool removes.

### Confidence (the curator's estimate)

| Claim | Confidence |
|---|---:|
| B or B+ beats way 0 on quality with middle local models | about 80 % |
| B+ costs less than way 0 at the frontier | about 85 % |
| B+ is the best of B and B+ (same quality, lower cost) | about 70 % |
| Way C repaired reaches B+ | about 15 % |
| Way H (B+ with a slot-writing tool) makes a 14B model useful | about 35 % (milestone 1 of its build passed its gate on 13 December) |
| The gap stays on harder tasks written by an independent author | about 60 % |

**Forecast:** the agent way with the contracts (B+) leads, and way H builds on it. The JSON pipeline (way C) is a useful diagnostic, not the winner.
