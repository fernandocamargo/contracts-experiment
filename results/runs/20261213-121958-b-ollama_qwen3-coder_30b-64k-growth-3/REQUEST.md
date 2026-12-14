# Request for a contract

## The need
This feature implements a time-based job that runs every minute to expire seat holds in the `seat-holds` table. It must check for holds older than 10 minutes and update their status to "expired", publishing an event for each such hold.

## Why no contract fits
The existing contracts cover HTTP routes, sagas, consumers, and projections (Part 1-5), but there is no pattern for background jobs that run automatically on a schedule. This requires a new contract or pattern for scheduler-based tasks.

## The decision the contract asks for
Register a scheduled job that automatically runs every minute to check for expired seat holds in the current tenant.

## The proposed signature
The feature will expose a function `NewService(deps platform.Dependencies)` which is called by a service factory to register the scheduled job. This is the only function needed for the contract.

## What the build must guarantee around it
- Run the job every minute with the platform clock
- Process only records belonging to the current tenant (no cross-tenant processing)
- Use `platform.Scoped` to ensure tenant isolation 
- The job should run in its own transaction and publish events correctly