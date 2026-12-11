package rulecheck

import (
	"testing"
)

func TestRulecheckCatchesViolations(t *testing.T) {
	bad := `package bad

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/backpressure"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/ratelimit"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/resilience"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

func Handler(deps platform.Dependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = time.Now()
		time.Sleep(time.Second)
		fmt.Println("hi")
		log.Println("bad")
		_, _ = http.Get("https://example.com")
		_ = &http.Client{}
		_ = r.Header.Get("Idempotency-Key")
		_ = resilience.NewBreaker(deps.Clock, 3, time.Second)
		_ = resilience.RetryPolicy{Attempts: 3}
		_ = ratelimit.New(deps.Clock, 10, time.Minute)
		_ = backpressure.New[int](4, 1, func(int) {})
		_ = deps.Store.Transaction(r.Context(), func(tx platform.Tx) error {
			_, _ = tx.Put("orders", "o1", "v", platform.Any)
			return nil
		})
		_ = deps.Queue.Publish(r.Context(), "orders.placed", platform.Message{})
		_, err := deps.Provider.Capture(r.Context(), "p1", platform.Money{})
		if err != nil {
			platform.WriteError(w, 500, err.Error())
		}
		deps.Logger.Log(r.Context(), "bad", map[string]any{"token": "secret", "cardNumber": "4111"})
		go func() {}()
	}
}
`
	findings, err := CheckSource("bad.go", bad)
	if err != nil {
		t.Fatal(err)
	}

	wantRules := map[string]bool{
		"R01": false,
		"R03": false,
		"R04": false,
		"R06": false,
		"R09": false,
		"R11": false,
		"R13": false,
		"R14": false,
		"R16": false,
		"R17": false,
		"R20": false,
		"R21": false,
		"R22": false,
		"R23": false,
	}
	for _, f := range findings {
		if _, ok := wantRules[f.Rule]; ok {
			wantRules[f.Rule] = true
		}
	}
	for rule, seen := range wantRules {
		if !seen {
			t.Errorf("expected rule %s violation to be reported; findings=%v", rule, findings)
		}
	}
}

func TestRulecheckAllowsCompliantCodeAndTxReassignment(t *testing.T) {
	good := `package good

import (
	"context"
	"net/http"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/resilience"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

func Handler(deps platform.Dependencies) http.HandlerFunc {
	breaker := resilience.NewBreaker(deps.Clock, 3, 30*time.Second)
	retry := resilience.NewRetry(deps.Clock, breaker, 3)
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, "orders.create")
		if !ok {
			return
		}
		_ = deps.Store.Transaction(ctx, func(tx platform.Tx) error {
			var item string
			// rulecheck:shared-table
			_, _ = tx.Get("catalogue", "sku-1", &item)
			// Idiomatic reassignment of tx to platform.Scoped must NOT trigger R03 false positive.
			tx = platform.Scoped(tx, caller.Tenant)
			_, err := tx.Put("orders", "o1", item, platform.Absent)
			tx.Publish("orders.placed", platform.Message{ID: "m1"})
			return err
		})
		err := retry.Do(ctx, func(callCtx context.Context) error {
			_, callErr := deps.Provider.Capture(callCtx, "p1", platform.Money{Amount: 100, Currency: "EUR"})
			return callErr
		})
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, "orders.create", caller.Tenant, status, nil)
			return
		}
		platform.WriteJSON(w, http.StatusCreated, map[string]string{"id": "o1"})
		httpkit.LogOutcome(ctx, deps.Logger, "orders.create", caller.Tenant, http.StatusCreated, nil)
	}
}
`
	findings, err := CheckSource("good.go", good)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected 0 findings on compliant code, got: %v", findings)
	}
}

