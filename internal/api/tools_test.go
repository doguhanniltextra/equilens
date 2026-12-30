// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/equilens/equilens/internal/config"
)

func TestQuickToolsEndpoints(t *testing.T) {
	cfg := config.DefaultServerConfig().Server
	cfg.Addr = "127.0.0.1:0"
	srv, err := New(Options{Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	cases := []struct {
		name string
		path string
		body string
		want int
	}{
		{
			name: "multiples ok",
			path: "/v1/valuations/multiples",
			body: `{"currency":"TRY","ticker":"ACME","current_price":100,"eps":10,"pe_peers":[{"label":"S","multiple":14}]}`,
			want: http.StatusOK,
		},
		{
			name: "dividend income ok",
			path: "/v1/valuations/dividend-income",
			body: `{"currency":"TRY","shares":100,"current_price":50,"dividend_per_share":2.5,"growth_rate":0.05,"tax_rate":0.1,"years":5}`,
			want: http.StatusOK,
		},
		{
			name: "portfolio pnl ok",
			path: "/v1/portfolio/pnl",
			body: `{"base_currency":"TRY","positions":[{"ticker":"ACME","currency":"TRY","quantity":10,"buy_price":100,"commission":5,"current_price":120}]}`,
			want: http.StatusOK,
		},
		{
			name: "portfolio pnl mixed currency rejected",
			path: "/v1/portfolio/pnl",
			body: `{"base_currency":"TRY","positions":[{"ticker":"ACME","currency":"USD","quantity":1,"buy_price":10,"current_price":12}]}`,
			want: http.StatusUnprocessableEntity,
		},
		{
			name: "dividend invalid price rejected",
			path: "/v1/valuations/dividend-income",
			body: `{"currency":"TRY","shares":10,"current_price":0,"dividend_per_share":1}`,
			want: http.StatusUnprocessableEntity,
		},
		{
			name: "concentration ok",
			path: "/v1/portfolio/concentration",
			body: `{"positions":[{"ticker":"ACME","weight":0.6},{"ticker":"BETA","weight":0.4}]}`,
			want: http.StatusOK,
		},
		{
			name: "real return ok",
			path: "/v1/tools/real-return",
			body: `{"nominal_return":0.4,"benchmarks":[{"label":"Inflation","rate":0.45}]}`,
			want: http.StatusOK,
		},
		{
			name: "compound interest ok",
			path: "/v1/tools/compound-interest",
			body: `{"currency":"TRY","initial_amount":10000,"monthly_contribution":1000,"annual_return":0.12,"years":5,"inflation_rate":0.08}`,
			want: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status=%d want %d body=%s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
