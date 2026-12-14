// Package showproduct holds the decisions of the feature show-product. The build calls them (see REFERENCE.md).
package showproduct

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Input is the product in the path.
type Input struct {
	ProductID string `json:"-" path:"id"`
}

// Output is the product with its price, and recommendations when the engine answers.
type Output struct {
	ProductID       string         `json:"productId"`
	Price           platform.Money `json:"price"`
	Recommendations []string       `json:"recommendations"`
}

// Validate requires no checks beyond the path.
func Validate(input Input) error {
	return nil
}

// Authorize allows any signed-in caller.
func Authorize(caller platform.Identity, input Input) error {
	return nil
}

// Steps requires the price.
func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	price, err := env.Catalogue.Price(ctx, input.ProductID)
	if err != nil {
		return Output{}, err
	}
	return Output{ProductID: input.ProductID, Price: price, Recommendations: []string{}}, nil
}

// Optional adds recommendations when the engine answers.
func Optional(ctx context.Context, services factory.Services, input Input, output *Output) error {
	suggested, err := services.Catalogue.Recommendations(ctx, input.ProductID)
	if err != nil {
		return err
	}
	output.Recommendations = suggested
	return nil
}
