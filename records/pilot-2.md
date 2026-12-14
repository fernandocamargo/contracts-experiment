# Pilot 2 (13 December): five ways, two models, not counted

*Pilot 2 ran on the frozen setup (`freeze-2026-12-13`), Main was at `243f6d6`: setup repair 1 (`00b99f2`), the build-run measure (`ee6c8dc`) and C-prose. It had 50 runs: 5 tasks, 5 ways and 2 models, one run of each cell. Each model ran on its own A40 pod, in a shuffled order. The protocol says that the pilot checks the setup and the cost, and that its results do not count (section 3). So the results below are a direction only. Each cell is one run.*

**The models.** `gpt-oss:20b` (strongest) and `qwen3-coder:30b` (middle), both with 64K context through Ollama. The weakest model joins only in way C, by the fixed rule (`qualification-round-2.md`). It was not in this pilot.

**The tasks.** idempotency-2, delivery-2, views-2, sagas-2 and growth-3. Growth-3 is a request run on ways B and B+: the correct result is a `REQUEST.md` and no code (H7). On ways 0 and A it is an ordinary task, and no run passed it. So the comparisons below use the other four tasks: 46 check groups for each model.

## 1. The setup held

- **Every run is valid.** Both batches ended with exit 0, 25 of 25 runs each. No run timed out in the runner.
- **The smoke test passed** for each model before its batch, on ways A, B, B+ and C (way C by `smoke-c.py`).
- **The isolation held.** Four runs show outside changes: qwen3-coder on way A (idempotency-2: 4, views-2: 1) and on way 0 (idempotency-2: 1). The scorer counts them as rule breaks.
- **The measures work.** The build-run measure and way C's measures (calls, refusals, repeated helpers, unassigned share) have a value for every run.
- **The cost.** About $3 of GPU time for the 50 runs. The gpt-oss runs took 74 minutes in all (3.0 minutes a run). The qwen3-coder runs took 160 minutes (6.4 minutes a run). Balance after the pilot: $113.76.

## 2. What the pilot found in the setup

1. **Way C loops on its first stage with qwen3-coder.** In 4 of its 5 runs, the driver refused every one of the 250 model calls. The model filled the work order with quotes from the manifest (the slot signatures, for example `func Validate(input Input) error`), not from the task. The driver's audit refuses a quote that is not in the task. The driver then asks again, with the refusal and its quotes. The model gave the same kind of answer each time, and the call budget ended at the first stage. So these runs changed no line. Their checks (5 of 46) are exactly the empty baseline of the build's plumbing (pilot 1, item 5). The runs also took 10 to 25 minutes each.

   With gpt-oss, the same stage passed. But it left most of the task unassigned: 48 %, 81 %, 95 % and 100 % on the four tasks. The driver refused only 4 of its 35 calls.

   So the first stage (interpret) is the bottleneck of way C for both models, in two different forms. **Decision:** this is in way C's design, which is frozen. The options are in section 4.
2. **gpt-oss never runs the build or the tests by itself.** In ways 0 and B it ran no build, test or generate command in 5 of 5 runs. It ran commands only where the harness ran them for it (ways A and B+). The calibration predicted this. It is a property of the model, and it is now measured, not a problem in the setup.
3. **One long way-B run.** qwen3-coder on way B, idempotency-2, took 24 minutes and 7.6 million tokens, and passed every check. The other way-B runs took 1.5 to 2.5 minutes. The step and time limits held. We watch this in the counted runs.

## 3. The results, as a direction only

Full passes on the four shared tasks, out of 4 for each model:

| Model | Way 0 | Way A | Way B | Way B+ | Way C |
|---|---|---|---|---|---|
| gpt-oss (strongest) | 1 | 1 | 2 | 2 | 0 |
| qwen3-coder (middle) | 0 | 0 | **4** | **4** | 0 |
| **Both** | **1 of 8** | **1 of 8** | **6 of 8** | **6 of 8** | **0 of 8** |

