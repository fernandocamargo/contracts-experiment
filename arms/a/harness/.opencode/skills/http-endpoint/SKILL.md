---
name: http-endpoint
description: Standard skeleton for checkout HTTP endpoints covering AuthN (401), AuthZ (403), tenant scoping (404), validation (400 naming field), X-Trace-Id, safe errors, and one Logger line.
---

# HTTP Endpoint Recipe (Rules 1–4, 20–23)

Reference: `arms/a/harness/examples/capture/capture.go`

1. Start every handler with trace propagation:
   `ctx := httpkit.EnsureTrace(w, r, deps.Clock)`
2. Authenticate immediately (401 + log on failure):
   `caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, eventName)`
3. Check required roles (403 + log on failure):
   `if !httpkit.RequireRole(ctx, w, caller, deps.Logger, eventName, "customer", "support") { return }`
4. Decode and validate request body (`platform.FieldError{Field: "...", Message: "..."}` -> 400 naming the field):
   `raw, err := httpkit.ReadJSON(r, &req)`
5. Scope every tenant table transaction with `tx := platform.Scoped(rawTx, caller.Tenant)`.
   - Never expose another tenant's resource: missing or foreign-tenant rows return `platform.ErrNotFound` -> **404** (never 403).
6. Map errors with `status := httpkit.WriteError(w, err)` (never pass `err.Error()` to `platform.WriteError`).
7. Emit **exactly one** log line per request via `httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, status, extra)`. Never include tokens, API keys, passwords, or card numbers.
8. Return a `platform.Service{HTTP: mux, Consumers: ..., Stop: ...}` wired with `deps`.
