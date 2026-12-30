// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package valuation

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/data/csvprovider"
)

func TestSyntheticCSVAndJSONFundamentalsReachIndependentDCFReference(t *testing.T) {
	fixtureDir := filepath.Join("..", "..", "testdata", "fixtures")
	paths := []struct {
		name string
		file string
	}{
		{name: "csv", file: "reference_company.csv"},
		{name: "json", file: "reference_company.json"},
	}
	var firstPerShare float64
	for i, tc := range paths {
		t.Run(tc.name, func(t *testing.T) {
			provider := csvprovider.New(csvprovider.Config{
				FundamentalsFiles: map[string]string{"SYN": filepath.Join(fixtureDir, tc.file)},
			})
			fundamentals, err := provider.Fundamentals(context.Background(), "SYN")
			if err != nil {
				t.Fatal(err)
			}
			if len(fundamentals.Periods) != 2 || fundamentals.Currency != "USD" || fundamentals.DilutedShares != 10 {
				t.Fatalf("provider returned unexpected fundamentals: %+v", fundamentals)
			}
			latest := fundamentals.Periods[1]
			margin := latest.EBIT / latest.Revenue
			capexRatio := latest.CapEx / latest.Revenue
			daRatio := latest.DandA / latest.Revenue
			nwcRatio := latest.ChangeNWC / latest.Revenue
			growth, tax, discount, baseNWC := .10, .25, .10, .03
			got, err := CalculateDCF(DCFInputs{
				Config: config.DCFConfig{
					ForecastYears: 1,
					Drivers: config.DriversConfig{
						RevenueGrowth: config.DriverSpec{Constant: &growth},
						EBITMargin:    config.DriverSpec{Constant: &margin},
						CapexToSales:  config.DriverSpec{Constant: &capexRatio},
						NWCToSales:    config.DriverSpec{Constant: &nwcRatio},
						DAToSales:     config.DriverSpec{Constant: &daRatio},
					},
					Terminal: config.TerminalConfig{Method: config.TerminalGordon, Growth: .02},
				},
				CashFlow: CashFlowFCFF, Currency: fundamentals.Currency,
				BaseRevenue: latest.Revenue, BaseNWCToSales: &baseNWC,
				TaxRate: tax, DiscountRate: discount,
				Debt: latest.Debt, Cash: latest.Cash,
				DilutedShares: fundamentals.DilutedShares,
			})
			if err != nil {
				t.Fatal(err)
			}
			// Forecast revenue=110, NOPAT=16.5, D&A=5.5, CapEx=11,
			// and change in NWC=.3, so FCFF=10.7. TV=10.7*1.02/(.10-.02)
			// =136.425. EV=(10.7+136.425)/1.10=133.75; after debt/cash
			// equity value is 118.75 and the hand reference is $11.875/share.
			if math.Abs(got.Forecast[0].FCFF-10.7) > 1e-12 || math.Abs(got.Valuation.EnterpriseValue-133.75) > 1e-12 || math.Abs(got.Valuation.PerShare-11.875) > 1e-12 {
				t.Fatalf("%s fundamentals produced unexpected DCF: forecast=%+v valuation=%+v", tc.name, got.Forecast, got.Valuation)
			}
			if i == 0 {
				firstPerShare = got.Valuation.PerShare
			} else if got.Valuation.PerShare != firstPerShare {
				t.Fatalf("CSV and JSON results differ: %.16g vs %.16g", got.Valuation.PerShare, firstPerShare)
			}
		})
	}
}
