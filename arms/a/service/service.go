// Package service builds the HTTP service. Every endpoint is registered here, by hand.
package service

import (
	"net/http"

	"github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/createbooking"
	"github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/createcoupon"
	"github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/createsubscription"
	"github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/issuetransfer"
	"github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/registerticket"
	"github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/requestinvoice"
	"github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/requestrefund"
	"github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/scheduleshipment"
	"github.com/fernandocamargo/contracts-experiment/platform"
)

// New builds the service with every endpoint.
func New(dependencies platform.Dependencies) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST /shipments", scheduleshipment.Handler(dependencies))
	mux.Handle("POST /invoices", requestinvoice.Handler(dependencies))
	mux.Handle("POST /refunds", requestrefund.Handler(dependencies))
	mux.Handle("POST /coupons", createcoupon.Handler(dependencies))
	mux.Handle("POST /subscriptions", createsubscription.Handler(dependencies))
	mux.Handle("POST /tickets", registerticket.Handler(dependencies))
	mux.Handle("POST /bookings", createbooking.Handler(dependencies))
	mux.Handle("POST /transfers", issuetransfer.Handler(dependencies))
	return mux
}
