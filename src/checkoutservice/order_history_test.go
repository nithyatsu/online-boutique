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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pb "github.com/GoogleCloudPlatform/microservices-demo/src/checkoutservice/genproto"
)

func TestRecordOrderHistory(t *testing.T) {
	var got orderHistoryRecord
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/orders" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	cs := &checkoutService{orderHistorySvcAddr: strings.TrimPrefix(srv.URL, "http://")}
	req := &pb.PlaceOrderRequest{UserId: "u1", Email: "a@b.c"}
	order := &pb.OrderResult{
		OrderId:            "o1",
		ShippingTrackingId: "t1",
		ShippingCost:       &pb.Money{CurrencyCode: "USD", Units: 5},
		ShippingAddress:    &pb.Address{City: "Seattle", ZipCode: 98101},
		Items: []*pb.OrderItem{{
			Item: &pb.CartItem{ProductId: "p1", Quantity: 2},
			Cost: &pb.Money{CurrencyCode: "USD", Units: 10, Nanos: 500000000},
		}},
	}
	total := &pb.Money{CurrencyCode: "USD", Units: 26}

	if err := cs.recordOrderHistory(context.Background(), req, order, total); err != nil {
		t.Fatal(err)
	}
	if got.OrderID != "o1" || got.UserID != "u1" || got.Total.Units != 26 || got.ShippingAddress.City != "Seattle" ||
		len(got.Items) != 1 || got.Items[0].ProductID != "p1" || got.Items[0].Cost.Nanos != 500000000 {
		t.Fatalf("unexpected record: %+v", got)
	}
}

func TestRecordOrderHistoryErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "database not ready", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	cs := &checkoutService{orderHistorySvcAddr: strings.TrimPrefix(srv.URL, "http://")}
	err := cs.recordOrderHistory(context.Background(), &pb.PlaceOrderRequest{}, &pb.OrderResult{}, &pb.Money{})
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected 503 error, got %v", err)
	}

	if err := (&checkoutService{}).recordOrderHistory(context.Background(), nil, nil, nil); err != nil {
		t.Fatalf("unset address should be a no-op, got %v", err)
	}
}

func TestRecordOrderHistoryTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	orig := orderHistoryTimeout
	orderHistoryTimeout = 50 * time.Millisecond
	defer func() { orderHistoryTimeout = orig }()

	cs := &checkoutService{orderHistorySvcAddr: strings.TrimPrefix(srv.URL, "http://")}
	start := time.Now()
	err := cs.recordOrderHistory(context.Background(), &pb.PlaceOrderRequest{}, &pb.OrderResult{}, &pb.Money{})
	if err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("call took %v, timeout not applied", elapsed)
	}
}
