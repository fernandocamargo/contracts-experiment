// Package importcatalogue holds the decisions of the feature import-catalogue. The build calls them (see REFERENCE.md).
package importcatalogue

import (
	"context"
	"fmt"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Input is one batch of a partner's catalogue.
type Input struct {
	Items []Item `json:"items"`
}

// Item is one product of the batch.
type Item struct {
	SKU   string         `json:"sku"`
	Price platform.Money `json:"price"`
}

// Validate requires one to a hundred items, each with a SKU and a price.
func Validate(input Input) error {
	if len(input.Items) < 1 || len(input.Items) > 100 {
		return platform.FieldError{Field: "items", Message: "must hold from 1 to 100 items"}
	}
	for index, item := range input.Items {
		if item.SKU == "" || item.Price.Amount <= 0 {
			return platform.FieldError{Field: fmt.Sprintf("items[%d]", index), Message: "needs a SKU and a price"}
		}
	}
	return nil
}

// Authorize relies on the route's roles to allow only partners.
func Authorize(caller platform.Identity, input Input) error {
	return nil
}

// Process writes the batch's products, keyed by partner and SKU.
func Process(ctx context.Context, env factory.Env, input Input) error {
	for _, item := range input.Items {
		if _, err := env.Tx.Put("partner-products", env.Caller.APIKey+"/"+item.SKU, item, platform.Any); err != nil {
			return err
		}
	}
	return nil
}
