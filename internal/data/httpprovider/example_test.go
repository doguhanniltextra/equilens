// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package httpprovider_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/equilens/equilens/internal/data/httpprovider"
)

func ExampleProvider_Prices() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[
			{"date":"2026-01-02","open":10,"high":12,"low":9,"close":11,"adj_close":11,"volume":100}
		]`)
	}))
	defer srv.Close()

	p, err := httpprovider.New(httpprovider.Config{
		EndpointBuilder: httpprovider.TemplateEndpoints{
			Prices: srv.URL + "/prices/{symbol}?from={from}&to={to}",
		}.EndpointFunc(),
		Auth: httpprovider.BearerTokenAuth("demo-token"),
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	pts, err := p.Prices(context.Background(), "SYNTH", from, to)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%s close=%.1f\n", pts[0].Date, pts[0].Close)
	// Output: 2026-01-02 close=11.0
}
