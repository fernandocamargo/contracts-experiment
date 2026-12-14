# Request for a contract

## The need

“An event that breaks these rules can never succeed: it goes to the dead letter queue at once.” “A message whose body is not the event's JSON goes to the dead letter queue at once.”

## Why no contract fits

`Identify` can return a key but cannot reject a delivery. `Handle` can reject it, but only after the factory opens a transaction and checks the handled marker. `Poison` classifies errors from that pipeline; it cannot reject the body before the store is called. In particular, when JSON decoding fails the factory uses the queue message ID for the marker lookup, so a malformed delivery can be acknowledged as a duplicate if its message ID equals an already credited event ID.

## The decision the contract asks for

Decide whether a decoded refund event has the required IDs and an amount in range.

## The proposed signature

```go
func ValidateEvent(event Event) error
```

## What the build must guarantee around it

Check the tenant, decode the body, and validate the event before any store access or duplicate lookup. Dead-letter decode and validation failures immediately with a safe reason and one trace- and tenant-scoped log line. Only valid events reach `Identify` and the transaction that credits the balance and records the handled marker.
