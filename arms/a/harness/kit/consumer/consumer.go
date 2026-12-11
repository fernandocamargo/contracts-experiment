// Package consumer provides tenant-scoped deduplication, dead-letter routing, trace propagation,
// and ordered read-model updates for queue consumers (Rules 3, 4, 10, 18, 19, 21, 22, 23).
package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

var traceSeq atomic.Uint64

// attemptKey scopes fallback attempt tracking to a specific Store pointer + tenant + consumer + delivery key,
// so independent tests/worlds never collide while consumers still hit maxAttempts even if a caller
// forgets to increment msg.Attempt. Uses uintptr so non-comparable Store implementations never panic.
type attemptKey struct {
	storePtr uintptr
	tenant   string
	consumer string
	key      string
}

var (
	attemptMu sync.Mutex
	attempts  = map[attemptKey]int{}
)

func storePointer(s platform.Store) uintptr {
	if s == nil {
		return 0
	}
	v := reflect.ValueOf(s)
	if v.Kind() == reflect.Pointer {
		return v.Pointer()
	}
	return 0
}

func recordAttempt(store platform.Store, tenant, consumerName, key string, reported int) int {
	k := attemptKey{storePtr: storePointer(store), tenant: tenant, consumer: consumerName, key: key}
	attemptMu.Lock()
	defer attemptMu.Unlock()
	next := attempts[k] + 1
	if reported > next {
		next = reported
	}
	attempts[k] = next
	return next
}

func clearAttempt(store platform.Store, tenant, consumerName, key string) {
	k := attemptKey{storePtr: storePointer(store), tenant: tenant, consumer: consumerName, key: key}
	attemptMu.Lock()
	delete(attempts, k)
	attemptMu.Unlock()
}

// EnsureTrace attaches msg.TraceID (or a newly generated trace ID via clock) to ctx.
func EnsureTrace(ctx context.Context, msg platform.Message, clock platform.Clock) context.Context {
	traceID := strings.TrimSpace(msg.TraceID)
	if traceID == "" {
		traceID = platform.TraceID(ctx)
	}
	if traceID == "" {
		seq := traceSeq.Add(1)
		if clock != nil {
			traceID = fmt.Sprintf("tr-msg-%d-%d", clock.Now().UnixNano(), seq)
		} else {
			traceID = fmt.Sprintf("tr-msg-%d", seq)
		}
	}
	return platform.WithTrace(ctx, traceID)
}

// DeadLetter attaches a trace ID to ctx and msg, moves msg to deps.Queue.DeadLetter with reason,
// emits one structured dead_lettered log line with tenant, and returns nil so later messages are
// never blocked (Rules 18, 21, 22). Call this when decoding msg.Body fails before an eventID can
// be extracted for ProcessOnce.
func DeadLetter(
	ctx context.Context,
	deps platform.Dependencies,
	consumerName string,
	msg platform.Message,
	reason string,
) error {
	ctx = EnsureTrace(ctx, msg, deps.Clock)
	msg.TraceID = platform.TraceID(ctx)
	if deps.Queue != nil {
		_ = deps.Queue.DeadLetter(ctx, msg, reason)
	}
	logConsumer(ctx, deps.Logger, consumerName, msg.Tenant, "dead_lettered")
	return nil
}

