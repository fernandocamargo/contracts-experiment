# Request for a contract

## The need
Implement an automated cleanup job that expires seat holds after 10 minutes. The job should run every minute on the scheduler, check each tenant's seat-holds table, and mark as "expired" any holds that are older than 10 minutes.

## Why no contract fits
I've reviewed all the contract types defined in REFERENCE.md:
- HTTP features require routes (POST/GET/etc) which this feature doesn't have
- Sagas require steps and undo logic for cross-service operations, but this is a pure data cleanup job  
- Consumers handle queue messages but this runs on schedule
- Projections read events from topics to build views but this just scans and updates records
- Process jobs are background tasks but they're triggered by external input, not by scheduled time

The feature requires `Scheduler.Every` registration which is not a built-in contract - there's no function signature for creating a job that runs on schedule because the platform creates this itself.

## The decision the contract asks for
The decision is how to register and run a background cleanup job that operates on each tenant's data and maintains proper transactional semantics.

## The proposed signature
Since there isn't a standard contract, I believe we need a new contract for background jobs:

```
func NewService(deps platform.Dependencies) platform.Service
```

This function should register the background cleanup job with `deps.Scheduler.Every("expire-seat-holds", 1*time.Minute, expireSeatHoldsJob)` where `expireSeatHoldsJob` is a function that takes `(ctx context.Context, tenant string) error`.

## What the build must guarantee around it
- The platform registers and runs the job on schedule
- Each run processes only one tenant's data, using scoped operations  
- Time comes from the Clock
- Every read and write goes through platform.Scoped
- Each job execution gives one log line (for tenant)
- Transactions are properly committed for each tenant
- Dead letters for failed job runs are handled by the platform