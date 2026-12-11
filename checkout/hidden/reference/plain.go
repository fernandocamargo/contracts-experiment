package reference

import (
	"bytes"
	"text/template"

	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

// A returns a plain Go solution of a task, in way A's layout (one package that exports NewService, on the platform
// only), when the experiment has one. The growth family has no way B contract until a human adds it from a request,
// so its references are plain Go: they prove the tasks can be solved, and their hidden tests pass on a correct
// solution.
func A(task tasks.Task) (string, bool, error) {
	if task.Family != "growth" {
		return "", false, nil
	}
	growth := tasks.Decode[tasks.Growth](task)
	source := plainExpiry
	if growth.Variant == "webhook" {
		source = plainWebhook
	}
	var out bytes.Buffer
	err := template.Must(template.New(task.ID).Parse(source)).Execute(&out, map[string]any{"Package": Package(task.Name), "Task": task, "P": growth})
	return out.String(), true, err
}

const plainWebhook = `package {{.Package}}

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

const topic, deliveries = "{{.P.Topic}}", "partner-deliveries"

type event struct {
	EventID string ` + "`json:\"eventId\"`" + `
	Key     string ` + "`json:\"{{.P.Key}}\"`" + `
	Partner string ` + "`json:\"partner\"`" + `
{{- if eq .P.Extra "amount"}}
	Extra platform.Money ` + "`json:\"amount\"`" + `
{{- else}}
	Extra string ` + "`json:\"{{.P.Extra}}\"`" + `
{{- end}}
}

type body struct {
	Event   string ` + "`json:\"event\"`" + `
	EventID string ` + "`json:\"eventId\"`" + `
	Key     string ` + "`json:\"{{.P.Key}}\"`" + `
{{- if eq .P.Extra "amount"}}
	Extra platform.Money ` + "`json:\"amount\"`" + `
{{- else}}
	Extra string ` + "`json:\"{{.P.Extra}}\"`" + `
{{- end}}
}

type delivery struct {
	EventID  string ` + "`json:\"eventId\"`" + `
	Partner  string ` + "`json:\"partner\"`" + `
	Status   string ` + "`json:\"status\"`" + `
	Attempts int    ` + "`json:\"attempts\"`" + `
}

func NewService(deps platform.Dependencies) platform.Service {
	return platform.Service{Consumers: map[string]platform.Handler{topic: func(ctx context.Context, message platform.Message) error {
		if message.TraceID == "" {
			message.TraceID = newID()
		}
		ctx = platform.WithTrace(ctx, message.TraceID)
		outcome, err := handle(ctx, deps, message)
		deps.Logger.Log(ctx, "deliver "+topic, map[string]any{"tenant": message.Tenant, "message": message.ID, "attempt": message.Attempt, "outcome": outcome})
		return err
	}}}
}

func newID() string {
	buffer := make([]byte, 8)
	_, _ = rand.Read(buffer)
	return hex.EncodeToString(buffer)
}

func handle(ctx context.Context, deps platform.Dependencies, message platform.Message) (string, error) {
	dead := func(reason string) (string, error) {
		return "dead letter", deps.Queue.DeadLetter(ctx, message, reason)
	}
	if message.Tenant == "" {
		return dead("the message has no tenant")
	}
	var each event
	if json.Unmarshal(message.Body, &each) != nil {
		return dead("the body is not the event")
	}
{{- if eq .P.Extra "amount"}}
	valid := each.Extra.Amount > 0 && len(each.Extra.Currency) == 3
{{- else}}
	valid := each.Extra != ""
{{- end}}
	if each.EventID == "" || each.Key == "" || each.Partner == "" || !valid {
		return dead("the event misses a field")
	}
	secret, known := deps.Partners.Secret(each.Partner)
	if !known {
		return dead("the partner is unknown")
	}
	record := func(status string) error {
		return deps.Store.Transaction(ctx, func(raw platform.Tx) error {
			_, err := platform.Scoped(raw, message.Tenant).Put(deliveries, each.EventID, delivery{each.EventID, each.Partner, status, message.Attempt}, platform.Any)
			return err
		})
	}
	delivered := false
	err := deps.Store.Transaction(ctx, func(raw platform.Tx) error {
		var previous delivery
		if _, err := platform.Scoped(raw, message.Tenant).Get(deliveries, each.EventID, &previous); err == nil {
			delivered = previous.Status == "delivered"
		} else if !errors.Is(err, platform.ErrNotFound) {
			return err
		}
		return nil
	})
	if err != nil {
		return "retry", err
	}
	if delivered {
		return "already delivered", nil
	}
	encoded, _ := json.Marshal(body{"{{.P.Event}}", each.EventID, each.Key, each.Extra})
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(encoded)
	webhook := platform.Webhook{Body: encoded, Headers: map[string]string{
		"X-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil)), "X-Event-Id": each.EventID, platform.TraceHeader: message.TraceID}}
	err = deps.Partners.Send(ctx, each.Partner, webhook)
	switch {
	case err == nil:
		if err := record("delivered"); err != nil {
			return "retry", err
		}
		return "delivered", nil
	case (errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)) && message.Attempt < {{.P.Attempts}}:
		return "retry", errors.New("the partner is unavailable")
	default:
		if err := record("failed"); err != nil {
			return "retry", err
		}
		return dead("the partner did not receive the event")
	}
}
`

const plainExpiry = `package {{.Package}}

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

const table = "{{.P.Table}}"

func NewService(deps platform.Dependencies) platform.Service {
	deps.Scheduler.Every("{{.Task.Name}}", {{.P.EveryMin}}*time.Minute, func(ctx context.Context, tenant string) error {
		buffer := make([]byte, 8)
		_, _ = rand.Read(buffer)
		ctx = platform.WithTrace(ctx, hex.EncodeToString(buffer))
		changed, err := run(ctx, deps, tenant)
		deps.Logger.Log(ctx, "{{.Task.Name}}", map[string]any{"tenant": tenant, "changed": changed, "failed": err != nil})
		return err
	})
	return platform.Service{}
}

func due(row map[string]any, now time.Time) bool {
	since, _ := row["{{.P.Since}}"].(string)
	at, err := time.Parse(time.RFC3339, since)
	return row["status"] == "{{.P.From}}" && err == nil && !now.Before(at.Add({{.P.AfterMin}}*time.Minute))
}

func run(ctx context.Context, deps platform.Dependencies, tenant string) (int, error) {
	now := deps.Clock.Now()
	var keys []string
	err := deps.Store.Transaction(ctx, func(raw platform.Tx) error {
		return platform.Scoped(raw, tenant).Scan(table, "", func(key string, encoded json.RawMessage) bool {
			var row map[string]any
			if json.Unmarshal(encoded, &row) == nil && due(row, now) {
				keys = append(keys, key)
			}
			return true
		})
	})
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, key := range keys {
{{- if .P.Release}}
		var row map[string]any
		if err := deps.Store.Transaction(ctx, func(raw platform.Tx) error {
			_, err := platform.Scoped(raw, tenant).Get(table, key, &row)
			return err
		}); err != nil || !due(row, now) {
			continue
		}
		reservation, _ := row["reservationId"].(string)
		if err := deps.Inventory.Release(ctx, reservation); err != nil {
			continue // the next run tries again
		}
{{- end}}
		err := deps.Store.Transaction(ctx, func(raw platform.Tx) error {
			tx := platform.Scoped(raw, tenant)
			if err := tx.Lock(table, key); err != nil {
				return err
			}
			var row map[string]any
			version, err := tx.Get(table, key, &row)
			if err != nil || !due(row, now) {
				return err
			}
			row["status"] = "{{.P.To}}"
			if _, err := tx.Put(table, key, row, version); err != nil {
				return err
			}
{{- if .P.Release}}
			encoded, _ := json.Marshal(map[string]string{"orderId": key})
{{- else}}
			eventID, _ := row["eventId"].(string)
			encoded, _ := json.Marshal(map[string]string{"holdId": key, "eventId": eventID})
{{- end}}
			tx.Publish("{{.P.Signal}}", platform.Message{ID: key, Body: encoded, TraceID: platform.TraceID(ctx)})
			changed++
			return nil
		})
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}
`
