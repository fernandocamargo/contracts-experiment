You work in a Go service. Write this feature.

# Expire seat holds

This work runs on time, not on a request.

## The data

Each row of the table `seat-holds` looks like this (createdAt is an RFC 3339 time):

    {"id": "h1", "eventId": "ev1", "customer": "ana", "quantity": 2, "status": "held", "createdAt": "2026-12-10T12:00:00Z"}

## What it does

Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant.
In each run, for the tenant it gets:

1. Every row whose status is "held" and whose createdAt is 10 minutes or more before now, by the Clock,
   gets the status "expired". Keep every other field.
2. In the same transaction, publish the event `hold.expired` with {"holdId": "<id>", "eventId": "<the row's eventId>"}.
3. A row changes once, with one event, also when the job runs again.
4. Rows of other tenants are not this run's.

## Where it goes

Write the feature as one Go package in the feature's folder. The package exports:

    func NewService(deps platform.Dependencies) platform.Service

Register the job in NewService. Follow every rule in checkout/TEAM-RULES.md: time comes from the Clock, every read
and write of the tenant's rows goes through platform.Scoped, and each run of the job for a tenant gives one log line.

## In this repository

The team has no feature.json for this feature: none of the factory's kinds can say what it is yet. Its folder
is checkout/arms/b/features/expire-seat-holds/
The build wrote no contracts.go there: it writes one only from a feature.json.
Read checkout/arms/b/REFERENCE.md first, then the examples in checkout/arms/b/features/.
When no contract in the reference fits what the task needs, follow Part 6 of the reference.
When you finish, run in checkout/arms/b: go generate ./features && go build ./... && go test ./features/...

Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes.
