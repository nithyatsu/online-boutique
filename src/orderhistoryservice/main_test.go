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
)

type memStore struct{ orders []Order }

func (m *memStore) init(context.Context) error { return nil }

func (m *memStore) insert(_ context.Context, o Order) error {
	m.orders = append(m.orders, o)
	return nil
}

func (m *memStore) listByUser(_ context.Context, userID string, limit int) ([]Order, error) {
	out := []Order{}
	for i := len(m.orders) - 1; i >= 0 && len(out) < limit; i-- {
		if m.orders[i].UserID == userID {
			out = append(out, m.orders[i])
		}
	}
	return out, nil
}

func newTestServer() *server {
	s := &server{store: &memStore{}}
	s.ready.Store(true)
	return s
}

func TestRecordAndListOrders(t *testing.T) {
	s := newTestServer()
	for _, body := range []string{
		`{"order_id":"o1","user_id":"u1","total":{"currency_code":"USD","units":10},"items":[{"product_id":"p1","quantity":2}]}`,
		`{"order_id":"o2","user_id":"u2"}`,
		`{"order_id":"o3","user_id":"u1"}`,
	} {
		rec := httptest.NewRecorder()
		s.recordOrder(rec, httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body)))
		if rec.Code != http.StatusCreated {
			t.Fatalf("record %s: got %d: %s", body, rec.Code, rec.Body)
		}
	}

	rec := httptest.NewRecorder()
	s.listOrders(rec, httptest.NewRequest(http.MethodGet, "/orders?user_id=u1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: got %d", rec.Code)
	}
	var resp ListOrdersResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Orders) != 2 || resp.Orders[0].OrderID != "o3" || resp.Orders[1].OrderID != "o1" {
		t.Fatalf("unexpected orders: %+v", resp.Orders)
	}
	if resp.Orders[0].CreatedAt.IsZero() {
		t.Fatal("created_at should default to now")
	}
}

func TestValidation(t *testing.T) {
	s := newTestServer()
	cases := []struct {
		name string
		do   func(*httptest.ResponseRecorder)
		want int
	}{
		{"missing ids", func(w *httptest.ResponseRecorder) {
			s.recordOrder(w, httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{}`)))
		}, http.StatusBadRequest},
		{"bad json", func(w *httptest.ResponseRecorder) {
			s.recordOrder(w, httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{`)))
		}, http.StatusBadRequest},
		{"missing user", func(w *httptest.ResponseRecorder) {
			s.listOrders(w, httptest.NewRequest(http.MethodGet, "/orders", nil))
		}, http.StatusBadRequest},
		{"bad limit", func(w *httptest.ResponseRecorder) {
			s.listOrders(w, httptest.NewRequest(http.MethodGet, "/orders?user_id=u&limit=x", nil))
		}, http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		c.do(rec)
		if rec.Code != c.want {
			t.Errorf("%s: got %d want %d", c.name, rec.Code, c.want)
		}
	}
}

func TestNotReady(t *testing.T) {
	s := &server{store: &memStore{}}
	rec := httptest.NewRecorder()
	s.listOrders(rec, httptest.NewRequest(http.MethodGet, "/orders?user_id=u", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestPostgresURLEscapesCredentials(t *testing.T) {
	t.Setenv("POSTGRES_HOST", "db.example.com")
	t.Setenv("POSTGRES_DB", "orderhistory")
	t.Setenv("POSTGRES_USER", "myadmin")
	t.Setenv("POSTGRES_PASSWORD", "p@ss/w:rd")
	t.Setenv("POSTGRES_SSLMODE", "require")
	got, err := postgresURL()
	if err != nil {
		t.Fatal(err)
	}
	want := "postgres://myadmin:p%40ss%2Fw%3Ard@db.example.com:5432/orderhistory?sslmode=require"
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}