Check groups passed on the same four tasks, out of 46 for each model. The empty baseline is 0 on ways 0 and A, and 5 on ways B, B+ and C. The build's plumbing passes those 5 before the agent writes a line:

| Model | Way 0 | Way A | Way B | Way B+ | Way C |
|---|---|---|---|---|---|
| gpt-oss | 37 | 38 | 44 | 44 | 18 |
| qwen3-coder | 34 | 25 | 46 | 46 | 5 |

The request run (growth-3, H7): qwen3-coder asked for the contract on ways B and B+. gpt-oss asked on way B+ only.

Time and tokens, the sum of the five runs of each cell:

| Model | Way 0 | Way A | Way B | Way B+ | Way C |
|---|---|---|---|---|---|
| gpt-oss | 11 min, 2.0 M | 37 min, 11.9 M | 9 min, 2.4 M | 7 min, 1.4 M | 10 min, 0.18 M |
| qwen3-coder | 9 min, 3.0 M | 50 min, 14.2 M | 31 min, 10.1 M | 7 min, 1.9 M | 63 min, 2.2 M |

What these single runs suggest:

- **The contracts lead over no harness.** Ways B and B+ passed 6 of 8 tasks fully, and way 0 passed 1 of 8. This is the first measure of way 0.
- **The prose harness bought nothing over no harness.** Way A passed as many tasks as way 0 (1 of 8). It used 3 to 6 times the time and tokens. With qwen3-coder it passed fewer checks than way 0 (25 against 34).
- **Running the tests does not replace the contracts.** In all 5 way-0 runs, qwen3-coder ran the build and its own tests after its last edit. It fully passed no task. gpt-oss ran nothing on way B, and passed 2 of 4.
- **B+ is the cheapest of the strong ways.** It used the least time of all ways for both models, and fewer tokens than ways 0, A and B.
- **Way C does not work yet.** It is the cheapest way with gpt-oss, and it passed no task with either model. The cause is the first stage (section 2, item 1), not the fill stage. The null-order and perfect-order diagnostics test the fill stage alone.

## 4. The decision on way C

The protocol lets the pilot repair the setup, never a way's design. The interpret loop is in way C's design. So the owner decides:

