// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Money struct {
	CurrencyCode string `json:"currency_code"`
	Units        int64  `json:"units"`
	Nanos        int32  `json:"nanos"`
}

type Address struct {
	StreetAddress string `json:"street_address"`
	City          string `json:"city"`
	State         string `json:"state"`
	Country       string `json:"country"`
	ZipCode       int32  `json:"zip_code"`
}

type OrderItem struct {
	ProductID string `json:"product_id"`
	Quantity  int32  `json:"quantity"`
	Cost      Money  `json:"cost"`
}

type Order struct {
	OrderID            string      `json:"order_id"`
	UserID             string      `json:"user_id"`
	Email              string      `json:"email"`
	ShippingTrackingID string      `json:"shipping_tracking_id"`
	ShippingCost       Money       `json:"shipping_cost"`
	ShippingAddress    Address     `json:"shipping_address"`
	Total              Money       `json:"total"`
	Items              []OrderItem `json:"items"`
	CreatedAt          time.Time   `json:"created_at"`
}

type ListOrdersResponse struct {
	Orders []Order `json:"orders"`
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS orders (
	order_id             TEXT PRIMARY KEY,
	user_id              TEXT NOT NULL,
	email                TEXT NOT NULL DEFAULT '',
	shipping_tracking_id TEXT NOT NULL DEFAULT '',
	shipping_cost        JSONB NOT NULL,
	shipping_address     JSONB NOT NULL,
	total                JSONB NOT NULL,
	items                JSONB NOT NULL,
	created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS orders_user_id_created_at_idx ON orders (user_id, created_at DESC);
`

type pgStore struct {
	pool *pgxpool.Pool
}

func (s *pgStore) init(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, schemaSQL)
	return err
}

func (s *pgStore) insert(ctx context.Context, o Order) error {
	items := o.Items
	if items == nil {
		items = []OrderItem{}
	}
	shippingCost, _ := json.Marshal(o.ShippingCost)
	address, _ := json.Marshal(o.ShippingAddress)
	total, _ := json.Marshal(o.Total)
	itemsJSON, _ := json.Marshal(items)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO orders (order_id, user_id, email, shipping_tracking_id, shipping_cost, shipping_address, total, items, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (order_id) DO NOTHING`,
		o.OrderID, o.UserID, o.Email, o.ShippingTrackingID, shippingCost, address, total, itemsJSON, o.CreatedAt)
	return err
}

func (s *pgStore) listByUser(ctx context.Context, userID string, limit int) ([]Order, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT order_id, user_id, email, shipping_tracking_id, shipping_cost, shipping_address, total, items, created_at
		FROM orders
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := []Order{}
	for rows.Next() {
		var (
			o                                     Order
			shippingCost, address, total, itemsJS []byte
		)
		if err := rows.Scan(&o.OrderID, &o.UserID, &o.Email, &o.ShippingTrackingID,
			&shippingCost, &address, &total, &itemsJS, &o.CreatedAt); err != nil {
			return nil, err
		}
		if err := unmarshalAll(
			pair{shippingCost, &o.ShippingCost},
			pair{address, &o.ShippingAddress},
			pair{total, &o.Total},
			pair{itemsJS, &o.Items},
		); err != nil {
			return nil, err
		}
		orders = append(orders, o)
	}
	return orders, rows.Err()
}

type pair struct {
	data []byte
	dst  any
}

func unmarshalAll(ps ...pair) error {
	for _, p := range ps {
		if err := json.Unmarshal(p.data, p.dst); err != nil {
			return err
		}
	}
	return nil
}
