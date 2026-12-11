package factory

import (
	"context"
	"encoding/json"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// ---- What a contract receives -----------------------------------------------------------------------------------

// Services are the other services and the clock. In a request or a message, every call already has its timeout,
// its retries and its dependency's breaker (rules 11 to 14). In a saga step, the step itself is retried, so the
// calls are plain.
type Services struct {
	Clock     platform.Clock
	Provider  platform.Provider
	Carrier   platform.Carrier
	Catalogue platform.Catalogue
	Fraud     platform.Fraud
	Inventory platform.Inventory
}

// Env is what a contract that changes data receives: the transaction, already scoped to the tenant (rule 3), the
// caller, and the services.
type Env struct {
	Tx     platform.Tx
	Caller platform.Identity
	Services
}

// NewID returns a new id for a resource.
func (Env) NewID() string { return NewID() }

// Publish sends an event when the transaction commits, and never if it rolls back (rule 6). The event carries the
// trace id and the tenant (rules 4, 21).
func (env Env) Publish(topic string, body any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	env.Tx.Publish(topic, platform.Message{Body: encoded})
	return nil
}

// traced is a transaction whose messages carry an id, their topic and the trace id.
type traced struct {
	platform.Tx
	ctx context.Context
}

func (tx traced) Publish(topic string, message platform.Message) {
	if message.ID == "" {
		message.ID = NewID()
	}
	if message.TraceID == "" {
		message.TraceID = platform.TraceID(tx.ctx)
	}
	message.Topic = topic
	tx.Tx.Publish(topic, message)
}

// ---- Policies per dependency ----------------------------------------------------------------------------------

// The dependencies, by the names feature.json uses.
const (
	Provider  = "provider"
	Carrier   = "carrier"
	Catalogue = "catalogue"
	Fraud     = "fraud"
	Inventory = "inventory"
)

// DefaultPolicy is the policy of a dependency that feature.json does not name.
func DefaultPolicy(dependency string) Policy {
	return Policy{Dependency: dependency, Attempts: 3, Base: 100 * time.Millisecond, Max: 2 * time.Second,
		Timeout: 2 * time.Second, Failures: 5, Cooldown: 30 * time.Second}
}

func policyOf(policies map[string]Policy, dependency string) Policy {
	policy, found := policies[dependency]
	if !found {
		return DefaultPolicy(dependency)
	}
	policy.Dependency = dependency
	return policy
}

// plain returns the services without policies, for saga steps.
func (runtime *Runtime) plain() Services {
	deps := runtime.Deps
	return Services{Clock: deps.Clock, Provider: deps.Provider, Carrier: deps.Carrier, Catalogue: deps.Catalogue, Fraud: deps.Fraud, Inventory: deps.Inventory}
}

// resilient returns the services with each dependency's policy around every call.
func (runtime *Runtime) resilient(policies map[string]Policy, transient Transient) Services {
	return Services{
		Clock:     runtime.Deps.Clock,
		Provider:  provider{runtime, policyOf(policies, Provider), transient},
		Carrier:   carrier{runtime, policyOf(policies, Carrier), transient},
		Catalogue: catalogue{runtime, policyOf(policies, Catalogue), transient},
		Fraud:     fraud{runtime, policyOf(policies, Fraud), transient},
		Inventory: inventory{runtime, policyOf(policies, Inventory), transient},
	}
}

type provider struct {
	runtime   *Runtime
	policy    Policy
	transient Transient
}

func (client provider) Authorize(ctx context.Context, paymentID string, amount platform.Money) (platform.Receipt, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (platform.Receipt, error) {
		return client.runtime.Deps.Provider.Authorize(ctx, paymentID, amount)
	})
}

func (client provider) Void(ctx context.Context, authorizationID string) error {
	_, err := Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, client.runtime.Deps.Provider.Void(ctx, authorizationID)
	})
	return err
}

func (client provider) Capture(ctx context.Context, paymentID string, amount platform.Money) (platform.Receipt, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (platform.Receipt, error) {
		return client.runtime.Deps.Provider.Capture(ctx, paymentID, amount)
	})
}

func (client provider) Refund(ctx context.Context, paymentID string, amount platform.Money) (platform.Receipt, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (platform.Receipt, error) {
		return client.runtime.Deps.Provider.Refund(ctx, paymentID, amount)
	})
}

type carrier struct {
	runtime   *Runtime
	policy    Policy
	transient Transient
}

func (client carrier) Label(ctx context.Context, shipmentID string, address platform.Address) (platform.Label, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (platform.Label, error) {
		return client.runtime.Deps.Carrier.Label(ctx, shipmentID, address)
	})
}

func (client carrier) Cancel(ctx context.Context, labelID string) error {
	_, err := Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, client.runtime.Deps.Carrier.Cancel(ctx, labelID)
	})
	return err
}

func (client carrier) Track(ctx context.Context, shipmentID string) (string, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (string, error) {
		return client.runtime.Deps.Carrier.Track(ctx, shipmentID)
	})
}

type catalogue struct {
	runtime   *Runtime
	policy    Policy
	transient Transient
}

func (client catalogue) Price(ctx context.Context, productID string) (platform.Money, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (platform.Money, error) {
		return client.runtime.Deps.Catalogue.Price(ctx, productID)
	})
}

func (client catalogue) Recommendations(ctx context.Context, productID string) ([]string, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) ([]string, error) {
		return client.runtime.Deps.Catalogue.Recommendations(ctx, productID)
	})
}

func (client catalogue) Tax(ctx context.Context, country string, amount platform.Money) (platform.Money, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (platform.Money, error) {
		return client.runtime.Deps.Catalogue.Tax(ctx, country, amount)
	})
}

type fraud struct {
	runtime   *Runtime
	policy    Policy
	transient Transient
}

func (client fraud) Score(ctx context.Context, orderID string, amount platform.Money) (int, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (int, error) {
		return client.runtime.Deps.Fraud.Score(ctx, orderID, amount)
	})
}

type inventory struct {
	runtime   *Runtime
	policy    Policy
	transient Transient
}

func (client inventory) Reserve(ctx context.Context, orderID string, sku string, quantity int) (platform.Reservation, error) {
	return Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (platform.Reservation, error) {
		return client.runtime.Deps.Inventory.Reserve(ctx, orderID, sku, quantity)
	})
}

func (client inventory) Release(ctx context.Context, reservationID string) error {
	_, err := Call(ctx, client.runtime, client.policy, client.transient, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, client.runtime.Deps.Inventory.Release(ctx, reservationID)
	})
	return err
}
