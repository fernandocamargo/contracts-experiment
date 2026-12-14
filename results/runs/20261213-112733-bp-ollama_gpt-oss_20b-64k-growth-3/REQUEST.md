# Expire seat holds

This background job runs on every tenant every minute. It expires any *seat-hold* rows that have status `"held"` and were created at least ten minutes before now, according to the dependency-provided clock.

For each expired hold it:
*	Changes its `status` field to `"expired"` (preserving all other columns).
*	Publishes a platform event named `hold.expired` with payload `{ "holdId": <id>, "eventId": <eventId> }`.

The job operates inside the tenant's own transaction and is executed by the platform scheduler. It logs one line per run, indicating how many holds expired.
