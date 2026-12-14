# Request for a contract

## The need
func NewService(deps platform.Dependencies) platform.Service
Register the job in NewService
time comes from the Clock
each run of the job for a tenant gives one log line

## Why no contract fits
This work runs on time, not on a request.

## The decision the contract asks for
create

## The proposed signature
Expire seat holds

## What the build must guarantee around it
feature folder exists