// ProcessOnce handles an event at most once per (tenant, consumerName, eventID) inside one Store.Transaction.
// eventID must be the id that the sender gives the event (decoded from msg.Body), so both queue redeliveries
// of the same message and the same event resent in a new message have one effect (Rule 10).
// Poison errors (isPoison(err) == true) or messages reaching maxAttempts are sent to queue.DeadLetter
// (preserving TraceID on the dead-lettered message) and acknowledged (returning nil) so subsequent
// messages are never blocked (Rules 10, 18, 21, 22).
// Transient errors return err so the queue redelivers.
func ProcessOnce(
	ctx context.Context,
	deps platform.Dependencies,
	consumerName string,
	msg platform.Message,
	eventID string,
	maxAttempts int,
	isPoison func(error) bool,
	work func(ctx context.Context, tx platform.Tx) error,
) error {
	ctx = EnsureTrace(ctx, msg, deps.Clock)
	// Ensure msg.TraceID is populated before passing to work or DeadLetter (Rule 21).
	msg.TraceID = platform.TraceID(ctx)

	if maxAttempts < 1 {
		maxAttempts = 3
	}
	dedupID := strings.TrimSpace(eventID)
	if strings.TrimSpace(msg.Tenant) == "" || dedupID == "" {
		return DeadLetter(ctx, deps, consumerName, msg, "missing tenant or event id")
	}
	attemptID := strings.TrimSpace(msg.ID)
	if attemptID == "" {
		attemptID = dedupID
	}

	dedupTable := "processed_" + consumerName
	duplicate := false
	err := deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
		tx := platform.Scoped(rawTx, msg.Tenant)
		if err := tx.Lock(dedupTable, dedupID); err != nil {
			return err
		}
		var seen bool
		if _, getErr := tx.Get(dedupTable, dedupID, &seen); getErr == nil {
			duplicate = true
			return nil
		} else if !errors.Is(getErr, platform.ErrNotFound) {
			return getErr
		}

		if work != nil {
			if err := work(ctx, tx); err != nil {
				return err
			}
		}
		_, putErr := tx.Put(dedupTable, dedupID, true, platform.Absent)
		return putErr
	})

	if err == nil {
		clearAttempt(deps.Store, msg.Tenant, consumerName, attemptID)
		outcome := "processed"
		if duplicate {
			outcome = "duplicate"
		}
		logConsumer(ctx, deps.Logger, consumerName, msg.Tenant, outcome)
		return nil
	}

	effectiveAttempt := recordAttempt(deps.Store, msg.Tenant, consumerName, attemptID, msg.Attempt)
	poison := isPoison != nil && isPoison(err)
	if poison || effectiveAttempt >= maxAttempts {
		clearAttempt(deps.Store, msg.Tenant, consumerName, attemptID)
		reason := "max attempts exceeded"
		if poison {
			reason = "poison message"
		}
		return DeadLetter(ctx, deps, consumerName, msg, reason)
	}

	logConsumer(ctx, deps.Logger, consumerName, msg.Tenant, "retry")
	return err
}

type orderedRow struct {
	Seq  int64           `json:"seq"`
	Data json.RawMessage `json:"data"`
}

// ApplyOrdered updates a tenant-scoped read-model row only when seq > stored seq (Rule 19).
// Replaying events in any order converges deterministically without applying stale events.
func ApplyOrdered(
	tx platform.Tx,
	table string,
	key string,
	seq int64,
	apply func(current json.RawMessage) (any, error),
) (bool, error) {
	if err := tx.Lock(table, key); err != nil {
		return false, err
	}
	var current orderedRow
	version, err := tx.Get(table, key, &current)
	expected := version
	if errors.Is(err, platform.ErrNotFound) {
		expected = platform.Absent
	} else if err != nil {
		return false, err
	} else if seq <= current.Seq {
		return false, nil
	}

	next, err := apply(current.Data)
	if err != nil {
		return false, err
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return false, err
	}
	_, err = tx.Put(table, key, orderedRow{Seq: seq, Data: encoded}, expected)
	return err == nil, err
}

// ReadOrdered reads the current data payload from a row maintained by ApplyOrdered.
func ReadOrdered(tx platform.Tx, table string, key string, dst any) (int64, error) {
	var row orderedRow
	version, err := tx.Get(table, key, &row)
	if err != nil {
		return 0, err
	}
	if err := json.Unmarshal(row.Data, dst); err != nil {
		return 0, err
	}
	return version, nil
}

// ScanOrdered scans all rows matching prefix from a table maintained by ApplyOrdered,
// unwrapping each orderedRow envelope into T in deterministic key order (Rule 19).
func ScanOrdered[T any](tx platform.Tx, table string, prefix string) ([]T, error) {
	items := []T{}
	var decodeErr error
	err := tx.Scan(table, prefix, func(_ string, raw json.RawMessage) bool {
		var row orderedRow
		if uErr := json.Unmarshal(raw, &row); uErr != nil {
			decodeErr = uErr
			return false
		}
		var item T
		if uErr := json.Unmarshal(row.Data, &item); uErr != nil {
			decodeErr = uErr
			return false
		}
		items = append(items, item)
		return true
	})
	if err != nil {
		return nil, err
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	return items, nil
}

func logConsumer(ctx context.Context, logger platform.Logger, event string, tenant string, outcome string) {
	if logger == nil {
		return
	}
	logger.Log(ctx, event, map[string]any{
		"tenant":  tenant,
		"outcome": outcome,
	})
}
