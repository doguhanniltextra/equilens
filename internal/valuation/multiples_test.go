// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"math"
	"strings"
	"testing"

	"github.com/equilens/equilens/internal/config"
)

func TestRelativeValuationAllMultiplesTrailingAndForward(t *testing.T) {
	peer := PeerValuationData{Ticker: "PEER", Currency: "USD", Price: 20, Shares: 10, Debt: 50, Cash: 10, MinorityInterest: 5, PreferredEquity: 5,
		Trailing: FinancialMetrics{Revenue: 100, EBITDA: 20, EBIT: 10, NetIncome: 10, BookValue: 50},
		Forward:  FinancialMetrics{Revenue: 200, EBITDA: 25, EBIT: 15, NetIncome: 20, BookValue: 100}}
	types := []config.MultipleType{config.MultiplePE, config.MultiplePB, config.MultipleEVEBITDA, config.MultipleEVEBIT, config.MultipleEVSales}
	target := FinancialMetrics{Revenue: 100, EBITDA: 20, EBIT: 10, NetIncome: 10, BookValue: 50}
	in := RelativeInputs{Currency: "USD", Target: target, TargetShares: 10, TargetDebt: 30, TargetCash: 10, Peers: []PeerValuationData{peer}, Multiples: types}
	got, err := CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	wantTrailing := []float64{20, 4, 12.5, 25, 2.5}
	wantPrices := []float64{20, 20, 23, 23, 23}
	for i, want := range wantTrailing {
		r := got.Results[i]
		if r.Type != types[i] || r.Status != "ok" || r.PeerCount != 1 || r.SelectedMultiple == nil || math.Abs(*r.SelectedMultiple-want) > 1e-10 || r.P25 == nil || r.P50 == nil || r.P75 == nil || math.Abs(*r.P25-wantPrices[i]) > 1e-10 || math.Abs(*r.P50-wantPrices[i]) > 1e-10 || math.Abs(*r.P75-wantPrices[i]) > 1e-10 {
			t.Fatalf("trailing multiple %s: %+v", types[i], r)
		}
	}
	in.Forward = true
	in.TargetForward = FinancialMetrics{Revenue: 200, EBITDA: 25, EBIT: 15, NetIncome: 20, BookValue: 100}
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	wantForward := []float64{10, 2, 10, 250.0 / 15, 1.25}
	for i, want := range wantForward {
		if got.Results[i].SelectedMultiple == nil || math.Abs(*got.Results[i].SelectedMultiple-want) > 1e-10 || got.Results[i].P50 == nil || math.Abs(*got.Results[i].P50-wantPrices[i]) > 1e-10 {
			t.Fatalf("forward multiple %s: %+v", types[i], got.Results[i])
		}
	}
}

func TestRelativeValuationExclusionReasonsAndUnavailableTarget(t *testing.T) {
	base := PeerValuationData{Ticker: "good", Currency: "USD", Price: 20, Shares: 10, Trailing: FinancialMetrics{NetIncome: 10, BookValue: 10, Revenue: 10, EBITDA: 10, EBIT: 10}}
	zero := base
	zero.Ticker = "zero"
	zero.Trailing = FinancialMetrics{}
	negativeEV := base
	negativeEV.Ticker = "negative_ev"
	negativeEV.Cash = 300
	target := FinancialMetrics{NetIncome: 10, BookValue: 10, Revenue: 10, EBITDA: 10, EBIT: 10}
	in := RelativeInputs{Currency: "USD", Target: target, TargetShares: 10, Peers: []PeerValuationData{base, zero}, Multiples: []config.MultipleType{config.MultiplePE, config.MultiplePB, config.MultipleEVEBITDA, config.MultipleEVEBIT, config.MultipleEVSales}}
	got, err := CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Results {
		if r.PeerCount != 1 || len(r.Excluded) != 1 || r.Excluded[0].Ticker != "zero" || r.Excluded[0].Reason != "non-positive denominator" {
			t.Fatalf("denominator exclusion for %s: %+v", r.Type, r)
		}
	}
	in.Peers = []PeerValuationData{negativeEV}
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Results {
		if r.Type == config.MultiplePE || r.Type == config.MultiplePB {
			if r.PeerCount != 1 {
				t.Fatalf("equity multiple should retain peer: %+v", r)
			}
		} else if r.PeerCount != 0 || r.Excluded[0].Reason != "non-positive equity/enterprise value" {
			t.Fatalf("EV multiple should exclude negative EV: %+v", r)
		}
	}
	in.Target.NetIncome = 0
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	pe := got.Results[0]
	if pe.Status != "unavailable" || pe.P25 != nil || pe.P50 != nil || pe.P75 != nil || pe.Reason != "target denominator is non-positive" {
		t.Fatalf("invalid target denominator should be unavailable: %+v", pe)
	}
}

