// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/store"
)

func TestEnhancementsBugFixesAndVersion(t *testing.T) {
	cfg := config.DefaultServerConfig().Server
	cfg.Addr = "127.0.0.1:0"
	srv, err := New(Options{Config: cfg, SoftwareVersion: "2.3.4"})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	h := srv.Handler()

	// Verify routeTemplate no longer double-prefixes HTTP method.
	req := httptest.NewRequest(http.MethodGet, "/v1/runs/abc123", nil)
	if got := routeTemplate(req); got != "/v1/runs/{id}" {
		t.Fatalf("routeTemplate(/v1/runs/abc123) = %q, want %q", got, "/v1/runs/{id}")
	}
	reqReport := httptest.NewRequest(http.MethodGet, "/v1/runs/abc123/report", nil)
	if got := routeTemplate(reqReport); got != "/v1/runs/{id}/report" {
		t.Fatalf("routeTemplate(/v1/runs/abc123/report) = %q, want %q", got, "/v1/runs/{id}/report")
	}
	reqCompare := httptest.NewRequest(http.MethodGet, "/v1/runs/compare?ids=a,b", nil)
	if got := routeTemplate(reqCompare); got != "/v1/runs/compare" {
		t.Fatalf("routeTemplate(/v1/runs/compare) = %q, want %q", got, "/v1/runs/compare")
	}
	reqValidate := httptest.NewRequest(http.MethodGet, "/v1/imports/d1/validate", nil)
	if got := routeTemplate(reqValidate); got != "/v1/imports/{id}/validate" {
		t.Fatalf("routeTemplate(/v1/imports/d1/validate) = %q, want %q", got, "/v1/imports/{id}/validate")
	}

	// Verify /v1/risk/var error message mentions monte_carlo.
	varReq := httptest.NewRequest(http.MethodPost, "/v1/risk/var", bytes.NewBufferString(`{
		"method": "unknown",
		"returns": [0.01, -0.02, 0.01],
		"confidence_levels": [0.95],
		"horizon_days": 1,
		"portfolio_value": 1000
	}`))
	varReq.Header.Set("Content-Type", "application/json")
	varRec := httptest.NewRecorder()
	h.ServeHTTP(varRec, varReq)
	if varRec.Code != http.StatusBadRequest || !strings.Contains(varRec.Body.String(), "monte_carlo") {
		t.Fatalf("expected 400 mentioning monte_carlo, got %d body=%s", varRec.Code, varRec.Body.String())
	}

	// Verify SoftwareVersion propagates into DCF report metadata.
	valBody := `{
		"ticker": "VER",
		"inputs": {
			"currency": "USD",
			"base_revenue": 1000,
			"cash_flow": "fcff",
			"tax_rate": 0.21,
			"discount_rate": 0.09,
			"debt": 100,
			"cash": 50,
			"diluted_shares": 100,
			"config": {
				"forecast_years": 3,
				"mid_year_convention": true,
				"drivers": {
					"revenue_growth": {"constant": 0.05},
					"ebit_margin": {"constant": 0.20},
					"da_to_sales": {"constant": 0.03},
					"capex_to_sales": {"constant": 0.04},
					"nwc_to_sales": {"constant": 0.01}
				},
				"terminal": {"method": "gordon", "growth": 0.025}
			}
		}
	}`
	valReq := httptest.NewRequest(http.MethodPost, "/v1/valuations", bytes.NewBufferString(valBody))
	valReq.Header.Set("Content-Type", "application/json")
	valRec := httptest.NewRecorder()
	h.ServeHTTP(valRec, valReq)
	if valRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/valuations: status=%d body=%s", valRec.Code, valRec.Body.String())
	}
	var resp struct {
		Report struct {
			Metadata struct {
				SoftwareVersion string `json:"software_version"`
			} `json:"metadata"`
		} `json:"report"`
	}
	if err := json.Unmarshal(valRec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode valuation response: %v", err)
	}
	if resp.Report.Metadata.SoftwareVersion != "2.3.4" {
		t.Fatalf("got software_version=%q, want 2.3.4", resp.Report.Metadata.SoftwareVersion)
	}
}

