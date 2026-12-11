package memory

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

func TestTheSchedulerRunsDueJobsForEveryTenant(test *testing.T) {
	world := NewWorld()
	var runs atomic.Int32
	tenants := map[string]bool{}
	world.Scheduler.Every("expire", time.Minute, func(ctx context.Context, tenant string) error {
		runs.Add(1)
		tenants[tenant] = true
		return nil
	})
	world.Scheduler.Run(context.Background())
	if runs.Load() != 0 {
		test.Fatal("a job ran before its time")
	}
	world.Clock.Advance(time.Minute)
	world.Scheduler.Run(context.Background())
	world.Scheduler.Run(context.Background())
	if runs.Load() != 2 || !tenants["acme"] || !tenants["globex"] {
		test.Fatalf("%d runs for %v, want one for each tenant", runs.Load(), tenants)
	}
}

func TestPartnersKnowTheirSecretsAndRecordWhatTheyReceive(test *testing.T) {
	world := NewWorld()
	if secret, found := world.Partners.Secret("partner-1"); !found || secret == "" {
		test.Fatal("partner-1 has no secret")
	}
	ctx := platform.WithTrace(context.Background(), "t1")
	if err := world.Partners.Send(ctx, "partner-9", platform.Webhook{}); err != platform.ErrRejected {
		test.Fatalf("an unknown partner: %v", err)
	}
	world.Partners.Errors = []error{platform.ErrUnavailable}
	if err := world.Partners.Send(ctx, "partner-1", platform.Webhook{Body: []byte("{}")}); err != platform.ErrUnavailable {
		test.Fatalf("the scripted outage: %v", err)
	}
	if err := world.Partners.Send(ctx, "partner-1", platform.Webhook{Body: []byte("{}")}); err != nil {
		test.Fatal(err)
	}
	if received := world.Partners.Received(); len(received) != 1 || received[0].TraceID != "t1" || world.Partners.Count("send", "partner-1") != 2 {
		test.Fatalf("received %+v", received)
	}
}