func TestRulecheckChecksConsumerDedupNotFound403AndRetryRejected(t *testing.T) {
	badConsumer := `package badconsumer

import (
	"context"
	"errors"
	"net/http"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

func handleLoop(w http.ResponseWriter, err error) {
	for i := 0; i < 2; i++ {
		if errors.Is(err, platform.ErrRejected) {
			continue
		}
	}
	if errors.Is(err, platform.ErrNotFound) {
		platform.WriteError(w, http.StatusForbidden, "forbidden")
	}
}

func Consume(ctx context.Context, msg platform.Message) error {
	return nil
}
`
	findings, err := CheckSource("consumer.go", badConsumer)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range findings {
		seen[f.Rule] = true
	}
	for _, want := range []string{"R03", "R10", "R12", "R18", "R21", "R22"} {
		if !seen[want] {
			t.Errorf("expected rule %s violation; findings=%v", want, findings)
		}
	}

	// Passing msg.ID directly as eventID to ProcessOnce must trigger R10.
	msgIDConsumer := `package msgidconsumer

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/consumer"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

func Consume(ctx context.Context, deps platform.Dependencies, msg platform.Message) error {
	return consumer.ProcessOnce(ctx, deps, "orders", msg, msg.ID, 3, nil, func(_ context.Context, _ platform.Tx) error {
		return nil
	})
}
`
	msgIDFindings, err := CheckSource("msgid.go", msgIDConsumer)
	if err != nil {
		t.Fatal(err)
	}
	foundR10 := false
	for _, f := range msgIDFindings {
		if f.Rule == "R10" {
			foundR10 = true
		}
	}
	if !foundR10 {
		t.Errorf("expected R10 when ProcessOnce receives msg.ID; findings=%v", msgIDFindings)
	}

	// Compliant consumer using ProcessOnce with sender's event ID (even named evt.ID) must produce 0 findings.
	goodProcessOnce := `package goodconsumer

import (
	"context"
	"encoding/json"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/consumer"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type event struct {
	ID string
}

func Consume(ctx context.Context, deps platform.Dependencies, msg platform.Message) error {
	var evt event
	if err := json.Unmarshal(msg.Body, &evt); err != nil {
		return consumer.DeadLetter(ctx, deps, "orders", msg, "malformed json")
	}
	return consumer.ProcessOnce(ctx, deps, "orders", msg, evt.ID, 3, nil, func(_ context.Context, _ platform.Tx) error {
		return nil
	})
}
`
	if goodFindings, err := CheckSource("goodconsumer.go", goodProcessOnce); err != nil || len(goodFindings) != 0 {
		t.Fatalf("expected 0 findings on ProcessOnce consumer with evt.ID, err=%v findings=%v", err, goodFindings)
	}

	// Compliant hand-rolled consumer deduplicating by sender event ID under tx.Lock must also produce 0 findings.
	goodManual := `package manualconsumer

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/consumer"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type event struct {
	EventID string
}

func Consume(ctx context.Context, deps platform.Dependencies, msg platform.Message) error {
	ctx = consumer.EnsureTrace(ctx, msg, deps.Clock)
	var evt event
	if err := json.Unmarshal(msg.Body, &evt); err != nil || evt.EventID == "" {
		_ = deps.Queue.DeadLetter(ctx, msg, "invalid")
		deps.Logger.Log(ctx, "orders", map[string]any{"tenant": msg.Tenant, "outcome": "dead_lettered"})
		return nil
	}
	err := deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
		tx := platform.Scoped(rawTx, msg.Tenant)
		if err := tx.Lock("processed_events", evt.EventID); err != nil {
			return err
		}
		var seen bool
		if _, err := tx.Get("processed_events", evt.EventID, &seen); err == nil {
			return nil
		} else if !errors.Is(err, platform.ErrNotFound) {
			return err
		}
		_, err := tx.Put("processed_events", evt.EventID, true, platform.Absent)
		return err
	})
	deps.Logger.Log(ctx, "orders", map[string]any{"tenant": msg.Tenant, "outcome": "processed"})
	return err
}
`
	if manualFindings, err := CheckSource("manualconsumer.go", goodManual); err != nil || len(manualFindings) != 0 {
		t.Fatalf("expected 0 findings on manual tx.Lock consumer, err=%v findings=%v", err, manualFindings)
	}
}

func TestRulecheckChecksSagaRules(t *testing.T) {
	badSaga := `package badsaga

import (
	"context"
	"net/http"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/saga"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

func NewService(deps platform.Dependencies) platform.Service {
	steps := []saga.Step{
		{
			Name: "reserve",
			Do: func(ctx context.Context, st *saga.State) error {
				c, cancel := context.WithTimeout(ctx, time.Second)
				defer cancel()
				_, err := deps.Inventory.Reserve(c, st.SagaID(), "sku", 1)
				return err
			},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, "orders.place")
		if !ok {
			return
		}
		_, _ = saga.NewRunner(deps, saga.Config{Name: "ord"}, steps)
		httpkit.LogOutcome(ctx, deps.Logger, "orders.place", caller.Tenant, http.StatusCreated, nil)
	})
	return platform.Service{HTTP: mux}
}
`
	findings, err := CheckSource("badsaga.go", badSaga)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range findings {
		seen[f.Rule] = true
	}
	for _, want := range []string{"R24", "R26", "R27"} {
		if !seen[want] {
			t.Errorf("expected saga rule %s violation; findings=%v", want, findings)
		}
	}

	// Hand-rolled multi-service calls without Undo or Recover must also trigger R24 & R27.
	handRolled := `package handrolled

import (
	"context"
	"net/http"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

func NewService(deps platform.Dependencies) platform.Service {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, "orders.place")
		if !ok {
			return
		}
		c, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, _ = deps.Inventory.Reserve(c, "o1", "sku", 1)
		_, _ = deps.Provider.Authorize(c, "o1", platform.Money{Amount: 100, Currency: "EUR"})
		httpkit.LogOutcome(ctx, deps.Logger, "orders.place", caller.Tenant, http.StatusCreated, nil)
	})
	return platform.Service{HTTP: mux}
}
`
	findings2, err := CheckSource("handrolled.go", handRolled)
	if err != nil {
		t.Fatal(err)
	}
	seen2 := map[string]bool{}
	for _, f := range findings2 {
		seen2[f.Rule] = true
	}
	for _, want := range []string{"R24", "R27"} {
		if !seen2[want] {
			t.Errorf("expected hand-rolled saga rule %s violation; findings=%v", want, findings2)
		}
	}
}
