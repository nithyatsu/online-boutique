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

// orderhistoryservice records completed orders in PostgreSQL and serves a
// shopper's past orders over a small HTTP/JSON API:
//
//	POST /orders             record an order (called by checkoutservice)
//	GET  /orders?user_id=ID  list a shopper's orders, newest first (called by frontend)
//	GET  /_healthz           liveness probe
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultPort      = "8080"
	defaultListLimit = 50
	maxListLimit     = 200
	maxBodyBytes     = 1 << 20
)

var logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))

func main() {
	port := envOr("PORT", defaultPort)

	dsn, err := postgresURL()
	if err != nil {
		logger.Error("invalid database configuration", "error", err)
		os.Exit(1)
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		logger.Error("failed to create database pool", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	svc := &server{store: &pgStore{pool: pool}}
	go svc.initStore(context.Background())

	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", svc.recordOrder)
	mux.HandleFunc("GET /orders", svc.listOrders)
	mux.HandleFunc("GET /_healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") })

	logger.Info("starting orderhistoryservice", "port", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

// postgresURL builds a connection URL from discrete settings so that the
// credentials are escaped correctly.
func postgresURL() (string, error) {
	host := os.Getenv("POSTGRES_HOST")
	db := os.Getenv("POSTGRES_DB")
	user := os.Getenv("POSTGRES_USER")
	if host == "" || db == "" || user == "" {
		return "", errors.New("POSTGRES_HOST, POSTGRES_DB and POSTGRES_USER must be set")
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, os.Getenv("POSTGRES_PASSWORD")),
		Host:     fmt.Sprintf("%s:%s", host, envOr("POSTGRES_PORT", "5432")),
		Path:     "/" + db,
		RawQuery: url.Values{"sslmode": {envOr("POSTGRES_SSLMODE", "prefer")}}.Encode(),
	}
	return u.String(), nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

type store interface {
	init(ctx context.Context) error
	insert(ctx context.Context, o Order) error
	listByUser(ctx context.Context, userID string, limit int) ([]Order, error)
}

type server struct {
	store store
	ready atomic.Bool
}

// initStore retries schema creation until the database is reachable, so the
// service can start before its database is ready.
func (s *server) initStore(ctx context.Context) {
	delay := time.Second
	for {
		if err := s.store.init(ctx); err != nil {
			logger.Warn("database not ready, retrying", "error", err, "retry_in", delay.String())
			time.Sleep(delay)
			if delay < 30*time.Second {
				delay *= 2
			}
			continue
		}
		s.ready.Store(true)
		logger.Info("database schema ready")
		return
	}
}

func (s *server) recordOrder(w http.ResponseWriter, r *http.Request) {
	if !s.ready.Load() {
		http.Error(w, "database not ready", http.StatusServiceUnavailable)
		return
	}
	var o Order
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err := dec.Decode(&o); err != nil {
		http.Error(w, "invalid order payload: "+err.Error(), http.StatusBadRequest)
		return
	}
	if o.OrderID == "" || o.UserID == "" {
		http.Error(w, "order_id and user_id are required", http.StatusBadRequest)
		return
	}
	if o.CreatedAt.IsZero() {
		o.CreatedAt = time.Now().UTC()
	}
	if err := s.store.insert(r.Context(), o); err != nil {
		logger.Error("failed to record order", "order_id", o.OrderID, "error", err)
		http.Error(w, "failed to record order", http.StatusInternalServerError)
		return
	}
	logger.Info("order recorded", "order_id", o.OrderID, "user_id", o.UserID)
	w.WriteHeader(http.StatusCreated)
}

func (s *server) listOrders(w http.ResponseWriter, r *http.Request) {
	if !s.ready.Load() {
		http.Error(w, "database not ready", http.StatusServiceUnavailable)
		return
	}
	userID := r.URL.Query().Get("user_id")
	if userID == "" {
		http.Error(w, "user_id is required", http.StatusBadRequest)
		return
	}
	limit := defaultListLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			http.Error(w, "limit must be a positive integer", http.StatusBadRequest)
			return
		}
		limit = min(n, maxListLimit)
	}
	orders, err := s.store.listByUser(r.Context(), userID, limit)
	if err != nil {
		logger.Error("failed to list orders", "user_id", userID, "error", err)
		http.Error(w, "failed to list orders", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ListOrdersResponse{Orders: orders})
}