func TestRelativeValuationWinsorizationAndRegressionRules(t *testing.T) {
	peers := []PeerValuationData{}
	for i, ni := range []float64{100, 200.0 / 3, 50, 2} {
		peers = append(peers, PeerValuationData{Ticker: string(rune('A' + i)), Currency: "USD", Price: 20, Shares: 10, Trailing: FinancialMetrics{NetIncome: ni}, Growth: float64(i+1) / 100})
	}
	in := RelativeInputs{Currency: "USD", Target: FinancialMetrics{NetIncome: 10}, TargetShares: 10, Peers: peers, Multiples: []config.MultipleType{config.MultiplePE}, WinsorizeProportion: .25}
	got, err := CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	r := got.Results[0]
	if !r.Winsorized || len(r.PeerValues) != 4 || math.Abs(r.PeerValues[0]-2.75) > 1e-10 || math.Abs(r.PeerValues[3]-28) > 1e-10 || r.SelectedMultiple == nil || math.Abs(*r.SelectedMultiple-3.5) > 1e-10 {
		t.Fatalf("winsorization/statistic: %+v", r)
	}

	// Market cap is 200 and peer P/E values are exactly 5x, 10x, 15x and 20x.
	regPeers := []PeerValuationData{}
	for i, multiple := range []float64{5, 10, 15, 20} {
		regPeers = append(regPeers, PeerValuationData{Ticker: string(rune('K' + i)), Currency: "USD", Price: 20, Shares: 10, Trailing: FinancialMetrics{NetIncome: 200 / multiple}, Growth: float64(i+1) / 100})
	}
	in.Peers = regPeers
	in.WinsorizeProportion = 0
	in.RegressionDriver = "growth"
	in.TargetGrowth = .025
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	est := got.Results[0].Regression
	if est == nil || est.Driver != "growth" || math.Abs(est.Slope-500) > 1e-8 || math.Abs(est.PredictedMultiple-12.5) > 1e-8 || math.Abs(est.PredictedPerShare-12.5) > 1e-8 {
		t.Fatalf("OLS estimate: %+v", got.Results[0])
	}
	in.Peers = regPeers[:2]
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Results[0].Status != "unavailable" || got.Results[0].Regression != nil || got.Results[0].SelectedMultiple != nil || got.Results[0].P50 != nil || got.Results[0].Reason != "regression requires at least three valid peers" {
		t.Fatalf("small peer set silently fell back: %+v", got.Results[0])
	}
	in.Peers = regPeers
	for i := range in.Peers {
		in.Peers[i].Growth = .02
	}
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Results[0].Status != "unavailable" || got.Results[0].Regression != nil || got.Results[0].SelectedMultiple != nil || got.Results[0].P50 != nil || got.Results[0].Reason != "regression driver is constant or ill-conditioned" {
		t.Fatalf("ill-conditioned regression silently fell back: %+v", got.Results[0])
	}
	in.Peers = regPeers[:3]
	for i := range in.Peers {
		in.Peers[i].Growth = float64(i+1) / 10
	}
	in.TargetGrowth = -1
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Results[0].Status != "unavailable" || got.Results[0].SelectedMultiple != nil || got.Results[0].P25 != nil || !strings.Contains(got.Results[0].Reason, "predicted multiple must be positive") {
		t.Fatalf("non-positive regression prediction not rejected: %+v", got.Results[0])
	}
	in.TargetGrowth = .025
	in.RegressionDriver = "margin"
	in.TargetEBITMargin = .025
	for i := range in.Peers {
		in.Peers[i].EBITMargin = float64(i+1) / 100
	}
	got, err = CalculateRelativeValuation(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Results[0].Regression == nil || got.Results[0].Regression.Driver != "margin" || math.Abs(got.Results[0].Regression.PredictedMultiple-12.5) > 1e-8 {
		t.Fatalf("margin OLS estimate: %+v", got.Results[0])
	}
}
