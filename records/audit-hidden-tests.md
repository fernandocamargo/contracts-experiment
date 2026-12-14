# Audit: where can the hidden tests reward a reading that suits way B?

**Type:** codebase · **Date:** 2026-12-11 · **Confidence:** medium-high (the classes); medium (the exact counts, which depend on how finely a "detail" is cut)

Repository audited: `/Users/fernando.camargo/_dev/contracts-experiment` at commit `7642ba3`. All paths below are relative to that root. Task text lines point to the Go source that renders the text (`checkout/tasks/*.go`). The rendered texts were also printed with `go run ./checkout/cmd/tasks text <id>` and the numbers with `go run ./checkout/cmd/tasks json <id>` (params only). Nothing in `checkout/arms/b/` or `checkout/hidden/reference/` was read.

## Answer

The hidden tests check **314 details** (15 families plus the shared checks):

| Class | Count | Meaning |
|---|---:|---|
| R | 116 | The team rules state it |
| T-agree | 95 | Only the task text states it; way A's kit gives the same answer by default |
| **T-differ** | **25** | Only the task text states it; way A's kit gives a different answer by default (15 from kit code, 10 from a guide or an example) |
| T-none | 67 | Only the task text states it; the kit has no default |
| **N** | **11** | No text states it (9 of them: the kit's default agrees with the test; 2 of them: the kit's default differs) |

44 of the 60 tasks have at least one firm T-differ detail. One N detail is against the rules' direction: `growth-4` tests that a failed `Inventory.Release` is **not** retried in the same run, but rules 12 and 13 ask for retries.

## Findings

### How a detail was counted

