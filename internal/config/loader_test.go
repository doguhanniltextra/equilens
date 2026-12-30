// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/equilens/equilens/internal/config"
)

func FuzzLoadYAMLConfig(f *testing.F) {
	f.Add([]byte("server:\n  addr: 127.0.0.1:8080\n  auth:\n    mode: none\n"))
	f.Add([]byte("server: ["))
	f.Add([]byte("server:\n  addr: :8080\n  auth:\n    mode: none\n"))
	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) > config.MaxConfigBytes {
			t.Skip()
		}
		_, _ = config.ParseServer("fuzz.yaml", input)
	})
}

func TestLoadExampleConfigsAndRoundTrip(t *testing.T) {
	t.Parallel()

	valPath := filepath.Join("..", "..", "configs", "run.example.yaml")
	valCfg, err := config.LoadValuation(valPath)
	if err != nil {
		t.Fatalf("LoadValuation(%s) error: %v", valPath, err)
	}
	valBytes, err := yaml.Marshal(valCfg)
	if err != nil {
		t.Fatalf("yaml.Marshal(valCfg) error: %v", err)
	}
	valCfg2, err := config.ParseValuation("roundtrip.yaml", valBytes)
	if err != nil {
		t.Fatalf("ParseValuation(roundtrip) error: %v", err)
	}
	if !reflect.DeepEqual(valCfg, valCfg2) {
		t.Fatalf("ValuationConfig round-trip mismatch:\ngot:  %+v\nwant: %+v", valCfg2, valCfg)
	}

	riskPath := filepath.Join("..", "..", "configs", "risk.example.yaml")
	riskCfg, err := config.LoadRisk(riskPath)
	if err != nil {
		t.Fatalf("LoadRisk(%s) error: %v", riskPath, err)
	}
	riskBytes, err := yaml.Marshal(riskCfg)
	if err != nil {
		t.Fatalf("yaml.Marshal(riskCfg) error: %v", err)
	}
	riskCfg2, err := config.ParseRisk("roundtrip.yaml", riskBytes)
	if err != nil {
		t.Fatalf("ParseRisk(roundtrip) error: %v", err)
	}
	if !reflect.DeepEqual(riskCfg, riskCfg2) {
		t.Fatalf("RiskRunConfig round-trip mismatch")
	}

	srvPath := filepath.Join("..", "..", "configs", "server.example.yaml")
	srvCfg, err := config.LoadServer(srvPath)
	if err != nil {
		t.Fatalf("LoadServer(%s) error: %v", srvPath, err)
	}
	srvBytes, err := yaml.Marshal(srvCfg)
	if err != nil {
		t.Fatalf("yaml.Marshal(srvCfg) error: %v", err)
	}
	srvCfg2, err := config.ParseServer("roundtrip.yaml", srvBytes)
	if err != nil {
		t.Fatalf("ParseServer(roundtrip) error: %v", err)
	}
	if !reflect.DeepEqual(srvCfg, srvCfg2) {
		t.Fatalf("ServerFileConfig round-trip mismatch")
	}
}

func TestStrictYAMLRejections(t *testing.T) {
	t.Parallel()

	// Unknown field with line number.
	unknownYAML := []byte("server:\n  addr: 127.0.0.1:8080\n  bogus_key: true\n  auth:\n    mode: none\n")
	_, err := config.ParseServer("server.yaml", unknownYAML)
	if !errors.Is(err, config.ErrUnknownField) {
		t.Fatalf("expected ErrUnknownField, got %v", err)
	}
	var ve config.ValidationError
	if !errors.As(err, &ve) || ve.Line != 3 {
		t.Fatalf("expected ValidationError at line 3, got %+v", ve)
	}

	// Multi-document YAML rejected.
	multiDoc := []byte("server:\n  addr: 127.0.0.1:8080\n---\nserver:\n  addr: 127.0.0.1:8081\n")
	if _, err := config.ParseServer("multi.yaml", multiDoc); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for multi-doc YAML, got %v", err)
	}

	// Empty YAML rejected.
	if _, err := config.ParseServer("empty.yaml", []byte("   \n")); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for empty YAML, got %v", err)
	}

	// Oversized YAML rejected.
	huge := make([]byte, config.MaxConfigBytes+1)
	for i := range huge {
		huge[i] = ' '
	}
	if _, err := config.ParseServer("huge.yaml", huge); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for oversized YAML, got %v", err)
	}

	// Deeply nested YAML rejected.
	var deep strings.Builder
	for i := 0; i <= config.MaxYAMLDepth+2; i++ {
		deep.WriteString(strings.Repeat("  ", i))
		deep.WriteString("a:\n")
	}
	if _, err := config.ParseServer("deep.yaml", []byte(deep.String())); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for deep YAML, got %v", err)
	}
}

