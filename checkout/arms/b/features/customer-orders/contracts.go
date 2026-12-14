// Package customerorders holds the decisions of the feature customer-orders. The build calls them (see REFERENCE.md).
package customerorders

// Event is an order event of one customer, in the customer's sequence.
type Event struct {
	Customer string `json:"customer"`
	Sequence int64  `json:"sequence"`
	OrderID  string `json:"orderId"`
	Status   string `json:"status"`
	Total    int64  `json:"total"`
}

// View is a customer's orders.
type View struct {
	Customer string `json:"customer"`
	Orders   []Line `json:"orders"`
}

// Line is one order in the view.
type Line struct {
	OrderID string `json:"orderId"`
	Status  string `json:"status"`
	Total   int64  `json:"total"`
}

// Order selects one view per customer and uses the customer's sequence.
func Order(event Event) (string, int64) {
	return event.Customer, event.Sequence
}

// Project adds the order, or changes its line.
func Project(view View, event Event) (View, error) {
	view.Customer = event.Customer
	for index := range view.Orders {
		if view.Orders[index].OrderID == event.OrderID {
			view.Orders[index].Status = event.Status
			return view, nil
		}
	}
	view.Orders = append(view.Orders, Line{OrderID: event.OrderID, Status: event.Status, Total: event.Total})
	return view, nil
}