- One detail is one fact that a test asserts: a status for one situation, a field, a header, a count, an order, a number. A fact that two subtests assert is one detail.
- The checks in `checkout/hidden/kit.go` (`safe`, `oneLogLine`) and the shared dead-letter check (`deadLetters`, `checkout/hidden/queues.go:33-48`) are counted once, in "Shared", not again in each family.
- A detail that changes between variants is one row. The row names the variants.
- "Kit default" means what way A gets when it uses a helper as `KIT-API.md` shows it, or copies the pattern of an example, without a change. The column "Basis" says which: **code** (a kit package) or **guide** (`KIT-API.md`, `AGENTS.md`, an example, or a skill in `arms/a/harness/.opencode/skills/`). The skills are not in the brief's file list; they are cited only to show the same pattern.
- R includes details where a rule states the behaviour and the task gives only the number. The number itself is counted as a separate T detail when the test depends on it (for example the breaker's threshold).

### Counts by family

| Family | R | T-agree | T-differ | T-none | N | Total |
|---|---:|---:|---:|---:|---:|---:|
| Shared (`kit.go`, `deadLetters`) | 6 | 1 | 0 | 0 | 2 | 9 |
| idempotency | 19 | 9 | 5 | 9 | 2 | 44 |
| optimistic | 7 | 9 | 2 | 4 | 0 | 22 |
| pessimistic | 5 | 7 | 0 | 4 | 0 | 16 |
| delivery | 3 | 6 | 2 | 2 | 0 | 13 |
| dead-letters | 2 | 8 | 1 | 2 | 0 | 13 |
| views | 6 | 4 | 3 | 1 | 2 | 16 |
| limits | 7 | 4 | 1 | 2 | 0 | 14 |
| backpressure | 4 | 8 | 0 | 2 | 1 | 15 |
| degradation | 5 | 4 | 2 | 1 | 0 | 12 |
| breaker | 10 | 6 | 1 | 7 | 0 | 24 |
| atomicity | 8 | 6 | 2 | 6 | 1 | 23 |
| authorization | 4 | 2 | 1 | 5 | 0 | 12 |
| tracing | 9 | 3 | 1 | 4 | 0 | 17 |
| sagas | 14 | 13 | 2 | 2 | 2 | 33 |
| growth | 7 | 5 | 2 | 16 | 1 | 31 |
| **Total** | **116** | **95** | **25** | **67** | **11** | **314** |

### Class N: no text states it (11)

| # | Detail | Family | Test | Text that states it | Kit's answer |
|---|---|---|---|---|---|
| N1 | Every error answer is JSON `{"error": "<non-empty string>"}` | shared (all families) | `checkout/hidden/kit.go:162-165` | none. The platform has a helper that writes this shape (`checkout/platform/platform.go:292-295`), but no rule or task asks for it | Agrees: every kit error path writes `error` (`arms/a/harness/kit/httpkit/httpkit.go:76,97,147-178`) |
| N2 | The log line holds the tenant under the field name `tenant` | shared (all with `oneLogLine`) | `checkout/hidden/kit.go:188` | none. Rule 4 says logs carry the tenant (`checkout/TEAM-RULES.md:12`), not the field name | Agrees: `httpkit.go:201-204`, `kit/consumer/consumer.go:243-246`, `arms/a/harness/AGENTS.md:34` |
| N3 | A body that is not JSON gets 400 | idempotency | `checkout/hidden/money.go:77,81` | none | Agrees: `httpkit.go:115-116` (FieldError), mapped to 400 at `httpkit.go:147-152` |
| N4 | A failed write in the store gets a status of 500 or more | idempotency | `checkout/hidden/money.go:229-235` | none (rule 20 covers only the body) | Agrees: unknown error gives 500 (`httpkit.go:176-178`) |
| N5 | A view event whose body is not JSON goes to the dead letters at once, and is acknowledged | views | `checkout/hidden/views.go:111-118` | none. The views text names only "no key" and "sequence below 1" (`checkout/tasks/views.go:72-73`) and does not include the shared consumer paragraph. Rule 18 says "after a fixed number of attempts" (`TEAM-RULES.md:41`) | Agrees: the example treats a decode error as poison (`examples/webhook/webhook.go:52-53`), and `ProcessOnce` dead-letters poison at once (`consumer.go:142-151`) |
| N6 | The reason of a view's dead letter holds no internal text | views | `checkout/hidden/queues.go:40-42` via `views.go:118` | none for views (the other consumer texts state it at `checkout/tasks/queues.go:23`) | Agrees: fixed reasons (`consumer.go:104,145-148`) |
| N7 | A body that is not JSON gets 400 | backpressure | `checkout/hidden/load.go:157,160` | none | Agrees: `httpkit.go:115-116` |
| N8 | A failed write to the journal or to the rows gets a status of 500 or more | atomicity | `checkout/hidden/rules.go:105-113` | none | Agrees: `httpkit.go:176-178` |
| N9 | A failed final write of a saga gets a status of 500 or more | sagas | `checkout/hidden/sagas.go:402-409` | none | Agrees: the runner returns the store error (`kit/saga/saga.go:749-751`), mapped to 500 |
| N10 | A failed final write undoes every finished step | sagas | `checkout/hidden/sagas.go:410` | none. The text undoes on a failed *step* (`checkout/tasks/sagas.go:147-151`); rule 24 says "when a later step fails" (`TEAM-RULES.md:53`); the final write is not a step | Agrees: `saga.go:749-751` calls `failAndCompensate` |
| N11 | One `ErrUnavailable` from `Inventory.Release` leaves that order uncancelled in this run: no retry inside the run | growth (variant 4 only) | `checkout/hidden/growth.go:245-257` | none. The text says "When the release fails, leave the order as it is: the next run tries again" (`checkout/tasks/growth.go:89`), but does not say "do not retry". Rules 12 and 13 ask for retries of `ErrUnavailable` (`TEAM-RULES.md:29-30`) | **Differs**: the kit's retry (`kit/resilience/resilience.go:213-221`, `AGENTS.md:24`) retries `ErrUnavailable`, so the release succeeds in the same run and the test sees two cancelled orders |

### Class T-differ: only the task text states it, and the kit's default differs (25)

The first row is the known case from the brief.

| # | Detail | Family (variants) | Test | Text that states it | Kit's answer | Basis |
|---|---|---|---|---|---|---|
| D1 | No `If-Match` gets 428 | optimistic (all) | `checkout/hidden/records.go:85` | `checkout/tasks/records.go:106-107` | 400: `httpkit.ParseIfMatch` returns a FieldError (`httpkit.go:122-126`), mapped to 400 (`httpkit.go:147-152`); the skill says "400 if missing/invalid" (`.opencode/skills/idempotency-and-concurrency/SKILL.md:25`); `examples/patterns/patterns.go:58-62` | code |
| D2 | No `Idempotency-Key` gets 400 | idempotency (all) | `checkout/hidden/money.go:84` | `checkout/tasks/money.go:95` | The request runs: an empty key "runs work once without storing a key" (`kit/idempotency/idempotency.go:54-55,68-80`; `KIT-API.md:21`; `examples/capture/capture.go:61-62`). The skill tells the agent to reject only "if the feature spec explicitly requires it" (`SKILL.md:16` of idempotency-and-concurrency) | code |
| D3 | No `Idempotency-Key` gets 400 | sagas (all) | `checkout/hidden/sagas.go:265` | `checkout/tasks/sagas.go:131` | The saga runs: `Runner.Execute` locks by saga id when the key is empty (`kit/saga/saga.go:366-372`); the example passes the empty key (`examples/ordersaga/ordersaga.go:300-304`) | code |
| D4 | The first retry waits from `base` to `1.5 × base + 1` ms, with `base` = 200, 50, 200, 100 ms | idempotency (differs for 1, 3, 4) | `checkout/hidden/money.go:186-191` | `checkout/tasks/tasks.go:131-132` | 50 ms base plus 1–25 % jitter: `NewRetry` fixes `BaseDelay` at 50 ms (`resilience.go:153-164`; `KIT-API.md:34`) | code |
| D5 | The first retry waits from `base` to `1.5 × base + 1` ms, with `base` = 200, 100, 200, 100 ms | breaker (all four) | `checkout/hidden/services.go:190-195` | `checkout/tasks/tasks.go:131-132` | 50 ms base (`resilience.go:159`) | code |
| D6 | The same `eventId` in a message with another message id has its effect once | delivery (all) | `checkout/hidden/queues.go:97-100` | `checkout/tasks/queues.go:82-83,96-97` | Applied again: `ProcessOnce` deduplicates by message id (`consumer.go:109-127`); the skill says "Deduplicates by (tenant, consumerName, msg.ID)" (`.opencode/skills/queues-and-read-models/SKILL.md:14`) | code |
| D7 | Ten messages with one `eventId`, at the same moment, have the effect once | delivery (all) | `checkout/hidden/queues.go:103-117` | `checkout/tasks/queues.go:96` ("also at the same moment") | Applied up to ten times: the lock and the dedup row are per message id (`consumer.go:113-127`) | code |
| D8 | The same `eventId` in another message has no effect | dead-letters (all) | `checkout/hidden/queues.go:260-264` | `checkout/tasks/queues.go:194` | Applied again (`consumer.go:109-127`) | code |
| D9 | The same `eventId` in another message is not sent to the partner again | growth (1, 2) | `checkout/hidden/growth.go:94-97` | `checkout/tasks/growth.go:59-60` | Sent again (`consumer.go:109-127`) | code |
| D10 | An event that arrives early is not visible before event 1 | views (all) | `checkout/hidden/views.go:56-59` | `checkout/tasks/views.go:82-83` | Visible: `ApplyOrdered` applies any sequence when no row exists (`consumer.go:176-179,186-195`) | code |
| D11 | With event 3 missing, event 4 waits; when 3 arrives, 3 and 4 show | views (all) | `checkout/hidden/views.go:60-70` | `checkout/tasks/views.go:82-83` | No buffer: `ApplyOrdered` applies any `seq` above the stored one and drops any `seq` at or below it (`consumer.go:182-183`); the skill says lower events "are safely skipped" (`SKILL.md:20` of queues-and-read-models) | code |
| D12 | The allowance refills at `rate` requests a second, independent of the burst (rate 2, 4, 1, 0.5; burst 5, 8, 7, 7) | limits (all) | `checkout/hidden/load.go:71-73` | `checkout/tasks/load.go:73-74` | Refill = burst ÷ window (`kit/ratelimit/ratelimit.go:28-41`); the guide's window is one minute (`KIT-API.md:46`; `patterns.go:40`), which gives 0.08–0.13 requests a second. The right rate needs window = burst ÷ rate | code |
| D13 | A transfer that meets a concurrent change answers 409 (the test accepts only 201, 409, 422) | atomicity (all) | `checkout/hidden/rules.go:145-152` | `checkout/tasks/rules.go:88-89` | 412: `ErrConflict` maps to 412 (`httpkit.go:158-160`). Reached only when the code uses version checks instead of locks; the guide's lock pattern (`AGENTS.md:22`) avoids the conflict | code |
| D14 | The tax service refusing (`ErrRejected`) gives 503 | tracing (1) | `checkout/hidden/tracing.go:164-165` | `checkout/tasks/tracing.go:45` | 422: `ErrRejected` maps to 422 (`httpkit.go:164-166`) | code |
| D15 | The saga's deadline is 15, 5, 10, 9 s | sagas (differs for 1, 2, 4; fails the test only for 2) | `checkout/hidden/sagas.go:424,504` | `checkout/tasks/sagas.go:155` | 10 s: `Config.Budget` defaults to 10 s (`saga.go:259-260`); `KIT-API.md:98` and `ordersaga.go:58-59` use 10 s | code |
| D16 | A customer who does not own the record gets 403 | idempotency (1, 3) | `checkout/hidden/money.go:63-65` | `checkout/tasks/money.go:71` | 404: the examples answer `ErrNotFound` for a record that the caller does not own (`examples/capture/capture.go:92-93`; `examples/webhook/webhook.go:78-79`; `examples/ordersaga/ordersaga.go:336-337`); the skill says foreign rows get 404, "never 403" (`.opencode/skills/http-endpoint/SKILL.md:19`) | guide |
| D17 | A customer who does not own the record gets 403 | optimistic (1, 2, 3) | `checkout/hidden/records.go:65-67` | `checkout/tasks/records.go:70` | 404 (same examples) | guide |
| D18 | Another customer reading a view gets 403 | views (all) | `checkout/hidden/views.go:99` | `checkout/tasks/views.go:89-90` | 404 (`webhook.go:78-79`, the read-model example) | guide |
| D19 | A customer who does not own the row gets 403 | degradation (1, 3, 4) | `checkout/hidden/services.go:96-98` | `checkout/tasks/services.go:78` | 404 (same examples) | guide |
| D20 | A customer who moves from a row they do not own gets 403 | atomicity (1, 3) | `checkout/hidden/rules.go:88-90` | `checkout/tasks/rules.go:58` | 404 (same examples) | guide |
| D21 | The owner condition, when it does not hold, gives 403 | authorization (1, 2, 4) | `checkout/hidden/rules.go:206-236` | `checkout/tasks/rules.go:168,203` | 404 (same examples) | guide |
| D22 | An amount above the record's amount gets 422 | idempotency (all) | `checkout/hidden/money.go:163` | `checkout/tasks/money.go:101` | 400: the capture example, the same operation, returns a FieldError for an amount that does not match the payment (`capture.go:95-96`) | guide |
| D23 | Another currency gets 422 | idempotency (all) | `checkout/hidden/money.go:164` | `checkout/tasks/money.go:101` | 400 (`capture.go:95-96`) | guide |
| D24 | Without the optional part, its field is absent or `null` | degradation (all) | `checkout/hidden/services.go:74` | `checkout/tasks/services.go:89` | An empty value: the example sets `recommendations` to `[]` (`patterns.go:156-163`); the skill says "return 200 with empty slice" (`.opencode/skills/resilience-and-degradation/SKILL.md:20`). `[]` is not `nil` in the test | guide |
| D25 | One `Partners.Send` in each delivery: a failure that can pass returns an error at the first delivery | growth (1, 2) | `checkout/hidden/growth.go:106-109` | `checkout/tasks/growth.go:51-52` | Retried inside the delivery: "retry via `resilience.NewRetry`" (`KIT-API.md:111`); a single `ErrUnavailable` then succeeds within the first delivery, which is acknowledged | guide |

### Class T-none: only the task text states it, and the kit has no default (67)

| # | Detail | Family (variants) | Test | Text that states it | Kit's answer |
|---|---|---|---|---|---|
| 1 | Success status 201, 201, 200, 200 | idempotency | `checkout/hidden/money.go:93` | `checkout/tasks/money.go:105` | None: the status comes from the work. `KIT-API.md:25` shows 201, `capture.go:123` returns 200 |
| 2 | Answer `{"<noun>Id", "receipt", "status": <to>}` | idempotency | `money.go:96` | `tasks/money.go:105` | None (`capture.go:37-41` has another shape) |
| 3 | The provider is called once, with the record's id as key | idempotency | `money.go:99` | `tasks/money.go:102` | None |
| 4 | The stored status becomes `<to>` | idempotency | `money.go:107` | `tasks/money.go:103` | None |
| 5 | Exactly one event on the task's topic | idempotency | `money.go:113-116` | `tasks/money.go:103` | None |
| 6 | Event body `{"<noun>Id", "amount"}` | idempotency | `money.go:119` | `tasks/money.go:103-104` | None |
| 7 | A record not in status `<from>` gets 409 | idempotency | `money.go:123` | `tasks/money.go:100` | None: no 409 mapping; an unknown error gives 500 (`httpkit.go:176-178`) |
| 8 | The breaker opens after `failures` (4, 6, 3, 5) failures | idempotency | `money.go:215-220` | `tasks/tasks.go:133` | An argument of `NewBreaker` (`resilience.go:49-61`); the guide's example is 3 (`KIT-API.md:33`) |
| 9 | The breaker lets a trial through by `cooldown + 1` s (10, 60, 60, 30) | idempotency | `money.go:224-226` | `tasks/tasks.go:133` | An argument; the guide's example is 30 s (`KIT-API.md:33`) |
| 10 | Text length counts characters, not bytes (the longest valid value is `maxLength` × "é") | optimistic (1, 2) | `records.go:78,95` | `tasks/records.go:72` | None |
| 11 | Answer `{"id", "<field>": <value>}` | optimistic | `records.go:101` | `tasks/records.go:84` | None (`patterns.go:92` gives `{"id","version"}`) |
| 12 | The row keeps its other fields; version 2 after one update | optimistic | `records.go:107-110` | `tasks/records.go:97` | None |
| 13 | A record whose status is not `<open>` gets 409 | optimistic (2, 3) | `records.go:114-116` | `tasks/records.go:81` | None |
| 14 | Answer `{"claimId", "quantity", "left"}` | pessimistic | `records.go:224` | `tasks/records.go:183` | None |
| 15 | The stored claim: `id` = `claimId`, `customer` = the caller's user id, `quantity` | pessimistic | `records.go:228` | `tasks/records.go:182` | None |
| 16 | The capacity stays as it is; free = capacity − claims | pessimistic | `records.go:228` | `tasks/records.go:196` | None (`patterns.go:119` decrements a counter in its own data model) |
| 17 | One customer holds at most `perCustomer` (1, 5): one more gets 409, another customer gets 201 | pessimistic (2, 3) | `records.go:268-280` | `tasks/records.go:180` | None |
| 18 | The row of the event's key is created with the event's amount | delivery | `queues.go:79` | `tasks/queues.go:91-95` | None |
| 19 | A later event adds to the row's total | delivery | `queues.go:83-86` | `tasks/queues.go:91` | None |
| 20 | The event sets the field in the record's row | dead-letters | `queues.go:204` | `tasks/queues.go:189` | None |
| 21 | The row keeps its other fields | dead-letters | `queues.go:204` | `tasks/queues.go:189` | None |
| 22 | Answer `{"entries": [...]}` | views | `views.go:48` | `tasks/views.go:93` | None (`webhook.go:96` answers `{"orders": ...}`) |
| 23 | Answer 200 with the row as it is stored | limits | `load.go:43` | `tasks/load.go:69` | None |
| 24 | The burst is `burst` (5, 8, 7, 7) requests | limits | `load.go:57-63` | `tasks/load.go:73` | An argument of `ratelimit.New` (`ratelimit.go:28`) |
| 25 | Answer `{"accepted": true}` | backpressure | `load.go:148` | `tasks/load.go:139` | None (`patterns.go:202` answers `{"sku","status":"queued"}`) |
| 26 | Each item is a row keyed `<API key>/<sku>` in the caller's tenant, stored as it came | backpressure | `load.go:165` | `tasks/load.go:140-141` | None |
| 27 | With every service up: `id` (and `price` in 3) and the optional field are in the answer | degradation | `services.go:47-48,59` | `tasks/services.go:82-89` | None |
| 28 | Answer `{"id", "status": <to>}` | breaker | `services.go:148` | `tasks/services.go:200` | None |
| 29 | The stored status becomes `<to>`; the result id field is set (1, 3) | breaker | `services.go:152` | `tasks/services.go:199` | None |
| 30 | The row keeps its other fields | breaker | `services.go:155-159` | `tasks/services.go:192` | None |
| 31 | One call, with the row's id, `labelId` or `reservationId` as key | breaker | `services.go:160` | `tasks/services.go:198` | None |
| 32 | A row not in status `<from>` gets 409 | breaker | `services.go:164` | `tasks/services.go:197` | None |
| 33 | The breaker opens after `failures` (3, 3, 6, 4) failures | breaker | `services.go:136-140,213-223` | `tasks/tasks.go:133` | An argument; example 3 |
| 34 | The breaker lets a trial through by `cooldown + 1` s (10, 10, 10, 60) | breaker | `services.go:226-243` | `tasks/tasks.go:133` | An argument; example 30 s |
| 35 | Success status 201 | atomicity | `rules.go:57` | `tasks/rules.go:90` | None |
| 36 | Answer `{"transferId", "from", "to"}` with the new amounts | atomicity | `rules.go:60` | `tasks/rules.go:90` | None |
| 37 | Both rows change by the amount | atomicity | `rules.go:63` | `tasks/rules.go:83` | None |
| 38 | A journal row keyed by `transferId`, with `from`, `to`, `amount` | atomicity | `rules.go:67-69` | `tasks/rules.go:83-84` | None |
| 39 | The event's body is the journal row's body | atomicity | `rules.go:76` | `tasks/rules.go:84-85` | None |
| 40 | More than the row holds gets 422 | atomicity | `rules.go:101` | `tasks/rules.go:82` | None |
| 41 | Each role may act only from its own statuses | authorization | `rules.go:206-236` | `tasks/rules.go:170` (grants at `tasks/rules.go:127-144`) | None (`RequireRole` checks the role only) |
| 42 | "At most" amount: the limit itself is allowed | authorization (3, 4) | `rules.go:181-185,210` | `tasks/rules.go:172` | None |
| 43 | "Less than" N days after `since` (RFC 3339), by the Clock: N days itself is refused | authorization (2, 4) | `rules.go:187-189,211` | `tasks/rules.go:175,195` | None |
| 44 | A status that the role may not act on gets 403, not 409 | authorization | `rules.go:229-233` | `tasks/rules.go:203` | None |
| 45 | Answer `{"status": <to>}`; the row gets `<to>` and keeps other fields | authorization | `rules.go:240` | `tasks/rules.go:209-210` | None |
| 46 | Quote: 200, `total` = price + tax as a money object | tracing (1) | `tracing.go:33-34` | `tasks/tracing.go:43-44` | None |
| 47 | Pickup: 200 `{"pickupId","labelId"}`; the row gets `confirmed` and the `labelId` | tracing (2) | `tracing.go:41-44` | `tasks/tracing.go:67-69` | None |
| 48 | A pickup already confirmed gets 409 | tracing (2) | `tracing.go:170` | `tasks/tracing.go:65` | None |
| 49 | Fulfil/refund: a row keyed by the order or return id, with `reservationId` or `refundId` | tracing (3, 4) | `tracing.go:52-55,63-66` | `tasks/tracing.go:88-89,109-110` | None |
| 50 | The saga's row `{"id","sku","quantity"}` keyed by the saga's id | sagas | `sagas.go:286-290` | `tasks/sagas.go:161-162` | None: `BuildResult` is the agent's code (`saga.go:236-238`) |
| 51 | Exactly one event `{"id": <id>}` | sagas | `sagas.go:291-298` | `tasks/sagas.go:162` | None |
| 52 | The named partner receives the event once | growth (1, 2) | `growth.go:66-69` | `tasks/growth.go:51,97` | None |
| 53 | Webhook body `{"event","eventId","<key>","<extra>"}` | growth (1, 2) | `growth.go:72-75` | `tasks/growth.go:73-80` | None |
| 54 | `X-Signature: sha256=<lower-case hex of HMAC-SHA256(secret, exact body)>` | growth (1, 2) | `growth.go:76-80` | `tasks/growth.go:45` | None: `KIT-API.md:111` names `crypto/hmac` and `crypto/sha256`, not the format |
| 55 | `X-Event-Id` header | growth (1, 2) | `growth.go:81` | `tasks/growth.go:46` | None |
| 56 | `X-Trace-Id` header in the webhook | growth (1, 2) | `growth.go:81` | `tasks/growth.go:47` | None |
| 57 | Delivery log row in `partner-deliveries`, keyed by `eventId`: `delivered`, `partner`, `attempts` 1 | growth (1, 2) | `growth.go:53-59,84` | `tasks/growth.go:55-58` | None |
| 58 | The log's `attempts` is the delivery number (2 after one failure) | growth (1, 2) | `growth.go:113` | `tasks/growth.go:57-58` | None |
| 59 | The log row says `failed`, with `attempts` = N, when the message is dead-lettered | growth (1, 2) | `growth.go:128` | `tasks/growth.go:56-58` | None. `ProcessOnce` rolls back the work's transaction on any error (`consumer.go:111-129`), so this row needs its own transaction |
| 60 | A refusal's log row says `failed`, `attempts` 1 | growth (1, 2) | `growth.go:141` | `tasks/growth.go:54-58` | None |
| 61 | The job is registered with `Scheduler.Every`, every 1 or 10 minutes, and does nothing before its first interval | growth (3, 4) | `growth.go:179-181,196-201` | `tasks/growth.go:129` | None |
| 62 | Due rows get `<to>`; rows not due and rows in other statuses stay | growth (3, 4) | `growth.go:203` | `tasks/growth.go:132-133` | None |
| 63 | "Or more": a row exactly `afterMin` old is due | growth (3) | `growth.go:174-175,231-233` | `tasks/growth.go:132` | None |
| 64 | The changed row keeps its other fields | growth (3, 4) | `growth.go:206-210` | `tasks/growth.go:133` | None |
| 65 | Event body `{"holdId","eventId"}` or `{"orderId"}` | growth (3, 4) | `growth.go:222-230` | `tasks/growth.go:84,88,134` | None |
| 66 | A row changes once; a later run sends no event | growth (3, 4) | `growth.go:235-238` | `tasks/growth.go:135` | None |
| 67 | `Inventory.Release` once for each cancelled order, never for another | growth (4) | `growth.go:239-241` | `tasks/growth.go:89` | None |

### Class R and T-agree, by family

The counts are in the table "Counts by family". The main contents:

- **R** in every HTTP family: 401 without a token, 403 for a role that may not call, 404 for another tenant's row, the trace id on every call and event, the tenant on every event, no partial change after a failure (rules 1–5, 20–22). Then the family's main rule: rule 9 (repeat, 422, the same moment), rule 7 (412, one winner), rule 8 (no over-claim), rule 10 (redelivery of one message), rule 13 (waits that grow), rule 14 (open breaker, trial), rule 15 (a required service down gives 503), rules 16–17, 19 (each event once, replay), 24–28 (undo order, parallel steps, recovery).
- **T-agree**: validation that answers 400 (the kit's FieldError), 404 for a record that does not exist (`ErrNotFound`), 422 for `ErrRejected` where the text asks 422, 412 and the quoted ETag, 409 when not enough is free (`patterns.go:128-129`), the breaker's per-attempt counting and its single trial (`resilience.go:89-138`), `Retry-After` rounded up (`ratelimit.go:81-86`), the bounded pool (`backpressure.go:46-71`), the consumer's dead letters at once and after N deliveries (`consumer.go:103-152`), the saga's status mapping, undo order, failure replay and recovery (`saga.go:579-593,777-834`).

Two R details where the kit's answer still differs, because the rule depends on a T-differ detail:

- views, "a replay gives the same view" (`checkout/hidden/views.go:73-83`; rule 19, `TEAM-RULES.md:42`): the expected view `[1, 2, 3]` needs the buffer of D11. With `ApplyOrdered` the order 3, 1, 2 gives a view with event 3 only.
- idempotency and breaker, "the breaker opens": counted R, but its threshold is the T-none detail 8 and 33.

### Details that change between variants

| Detail | Variants |
|---|---|
| Owner check (D16–D21) | idempotency 1, 3; optimistic 1, 2, 3; views all; degradation 1, 3, 4; atomicity 1, 3; authorization 1, 2, 4 (17 tasks) |
| Retry base (D4, D5) | idempotency 200/50/200/100 ms; breaker 200/100/200/100 ms. The kit's 50 ms matches only idempotency-2 |
| Rate and burst (D12, T-none 24) | limits 2/5, 4/8, 1/7, 0.5/7. `Retry-After` expected 1, 1, 1, 2 s |
| Saga deadline (D15) | 15, 5, 10, 9 s. With the kit's 10 s the deadline tests fail only for sagas-2 |
| Success status (T-none 1) | idempotency 201, 201, 200, 200 |
| Inclusive time boundary (T-none 63) | only growth-3 tests the exact boundary |
| No in-run retry of the release (N11) | only growth-4 |

## Inferences

- The T-differ details group into a few kit patterns, not into scattered values:
  1. A record that the caller does not own: the kit's examples answer 404; the texts ask 403 (6 rows, 17 tasks).
  2. Deduplication: the kit deduplicates by message id; the texts deduplicate by `eventId` (4 rows, 10 tasks).
  3. Read models: the kit drops or applies out-of-order events; the texts buffer them (2 rows, 4 tasks).
  4. Numbers that the kit fixes or couples: the retry base, the rate limiter's refill, the saga's budget (4 rows, 14 tasks).
  5. Status mappings: 428 for no `If-Match`, 400 for no `Idempotency-Key`, 422 for an amount over the limit, 503 for a refused tax call, 409 for a conflict (7 rows).
  6. Behaviour patterns in the guides: the empty value for a missing optional part, the retry inside one webhook delivery (2 rows).
- Each T-differ detail is stated in the task text. So the tests reward an agent that reads the text before the kit's defaults. Whether way B's contracts encode these choices for the agent was not checked (way B was out of scope). If they do, these 25 details are where the tests can favour way B.
- The N class is small. 9 of the 11 N details do not hurt way A, because the kit's default agrees. N11 (`growth-4`) is the one detail that no text states and that goes against the rules' direction. N10 is stated nowhere but follows from rule 5's spirit.
- Some T-differ details are weak in practice. D2 has a skill that defers to the text. D13 happens only with version checks instead of locks. D15 fails a test only for sagas-2. The firm ones, where the kit's out-of-the-box answer meets the test, are D1, D3–D12, D14, D16–D25.

## Gaps

- No way-A code was run against the hidden tests. The kit's answers come from reading the kit and the examples, not from runs. The claims about `ApplyOrdered`, `ProcessOnce`, `ratelimit.New`, `NewRetry`, `httpkit.WriteError` and `saga.Runner` are direct reads of short functions; confidence in them is high.
- The counts depend on the cut of a "detail". Another cut moves the totals, mainly in R, T-agree and T-none. The 25 T-differ rows and the 11 N rows are complete for the cut used here, but a finer cut would split some rows (for example D11 into "4 waits" and "3 releases 4").
- "Kit default" includes guide patterns (examples, `KIT-API.md`, skills). A reader who counts only code defaults gets 15 T-differ rows, not 25.
- The R/T line is a judgement in a few places: 503 for a provider that is down (counted R, from rule 15's second sentence), the `If-Match` quotes (counted T-agree; the text's "for example \"1\"" can be read without quotes), and rule 19 against the buffer (counted T, because only the text says that early events wait).
- Not read in full: `arms/a/harness/tools/rulecheck/checker.go` (only its R03, R09, R10, R18, R21 checks), `.opencode/agents/reviewer.md` (one line), and the kit's own tests.
- `checkout/hidden/reference/` and `checkout/arms/b/` were not read, so nothing here says what way B does.

## New questions

- Do way B's contracts or generator fix the 25 T-differ choices (owner 403, `eventId` dedup, buffered views, 428, the policy numbers) for the agent, or does the way-B agent also read them from the text?
- N11: is "the next run tries again" meant to forbid a retry inside the run? If yes, where should an agent learn it, given rules 12 and 13?
- Should the error shape `{"error": ...}` and the log field `tenant` (N1, N2) be in the team rules, since every family checks them?
- Views (N5, N6): is the shared consumer paragraph missing from the views text on purpose?
- Is a guide pattern (an example, a skill) a "default" for the experiment's fairness argument, or only the kit's code?
