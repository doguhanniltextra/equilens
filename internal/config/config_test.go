// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/equilens/equilens/internal/config"
)

func TestEnumValidation(t *testing.T) {
	t.Parallel()

	if err := config.OutputHTML.Validate(); err != nil {
		t.Fatalf("OutputHTML.Validate() = %v", err)
	}
	if err := config.OutputFormat("xml").Validate(); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("invalid OutputFormat error = %v, want ErrInvalidConfig", err)
	}

	if err := config.TerminalGordon.Validate(); err != nil {
		t.Fatalf("TerminalGordon.Validate() = %v", err)
	}
	if err := config.TerminalMethod("other").Validate(); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("invalid TerminalMethod error = %v", err)
	}

	if err := config.DistTriangular.Validate(); err != nil {
		t.Fatalf("DistTriangular.Validate() = %v", err)
	}
	if err := config.DistType("cauchy").Validate(); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("invalid DistType error = %v", err)
	}

	if err := config.VolatilityEWMA.Validate(); err != nil {
		t.Fatalf("VolatilityEWMA.Validate() = %v", err)
	}
	if err := config.CovarianceLedoitWolf.Validate(); err != nil {
		t.Fatalf("CovarianceLedoitWolf.Validate() = %v", err)
	}
	if err := config.VarCornishFisher.Validate(); err != nil {
		t.Fatalf("VarCornishFisher.Validate() = %v", err)
	}
	if err := config.InnovationStudentT.Validate(); err != nil {
		t.Fatalf("InnovationStudentT.Validate() = %v", err)
	}
	if err := config.AuthModeOIDC.Validate(); err != nil {
		t.Fatalf("AuthModeOIDC.Validate() = %v", err)
	}
	if err := config.RoleAuditor.Validate(); err != nil {
		t.Fatalf("RoleAuditor.Validate() = %v", err)
	}
	if err := config.Role("superadmin").Validate(); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("invalid Role error = %v", err)
	}
}

func TestDefaultsHaveNoSharedMutableState(t *testing.T) {
	t.Parallel()

	v1 := config.DefaultValuationConfig()
	v1.Output.Formats[0] = config.OutputCSV
	v2 := config.DefaultValuationConfig()
	if v2.Output.Formats[0] != config.OutputTable {
		t.Fatalf("DefaultValuationConfig shared mutable Output.Formats slice: got %q", v2.Output.Formats[0])
	}

	r1 := config.DefaultRiskRunConfig()
	r1.Risk.ConfidenceLevels[0] = 0.50
	r1.Risk.MonteCarlo.Simulations = 1
	r2 := config.DefaultRiskRunConfig()
	if r2.Risk.ConfidenceLevels[0] != 0.95 {
		t.Fatalf("DefaultRiskRunConfig shared ConfidenceLevels slice: got %v", r2.Risk.ConfidenceLevels[0])
	}
	if r2.Risk.MonteCarlo.Simulations != 100000 {
		t.Fatalf("DefaultRiskRunConfig shared MonteCarlo pointer: got %d", r2.Risk.MonteCarlo.Simulations)
	}

	s1 := config.DefaultServerConfig()
	if s1.Server.Auth.Mode != config.AuthModeNone || !config.IsLoopbackAddr(s1.Server.Addr) {
		t.Fatalf("DefaultServerConfig must default to loopback + auth.mode=none, got %+v", s1.Server)
	}
}

func TestDriverSpecJSONAndClone(t *testing.T) {
	t.Parallel()

	var scalar, series, ramp config.DriverSpec
	if err := json.Unmarshal([]byte(`0.06`), &scalar); err != nil {
		t.Fatalf("Unmarshal scalar error: %v", err)
	}
	if scalar.Constant == nil || *scalar.Constant != 0.06 {
		t.Fatalf("unexpected scalar driver: %+v", scalar)
	}

	if err := json.Unmarshal([]byte(`[0.35, 0.30, 0.25]`), &series); err != nil {
		t.Fatalf("Unmarshal series error: %v", err)
	}
	if len(series.Values) != 3 || series.Values[1] != 0.30 {
		t.Fatalf("unexpected series driver: %+v", series)
	}
	cloned := series.Clone()
	cloned.Values[1] = 0.99
	if series.Values[1] != 0.30 {
		t.Fatal("DriverSpec.Clone shared Values slice")
	}

	if err := json.Unmarshal([]byte(`{"start":0.14,"end":0.17,"path":"linear"}`), &ramp); err != nil {
		t.Fatalf("Unmarshal ramp error: %v", err)
	}
	if ramp.Start == nil || *ramp.Start != 0.14 || ramp.Path != config.RampPathLinear {
		t.Fatalf("unexpected ramp driver: %+v", ramp)
	}
}

func TestValidationErrorFormattingAndUnwrap(t *testing.T) {
	t.Parallel()

	ve := config.ValidationError{
		File:    "configs/run.example.yaml",
		Path:    "dcf.terminal.growth",
		Line:    42,
		Column:  5,
		Message: "growth must be below WACC",
		Hint:    "reduce terminal.growth below 0.25",
	}
	if !errors.Is(ve, config.ErrInvalidConfig) {
		t.Fatal("ValidationError must unwrap to ErrInvalidConfig")
	}
	got := ve.Error()
	want := "configs/run.example.yaml:42:5: dcf.terminal.growth: growth must be below WACC (hint: reduce terminal.growth below 0.25)"
	if got != want {
		t.Fatalf("ValidationError.Error() = %q, want %q", got, want)
	}

	ves := config.ValidationErrors{
		ve,
		{File: "configs/run.example.yaml", Line: 10, Message: "unknown key", Err: config.ErrUnknownField},
	}
	if !errors.Is(ves, config.ErrUnknownField) || !errors.Is(ves, config.ErrInvalidConfig) {
		t.Fatal("ValidationErrors must match wrapped item errors")
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	t.Parallel()

	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:8080", true},
		{"[::1]:8080", true},
		{"localhost:8080", true},
		{":8080", false},
		{"0.0.0.0:8080", false},
		{"10.0.0.5:8080", false},
		{"invalid", false},
	}
	for _, tc := range cases {
		if got := config.IsLoopbackAddr(tc.addr); got != tc.want {
			t.Errorf("IsLoopbackAddr(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}
