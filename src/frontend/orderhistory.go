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
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"

	pb "github.com/GoogleCloudPlatform/microservices-demo/src/frontend/genproto"
)

var orderHistoryClient = &http.Client{Timeout: 5 * time.Second}

type orderHistoryMoney struct {
	CurrencyCode string `json:"currency_code"`
	Units        int64  `json:"units"`
	Nanos        int32  `json:"nanos"`
}

func (m orderHistoryMoney) toProto() *pb.Money {
	return &pb.Money{CurrencyCode: m.CurrencyCode, Units: m.Units, Nanos: m.Nanos}
}

type orderHistoryOrder struct {
	OrderID            string            `json:"order_id"`
	ShippingTrackingID string            `json:"shipping_tracking_id"`
	ShippingCost       orderHistoryMoney `json:"shipping_cost"`
	ShippingAddress    struct {
		StreetAddress string `json:"street_address"`
		City          string `json:"city"`
		State         string `json:"state"`
		Country       string `json:"country"`
		ZipCode       int32  `json:"zip_code"`
	} `json:"shipping_address"`
	Total orderHistoryMoney `json:"total"`
	Items []struct {
		ProductID string            `json:"product_id"`
		Quantity  int32             `json:"quantity"`
		Cost      orderHistoryMoney `json:"cost"`
	} `json:"items"`
	CreatedAt time.Time `json:"created_at"`
}

type pastOrderItemView struct {
	ProductID string
	Product   *pb.Product
	Quantity  int32
	Cost      *pb.Money
}

type pastOrderView struct {
	OrderID            string
	ShippingTrackingID string
	PlacedAt           string
	ShippingAddress    string
	ShippingCost       *pb.Money
	Total              *pb.Money
	Items              []pastOrderItemView
}

func (fe *frontendServer) getOrderHistory(ctx context.Context, userID string) ([]orderHistoryOrder, error) {
	u := url.URL{
		Scheme:   "http",
		Host:     fe.orderHistorySvcAddr,
		Path:     "/orders",
		RawQuery: url.Values{"user_id": {userID}}.Encode(),
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := orderHistoryClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("order history service returned %s: %s", resp.Status, msg)
	}
	var out struct {
		Orders []orderHistoryOrder `json:"orders"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, errors.Wrap(err, "failed to decode order history")
	}
	return out.Orders, nil
}

func (fe *frontendServer) orderHistoryHandler(w http.ResponseWriter, r *http.Request) {
	log := r.Context().Value(ctxKeyLog{}).(logrus.FieldLogger)

	currencies, err := fe.getCurrencies(r.Context())
	if err != nil {
		renderHTTPError(log, r, w, errors.Wrap(err, "could not retrieve currencies"), http.StatusInternalServerError)
		return
	}
	cart, err := fe.getCart(r.Context(), sessionID(r))
	if err != nil {
		renderHTTPError(log, r, w, errors.Wrap(err, "could not retrieve cart"), http.StatusInternalServerError)
		return
	}

	var (
		views       []pastOrderView
		unavailable bool
	)
	if fe.orderHistorySvcAddr == "" {
		unavailable = true
	} else if orders, err := fe.getOrderHistory(r.Context(), sessionID(r)); err != nil {
		log.WithField("error", err).Warn("failed to retrieve order history")
		unavailable = true
	} else {
		views = fe.buildPastOrderViews(r.Context(), log, orders)
	}

	if err := templates.ExecuteTemplate(w, "orderhistory", injectCommonTemplateData(r, map[string]interface{}{
		"show_currency": false,
		"currencies":    currencies,
		"cart_size":     cartSize(cart),
		"orders":        views,
		"unavailable":   unavailable,
	})); err != nil {
		log.Println(err)
	}
}

// buildPastOrderViews resolves product details for display. Products that can
// no longer be found are still listed by ID.
func (fe *frontendServer) buildPastOrderViews(ctx context.Context, log logrus.FieldLogger, orders []orderHistoryOrder) []pastOrderView {
	products := map[string]*pb.Product{}
	views := make([]pastOrderView, 0, len(orders))
	for _, o := range orders {
		a := o.ShippingAddress
		v := pastOrderView{
			OrderID:            o.OrderID,
			ShippingTrackingID: o.ShippingTrackingID,
			PlacedAt:           o.CreatedAt.UTC().Format("Jan 2, 2006 15:04 MST"),
			ShippingAddress:    fmt.Sprintf("%s, %s, %s %d, %s", a.StreetAddress, a.City, a.State, a.ZipCode, a.Country),
			ShippingCost:       o.ShippingCost.toProto(),
			Total:              o.Total.toProto(),
		}
		for _, it := range o.Items {
			p, seen := products[it.ProductID]
			if !seen {
				var err error
				if p, err = fe.getProduct(ctx, it.ProductID); err != nil {
					log.WithField("error", err).WithField("product_id", it.ProductID).Warn("failed to look up product for order history")
					p = nil
				}
				products[it.ProductID] = p
			}
			v.Items = append(v.Items, pastOrderItemView{
				ProductID: it.ProductID,
				Product:   p,
				Quantity:  it.Quantity,
				Cost:      it.Cost.toProto(),
			})
		}
		views = append(views, v)
	}
	return views
}
