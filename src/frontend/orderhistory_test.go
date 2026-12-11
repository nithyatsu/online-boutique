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
	"bytes"
	"strings"
	"testing"

	pb "github.com/GoogleCloudPlatform/microservices-demo/src/frontend/genproto"
)

func TestOrderHistoryTemplate(t *testing.T) {
	orders := []pastOrderView{{
		OrderID:            "order-123",
		ShippingTrackingID: "TRACK-1",
		PlacedAt:           "Oct 12, 2026 09:00 UTC",
		ShippingAddress:    "1 Main St, Seattle, WA 98101, USA",
		ShippingCost:       &pb.Money{CurrencyCode: "USD", Units: 8, Nanos: 990000000},
		Total:              &pb.Money{CurrencyCode: "USD", Units: 28, Nanos: 980000000},
		Items: []pastOrderItemView{
			{ProductID: "OLJCESPC7Z", Product: &pb.Product{Name: "Sunglasses", Picture: "/static/img/products/sunglasses.jpg"}, Quantity: 2, Cost: &pb.Money{CurrencyCode: "USD", Units: 9, Nanos: 990000000}},
			{ProductID: "GONE", Quantity: 1, Cost: &pb.Money{CurrencyCode: "USD", Units: 1}},
		},
	}}

	cases := map[string]struct {
		data map[string]interface{}
		want []string
	}{
		"orders":      {map[string]interface{}{"orders": orders}, []string{"Order History (1)", "order-123", "TRACK-1", "Sunglasses", "Product GONE", "$28.98", "$8.99"}},
		"empty":       {map[string]interface{}{"orders": []pastOrderView{}}, []string{"You have no past orders"}},
		"unavailable": {map[string]interface{}{"unavailable": true}, []string{"Order history is unavailable"}},
	}
	for name, c := range cases {
		var buf bytes.Buffer
		if err := templates.ExecuteTemplate(&buf, "orderhistory", c.data); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, w := range c.want {
			if !strings.Contains(buf.String(), w) {
				t.Errorf("%s: output missing %q", name, w)
			}
		}
	}
}
