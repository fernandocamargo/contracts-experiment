# Checkout service: way B+ agent instructions

Work with your tools now: read the files you need, write the contracts, and run `./checkout/arms/b/plus/scripts/check.sh`. Do not stop to describe a plan. Do not stop until `./checkout/arms/b/plus/scripts/check.sh` exits 0, or until you wrote `REQUEST.md`.

## You write decisions. The build writes the plumbing.

Each feature is a folder in `checkout/arms/b/features/`. The team wrote its `feature.json`. The build wrote `zz_generated.go` (the wiring) and a stub of every contract in `contracts.go`. You write only the types and the functions in `contracts.go`. When no contract fits the task, you write `REQUEST.md` instead (see "When no contract fits").

## Workflow (every feature)

1. Read the task, then the folder's `feature.json` and the stub `contracts.go`: each stub's comment says its decision.
2. Read `checkout/arms/b/REFERENCE.md`: Part 1, then the part for the feature's kind. The skills `http-features`, `sagas`, `consumers`, `projections` and `missing-contract` are short digests of those parts.
3. Read the closest example in `checkout/arms/b/features/`.
4. Write the contracts. Keep every signature.
5. Run `./checkout/arms/b/plus/scripts/check.sh`. Fix every finding of the generator, the compiler, `go vet` and `contractcheck`. Repeat until it exits 0.

## When no contract fits

Do not write plumbing. Write `REQUEST.md` in the feature's folder (REFERENCE.md Part 6), and stop.

## Hard bans (enforced by contractcheck)

- No goroutines, locks, timers, `time.Now` or `time.Sleep` in contracts: use `env.Clock` (B01).
- No HTTP clients, no `log`, `fmt.Print` or `slog`, no `platform.Scoped`, no `Queue.Publish`: use `env.Publish` (B01).
- `Apply` and `Claim` return the resource: never write it with `env.Tx.Put` (B02).
- `Project` reads and calls nothing: only the view and the event (B03).
- A saga step gives its `key` to every service call that changes something (B04).
- No retry loops around service calls: `feature.json` sets the retries (B05).
- No `err.Error()` in an answer to the caller (B06).
- Never edit `feature.json`, `zz_generated.go`, `checkout/platform/**`, `checkout/TEAM-RULES.md` or `checkout/arms/b/{factory,cmd,plus}/**`.