func TestCrossFieldValidationAndNoSilentClamping(t *testing.T) {
	t.Parallel()

	// Negative workers must be rejected, not silently clamped to 0.
	badWorkers := config.DefaultRiskRunConfig()
	badWorkers.Run.Workers = -2
	badWorkers.Portfolio.BaseCurrency = "USD"
	badWorkers.Portfolio.Positions = []config.PositionConfig{{Ticker: "AAA", Weight: 1.0}}
	badWorkers.Risk.Window = config.WindowConfig{Start: "2024-01-01", End: "2025-01-01"}
	if err := config.ValidateRisk(badWorkers); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected negative workers to fail validation, got %v", err)
	}

	// Weights not summing to 1.0 must fail.
	badWeights := config.DefaultRiskRunConfig()
	badWeights.Portfolio.BaseCurrency = "USD"
	badWeights.Portfolio.Positions = []config.PositionConfig{
		{Ticker: "AAA", Weight: 0.60},
		{Ticker: "BBB", Weight: 0.50},
	}
	badWeights.Risk.Window = config.WindowConfig{Start: "2024-01-01", End: "2025-01-01"}
	if err := config.ValidateRisk(badWeights); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected weight sum != 1.0 to fail, got %v", err)
	}

	// auth.mode: none on non-loopback address must fail.
	badServer := config.DefaultServerConfig()
	badServer.Server.Addr = ":8080"
	badServer.Server.Auth.Mode = config.AuthModeNone
	if err := config.ValidateServer(badServer); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected auth.mode=none on :8080 to fail, got %v", err)
	}

	// Invalid API key hash must fail without leaking the secret value in the error.
	secretVal := "plaintext-secret-token-xyz"
	badKeySrv := config.DefaultServerConfig()
	badKeySrv.Server.Auth.APIKeys = []config.APIKeyConfig{{
		Name:    "ci-key",
		KeyHash: secretVal,
		OrgID:   "org1",
		Role:    config.RoleAnalyst,
	}}
	err := config.ValidateServer(badKeySrv)
	if !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected invalid key_hash to fail, got %v", err)
	}
	if strings.Contains(err.Error(), secretVal) {
		t.Fatalf("error message leaked secret value: %q", err.Error())
	}

	// WACC <= terminal.growth must fail when custom beta is known.
	badWACC := config.DefaultValuationConfig()
	badWACC.Run.ValuationDate = "2026-12-31"
	badWACC.Company = config.CompanyConfig{Ticker: "ACME", Fundamentals: "./testdata/acme.json"}
	betaOne := 1.0
	badWACC.CostOfCapital = config.CostOfCapitalConfig{
		RiskFree:          0.04,
		EquityRiskPremium: 0.05,
		Beta:              config.BetaConfig{Source: config.BetaSourceCustom, Value: &betaOne},
		PreTaxCostOfDebt:  0.05,
		TaxRate:           0.20,
		CapitalStructure:  config.CapitalStructureConfig{Mode: config.CapitalStructureTarget, DebtToCapital: 0.20},
	}
	c05 := 0.05
	badWACC.DCF.Drivers = config.DriversConfig{
		RevenueGrowth: config.DriverSpec{Constant: &c05},
		EBITMargin:    config.DriverSpec{Constant: &c05},
		CapexToSales:  config.DriverSpec{Constant: &c05},
		NWCToSales:    config.DriverSpec{Constant: &c05},
	}
	badWACC.DCF.Terminal = config.TerminalConfig{Method: config.TerminalGordon, Growth: 0.12}
	if err := config.ValidateValuation(badWACC); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected WACC <= terminal.growth to fail, got %v", err)
	}
}
