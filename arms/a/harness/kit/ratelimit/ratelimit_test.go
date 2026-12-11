package ratelimit

import (
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestLimiterIsolatedPerTenantAndKeyAndRefills(t *testing.T) {
	clock := memory.NewClock()
	limiter := New(clock, 2, 10*time.Second)

	p1 := platform.Identity{UserID: "partner-1", Tenant: "acme", APIKey: "key-1"}
	p2 := platform.Identity{UserID: "partner-2", Tenant: "acme", APIKey: "key-2"}
	p1Globex := platform.Identity{UserID: "partner-1", Tenant: "globex", APIKey: "key-1"}
	pNoKeyA := platform.Identity{UserID: "user-a", Tenant: "acme"}
	pNoKeyB := platform.Identity{UserID: "user-b", Tenant: "acme"}

	if ok, _ := limiter.AllowCaller(p1); !ok {
		t.Fatal("1st request should pass")
	}
	if ok, _ := limiter.AllowCaller(p1); !ok {
		t.Fatal("2nd request should pass")
	}
	if ok, retry := limiter.AllowCaller(p1); ok || retry < 1 {
		t.Fatalf("3rd request should be limited with retry>=1, got ok=%v retry=%d", ok, retry)
	}
	// Separate key, separate tenant, and empty-APIKey users are all isolated.
	if ok, _ := limiter.AllowCaller(p2); !ok {
		t.Fatal("key-2 must not share limit with key-1")
	}
	if ok, _ := limiter.AllowCaller(p1Globex); !ok {
		t.Fatal("globex must not share limit with acme")
	}
	if ok, _ := limiter.AllowCaller(pNoKeyA); !ok {
		t.Fatal("user-a should pass")
	}
	if ok, _ := limiter.AllowCaller(pNoKeyA); !ok {
		t.Fatal("user-a 2nd should pass")
	}
	if ok, _ := limiter.AllowCaller(pNoKeyA); ok {
		t.Fatal("user-a 3rd should be limited")
	}
	if ok, _ := limiter.AllowCaller(pNoKeyB); !ok {
		t.Fatal("user-b with empty APIKey must not collide with user-a")
	}

	// Refills after half window (1 token).
	clock.Advance(5 * time.Second)
	if ok, _ := limiter.AllowCaller(p1); !ok {
		t.Fatal("expected 1 token after 5s refill")
	}
}
