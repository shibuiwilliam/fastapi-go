package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Address, Customer, LineItem and Order are the request models (Python: the
// pydantic models of the same names in bench/python/app.py).
type Address struct {
	Street string `json:"street" min_length:"1" max_length:"100"`
	City   string `json:"city" min_length:"1" max_length:"50"`
	Zip    string `json:"zip" pattern:"^\\d{5}$"`
}

// Customer is the order's customer.
type Customer struct {
	Name    string   `json:"name" min_length:"1" max_length:"50"`
	Email   string   `json:"email" min_length:"3" max_length:"100"`
	Address Address  `json:"address"`
	Tags    []string `json:"tags" default:"[]"`
}

// LineItem is one line of an order.
type LineItem struct {
	SKU      string  `json:"sku" min_length:"1" max_length:"20"`
	Quantity int     `json:"quantity" ge:"1" le:"1000"`
	Price    float64 `json:"price" gt:"0"`
}

// Order is the request body of POST /orders.
type Order struct {
	Customer Customer   `json:"customer"`
	Items    []LineItem `json:"items" min_length:"1" max_length:"100"`
	Note     *string    `json:"note" default:"null"`
}

// OrderOut is the response model of POST /orders.
type OrderOut struct {
	ID        int        `json:"id"`
	Customer  Customer   `json:"customer"`
	Items     []LineItem `json:"items"`
	Note      *string    `json:"note"`
	ItemCount int        `json:"item_count"`
	Total     float64    `json:"total"`
}

// registerNested is scenario 3: a nested JSON body, validated, with a
// response model.
func registerNested(app *fastapi.App) {
	fastapi.Post(app, "/orders", func(ctx context.Context, in struct {
		Order Order `body:""`
	}) (OrderOut, error) {
		var total float64
		count := 0
		for _, line := range in.Order.Items {
			total += line.Price * float64(line.Quantity)
			count += line.Quantity
		}
		return OrderOut{
			ID: 1, Customer: in.Order.Customer, Items: in.Order.Items, Note: in.Order.Note,
			ItemCount: count, Total: total,
		}, nil
	}, fastapi.Name("create_order"), fastapi.Status(201))
}
