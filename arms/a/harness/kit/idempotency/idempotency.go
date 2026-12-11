// Package idempotency implements tenant-scoped, concurrency-safe Idempotency-Key handling
// over platform.Store and platform.Scoped (Rules 3, 4, 5, 9).
package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

const tableName = "idempotency"

// ErrPayloadMismatch aliases httpkit.ErrIdempotencyMismatch so httpkit.WriteError maps it to 422.
var ErrPayloadMismatch = httpkit.ErrIdempotencyMismatch

// Record is the persisted idempotency answer for a (tenant, scope, key) tuple.
type Record struct {
	BodyHash string          `json:"bodyHash"`
	Status   int             `json:"status"`
	Body     json.RawMessage `json:"body"`
}

// HashBody computes a canonical SHA-256 hex digest of a JSON payload (key-order and whitespace
// independent, preserving exact numeric tokens via json.Number).
func HashBody(raw []byte) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var canonical any
	data := raw
	if err := dec.Decode(&canonical); err == nil {
		if normalized, err := json.Marshal(canonical); err == nil {
			data = normalized
		}
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Run executes work inside one atomic tenant-scoped Store.Transaction.
//
// When key is non-empty:
//   - Concurrent requests with the same (tenant, scope, key) serialize on tx.Lock("idempotency", scope+"|"+key).
//   - A repeat with the same bodyHash replays the first status and JSON body (replayed=true) without re-running work.
//   - A repeat with a different bodyHash returns ErrPayloadMismatch (422).
//   - Different tenants are isolated automatically by platform.Scoped(rawTx, tenant).
//
// When key is empty:
//   - work runs normally once inside a tenant-scoped transaction without reading or writing the idempotency table.
func Run(
	ctx context.Context,
	store platform.Store,
	tenant string,
	scope string,
	key string,
	bodyHash string,
	work func(tx platform.Tx) (status int, body any, err error),
) (status int, body json.RawMessage, replayed bool, err error) {
	trimmedKey := strings.TrimSpace(key)
	txErr := store.Transaction(ctx, func(rawTx platform.Tx) error {
		tx := platform.Scoped(rawTx, tenant)
		if trimmedKey == "" {
			resStatus, resBody, workErr := work(tx)
			if workErr != nil {
				return workErr
			}
			encoded, marshalErr := json.Marshal(resBody)
			if marshalErr != nil {
				return marshalErr
			}
			status = resStatus
			body = encoded
			return nil
		}

		storeKey := scope + "|" + trimmedKey
		if err := tx.Lock(tableName, storeKey); err != nil {
			return err
		}
		var existing Record
		_, getErr := tx.Get(tableName, storeKey, &existing)
		if getErr == nil {
			if existing.BodyHash != bodyHash {
				return ErrPayloadMismatch
			}
			status = existing.Status
			body = existing.Body
			replayed = true
			return nil
		}
		if !errors.Is(getErr, platform.ErrNotFound) {
			return getErr
		}

		resStatus, resBody, workErr := work(tx)
		if workErr != nil {
			return workErr
		}
		encoded, marshalErr := json.Marshal(resBody)
		if marshalErr != nil {
			return marshalErr
		}
		rec := Record{
			BodyHash: bodyHash,
			Status:   resStatus,
			Body:     encoded,
		}
		if _, putErr := tx.Put(tableName, storeKey, rec, platform.Absent); putErr != nil {
			return putErr
		}
		status = resStatus
		body = encoded
		return nil
	})
	if txErr != nil {
		return 0, nil, false, txErr
	}
	return status, body, replayed, nil
}