func TestEnhancementEndpoints(t *testing.T) {
	dir := t.TempDir()
	srv := newTestServer(t, dir, false)
	defer srv.Shutdown(context.Background())
	h := srv.Handler()

	postJSON := func(path, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. POST /v1/risk/attribution
	attrRec := postJSON("/v1/risk/attribution", "key-alice", `{
		"mode": "both",
		"tickers": ["A", "B"],
		"weights": [0.6, 0.4],
		"means": [0.0005, 0.0003],
		"covariance": [[0.0004, 0.0001], [0.0001, 0.0009]],
		"confidence_level": 0.95,
		"horizon_days": 1,
		"portfolio_value": 100000,
		"trading_days": 252
	}`)
	if attrRec.Code != http.StatusOK || !strings.Contains(attrRec.Body.String(), `"volatility"`) || !strings.Contains(attrRec.Body.String(), `"var"`) || !strings.Contains(attrRec.Body.String(), `"es"`) {
		t.Fatalf("POST /v1/risk/attribution: status=%d body=%s", attrRec.Code, attrRec.Body.String())
	}

	// 2. POST /v1/portfolio/rebalance
	rebalRec := postJSON("/v1/portfolio/rebalance", "key-alice", `{
		"tickers": ["A", "B"],
		"target_weights": [0.5, 0.5],
		"returns": {
			"A": {"kind": "simple", "points": [{"date": "2024-01-02", "value": 0.02}, {"date": "2024-01-03", "value": -0.01}, {"date": "2024-01-04", "value": 0.03}]},
			"B": {"kind": "simple", "points": [{"date": "2024-01-02", "value": -0.01}, {"date": "2024-01-03", "value": 0.02}, {"date": "2024-01-04", "value": 0.01}]}
		},
		"schedule": {
			"rebalance_dates": ["2024-01-03"],
			"transaction_cost_bps": 10,
			"initial_value": 10000
		}
	}`)
	if rebalRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/portfolio/rebalance: status=%d body=%s", rebalRec.Code, rebalRec.Body.String())
	}

	// 3. POST /v1/data/validate
	valDataRec := postJSON("/v1/data/validate", "key-alice", `{
		"kind": "prices",
		"source": "inline-test",
		"prices": [
			{"date": "2024-01-02", "open": 100, "high": 101, "low": 99, "close": 100, "adj_close": 100, "volume": 1000},
			{"date": "2024-01-03", "open": 100, "high": 102, "low": 99, "close": 101, "adj_close": 101, "volume": 1100}
		]
	}`)
	if valDataRec.Code != http.StatusOK || !strings.Contains(valDataRec.Body.String(), `"has_errors":false`) {
		t.Fatalf("POST /v1/data/validate: status=%d body=%s", valDataRec.Code, valDataRec.Body.String())
	}

	baseDCF := `{
		"currency": "USD",
		"base_revenue": 1000,
		"cash_flow": "fcff",
		"tax_rate": 0.21,
		"discount_rate": 0.09,
		"debt": 200,
		"cash": 100,
		"diluted_shares": 100,
		"config": {
			"forecast_years": 3,
			"mid_year_convention": true,
			"drivers": {
				"revenue_growth": {"constant": 0.05},
				"ebit_margin": {"constant": 0.20},
				"da_to_sales": {"constant": 0.03},
				"capex_to_sales": {"constant": 0.04},
				"nwc_to_sales": {"constant": 0.01}
			},
			"terminal": {"method": "gordon", "growth": 0.025}
		}
	}`

	// 4. POST /v1/valuations/tornado
	torRec := postJSON("/v1/valuations/tornado", "key-alice", `{
		"inputs": `+baseDCF+`,
		"assumptions": ["discount_rate", "terminal_growth", "ebit_margin"],
		"flex": 0.1
	}`)
	if torRec.Code != http.StatusOK || !strings.Contains(torRec.Body.String(), `"base_per_share"`) {
		t.Fatalf("POST /v1/valuations/tornado: status=%d body=%s", torRec.Code, torRec.Body.String())
	}

	// 5. POST /v1/valuations/scenarios
	scenRec := postJSON("/v1/valuations/scenarios", "key-alice", `{
		"inputs": `+baseDCF+`,
		"scenarios": [
			{"name": "bear", "weight": 0.25, "assumptions": {"discount_rate": 0.10}},
			{"name": "base", "weight": 0.50, "assumptions": {"discount_rate": 0.09}},
			{"name": "bull", "weight": 0.25, "assumptions": {"discount_rate": 0.08}}
		]
	}`)
	if scenRec.Code != http.StatusOK || !strings.Contains(scenRec.Body.String(), `"expected_per_share"`) {
		t.Fatalf("POST /v1/valuations/scenarios: status=%d body=%s", scenRec.Code, scenRec.Body.String())
	}

	// 6. POST /v1/valuations/ddm (gordon, two_stage, h_model, residual_income)
	ddmRec := postJSON("/v1/valuations/ddm", "key-alice", `{
		"model": "gordon",
		"ddm": {
			"Currency": "USD",
			"D0": 2.0,
			"RequiredReturn": 0.10,
			"TerminalGrowth": 0.03,
			"DilutedShares": 100
		}
	}`)
	if ddmRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/valuations/ddm (gordon): status=%d body=%s", ddmRec.Code, ddmRec.Body.String())
	}

	// 7. POST /v1/valuations/football-field
	ffRec := postJSON("/v1/valuations/football-field", "key-alice", `{
		"methods": [
			{"method": "DCF", "status": "available", "low": 10, "base": 12, "high": 14, "range_meaning": "WACC +/-1%", "currency": "USD"}
		],
		"market": {"price": 11, "currency": "USD", "date": "2024-01-02"}
	}`)
	if ffRec.Code != http.StatusOK || !strings.Contains(ffRec.Body.String(), `"DCF"`) {
		t.Fatalf("POST /v1/valuations/football-field: status=%d body=%s", ffRec.Code, ffRec.Body.String())
	}

	// 8. POST /v1/valuations/monte-carlo
	mcRec := postJSON("/v1/valuations/monte-carlo", "key-alice", `{
		"DCF": `+baseDCF+`,
		"Config": {
			"simulations": 200,
			"distributions": {
				"discount_rate": {"dist": "normal", "mean": 0.09, "sd": 0.005}
			}
		},
		"Seed": 42
	}`)
	if mcRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/valuations/monte-carlo: status=%d body=%s", mcRec.Code, mcRec.Body.String())
	}

	// 9. GET /v1/runs filtering and compare
	for _, ticker := range []string{"AAPL", "MSFT"} {
		r := postJSON("/v1/valuations", "key-alice", `{"ticker":"`+ticker+`","async":true,"inputs":`+baseDCF+`}`)
		if r.Code != http.StatusAccepted {
			t.Fatalf("async valuation %s failed: %d %s", ticker, r.Code, r.Body.String())
		}
	}
	var runIDs []string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		listReq := httptest.NewRequest(http.MethodGet, "/v1/runs?status=succeeded", nil)
		listReq.Header.Set("X-API-Key", "key-alice")
		listRec := httptest.NewRecorder()
		h.ServeHTTP(listRec, listReq)
		var out struct {
			Runs []struct {
				RunID  string `json:"run_id"`
				Ticker string `json:"ticker"`
			} `json:"runs"`
		}
		if err := json.Unmarshal(listRec.Body.Bytes(), &out); err == nil && len(out.Runs) >= 2 {
			runIDs = []string{out.Runs[0].RunID, out.Runs[1].RunID}
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(runIDs) < 2 {
		t.Fatalf("expected at least 2 succeeded runs")
	}

	// Filter by ticker and limit
	fltReq := httptest.NewRequest(http.MethodGet, "/v1/runs?ticker=AAPL&limit=1", nil)
	fltReq.Header.Set("X-API-Key", "key-alice")
	fltRec := httptest.NewRecorder()
	h.ServeHTTP(fltRec, fltReq)
	if fltRec.Code != http.StatusOK || !strings.Contains(fltRec.Body.String(), "AAPL") || strings.Contains(fltRec.Body.String(), "MSFT") {
		t.Fatalf("GET /v1/runs?ticker=AAPL&limit=1 failed: %d %s", fltRec.Code, fltRec.Body.String())
	}

	// Compare runs
	cmpReq := httptest.NewRequest(http.MethodGet, "/v1/runs/compare?ids="+runIDs[0]+","+runIDs[1], nil)
	cmpReq.Header.Set("X-API-Key", "key-alice")
	cmpRec := httptest.NewRecorder()
	h.ServeHTTP(cmpRec, cmpReq)
	if cmpRec.Code != http.StatusOK || !strings.Contains(cmpRec.Body.String(), `"deltas"`) || !strings.Contains(cmpRec.Body.String(), `"config_hash"`) {
		t.Fatalf("GET /v1/runs/compare failed: %d %s", cmpRec.Code, cmpRec.Body.String())
	}

	// 10. Dataset validate + backtest dataset_id + listImports limit
	prices := []fin.PricePoint{
		{Date: "2024-01-02", Open: 100, High: 101, Low: 99, Close: 100, AdjClose: 100, Volume: 1000},
		{Date: "2024-01-03", Open: 100, High: 103, Low: 99, Close: 102, AdjClose: 102, Volume: 1100},
		{Date: "2024-01-04", Open: 102, High: 104, Low: 100, Close: 101, AdjClose: 101, Volume: 1200},
		{Date: "2024-01-05", Open: 101, High: 105, Low: 100, Close: 104, AdjClose: 104, Volume: 1300},
		{Date: "2024-01-08", Open: 104, High: 106, Low: 102, Close: 103, AdjClose: 103, Volume: 1150},
		{Date: "2024-01-09", Open: 103, High: 105, Low: 101, Close: 102, AdjClose: 102, Volume: 1050},
		{Date: "2024-01-10", Open: 102, High: 107, Low: 101, Close: 106, AdjClose: 106, Volume: 1400},
		{Date: "2024-01-11", Open: 106, High: 108, Low: 104, Close: 105, AdjClose: 105, Volume: 1250},
	}
	for _, id := range []string{"data_bt1", "data_bt2"} {
		if err := srv.store.PutDataset(context.Background(), store.DatasetRecord{
			ID:      id,
			Name:    id + ".csv",
			Kind:    "prices",
			Ticker:  "BT",
			OrgID:   "org-a",
			OwnerID: "alice",
			Rows:    len(prices),
			Prices:  prices,
		}); err != nil {
			t.Fatalf("PutDataset %s: %v", id, err)
		}
	}

	valImpReq := httptest.NewRequest(http.MethodGet, "/v1/imports/data_bt1/validate", nil)
	valImpReq.Header.Set("X-API-Key", "key-alice")
	valImpRec := httptest.NewRecorder()
	h.ServeHTTP(valImpRec, valImpReq)
	if valImpRec.Code != http.StatusOK || !strings.Contains(valImpRec.Body.String(), `"dataset_id":"data_bt1"`) {
		t.Fatalf("GET /v1/imports/data_bt1/validate failed: %d %s", valImpRec.Code, valImpRec.Body.String())
	}

	limImpReq := httptest.NewRequest(http.MethodGet, "/v1/imports?limit=1", nil)
	limImpReq.Header.Set("X-API-Key", "key-alice")
	limImpRec := httptest.NewRecorder()
	h.ServeHTTP(limImpRec, limImpReq)
	var impOut struct {
		Datasets []map[string]any `json:"datasets"`
	}
	if limImpRec.Code != http.StatusOK || json.Unmarshal(limImpRec.Body.Bytes(), &impOut) != nil || len(impOut.Datasets) != 1 {
		t.Fatalf("GET /v1/imports?limit=1 failed: %d %s", limImpRec.Code, limImpRec.Body.String())
	}

	btRec := postJSON("/v1/risk/backtest", "key-alice", `{
		"dataset_id": "data_bt1",
		"estimation_window": 3,
		"confidence_level": 0.95,
		"method": "historical"
	}`)
	if btRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/risk/backtest with dataset_id failed: %d %s", btRec.Code, btRec.Body.String())
	}
}