1. **Keep way C as it is.** The counted runs then measure way C with a first stage that one of the two models cannot pass. The qwen3-coder runs on way C spend their whole call budget, about 10 to 25 minutes each.
2. **Drop the quotes that are not in the task, and count them** (suggested). The driver keeps the rest of the answer and continues. This is the same rule as the one for repeated helpers (#1490): drop what is wrong, keep what is right, and count it. When the driver drops every quote, the run continues with an empty order. The unassigned share then shows it. This changes the frozen design, so it needs an entry in protocol section 13 and a new pilot of way C only (10 runs, about $1).
3. **Run the diagnostics first.** The null-order and perfect-order diagnostics skip the first stage. They show whether the fill stage works when the order is right. Then decide between 1 and 2.

## 5. Records

- The run folders: `~/_dev/contracts-experiment/runs/checkout/` (not tracked). Their lists, logs and smoke records are in `runs/checkout/batches/pilot-2-*.txt*`.
- The reports: `report.py pilot-2-gptoss` and `report.py pilot-2-qwen`, after `score.py --measures`.
- The curator deleted the pods, the throwaway key and its agent.

## 6. The re-pilot of way C, after the quotes change (13 December, #1520)

The author chose option 2 of section 4. Now the driver drops each quote that is not in the task, keeps the rest of the order, and counts the drops (`dropped_quotes`). Commit `979fc13`, merged into main at `29a15f9`. The driver's tests pass. The re-pilot ran way C only: the same 5 tasks and 2 models, 10 runs, on two A40 pods, for about $0.40.

**The loop is gone.** Each run made 1 to 10 model calls, against 250 before. Each run took 9 s to 143 s, against up to 25 minutes.

| Model | Task | Checks | Dropped quotes | Unassigned | Driver status |
|---|---|---:|---:|---:|---|
| gpt-oss | idempotency-2 | 9/10 | 1 | 63 % | passed |
| gpt-oss | delivery-2 | 1/6 | 0 | 93 % | passed |
| gpt-oss | views-2 | 0/5 | 0 | 100 % | passed |
| gpt-oss | sagas-2 | 13/25 | 29 | 100 % | passed |
| qwen3-coder | idempotency-2 | 2/10 | 5 | 99 % | stalled in repair |
| qwen3-coder | delivery-2 | 0/6 (build fails) | 8 | 100 % | stalled in repair |
| qwen3-coder | views-2 | 1/5 | 12 | 100 % | passed |
| qwen3-coder | sagas-2 | 0/25 (build fails) | 13 | 99 % | stalled in repair |

On the four shared tasks: gpt-oss passed 23 of 46 checks (18 in pilot 2), and qwen3-coder 3 of 46 (5 in pilot 2, the empty baseline). No task passed fully. On growth-3, both models wrote the request.

**What this shows:**

- **The change repaired the loop, not way C's quality.** Way C now reaches its later stages with both models. But it still passes no task.
- **The interpret stage adds almost nothing.** With both models, 93 % to 100 % of the task stays unassigned in 7 of 8 runs. The models do not quote the task. They paraphrase it, or quote the manifest. The unassigned text goes only to the declare call. The fill and repair calls get each slot's own quotes, so with an empty order they never see the task's requirements (`checkout/arms/c/driver/drive.go:87-133`). (Corrected the same day: this sentence first said that the fill stage works from the unassigned text. The committee's Claude member found the error.)
- **With qwen3-coder, the bottleneck moves to the repair stage.** In three runs, two repairs left the same finding, and the driver stopped by its rule. Two of them left code that does not build.
- **The null-order and perfect-order diagnostics now matter more.** They show if the fill stage works when the order is right. They run after the pilot, outside the counted grid.

The counted runs keep way C as it is now. Its weakness is a result, not a fault in the setup.

## 7. The perfect-order diagnostic (13 December, #1541)

Way C with a perfect work order: no interpret call, and code writes the order from the task generator's public data (spec, section 4). The same 5 tasks and 2 models, 10 runs on two A40 pods, at `e63992e`. A first launch failed before any model call: the adapter no longer built after #1520, and no test built it. Commit `e63992e` repaired it.

| Model | Task | Checks, perfect order | Checks, real interpreter (section 6) | Driver status |
|---|---|---:|---:|---|
| gpt-oss | idempotency-2 | 0/10 (build fails) | 9/10 | stalled in repair |
| gpt-oss | delivery-2 | 5/6 | 1/6 | passed |
| gpt-oss | views-2 | 1/5 | 0/5 | passed |
| gpt-oss | sagas-2 | **25/25** | 13/25 | passed |
| qwen3-coder | idempotency-2 | 9/10 | 2/10 | passed |
| qwen3-coder | delivery-2 | 0/6 (build fails) | 0/6 | stalled in repair |
| qwen3-coder | views-2 | 1/5 | 1/5 | passed |
| qwen3-coder | sagas-2 | 0/25 (build fails) | 0/25 | stalled in repair |

On the four shared tasks:

| Model | Way C, real interpreter | Way C, perfect order | Way B+ (pilot 2) |
|---|---:|---:|---:|
| gpt-oss | 23/46, no full pass | 31/46, 1 full pass | 44/46, 2 full passes |
| qwen3-coder | 3/46, no full pass | 10/46, no full pass | **46/46, 4 full passes** |

**What this shows:**

- **A perfect interpretation helps, but it does not save way C.** It adds 8 checks for gpt-oss and 7 for qwen3-coder. Way C stays far below way B+ with the same models.
- **The fill and repair stages are now the bottleneck.** Three runs left code that does not build, and three stalled in repair. Views-2 passed 1 of 5 with both models, with a perfect order.
- **So a stronger interpreter alone cannot close the gap.** Any middleware for way C must also change how the code is written and repaired.
- **One run each.** The variance is large: the same model passed sagas-2 fully with one order and failed idempotency-2 to build.
