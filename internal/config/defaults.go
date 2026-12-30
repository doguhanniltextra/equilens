// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config

// DefaultRunConfig returns fresh default execution metadata.
func DefaultRunConfig() RunConfig {
	return RunConfig{
		Currency: "USD",
		Seed:     42,
		Workers:  0, // 0 selects automatic CPU core count at runtime.
	}
}

// DefaultOutputConfig returns fresh default report output settings.
func DefaultOutputConfig() OutputConfig {
	return OutputConfig{
		Formats:   []OutputFormat{OutputTable, OutputJSON},
		Directory: "./out",
	}
}

// DefaultValuationConfig returns a fresh ValuationConfig with safe defaults
// and no shared mutable state.
func DefaultValuationConfig() ValuationConfig {
	return ValuationConfig{
		Run: DefaultRunConfig(),
		CostOfCapital: CostOfCapitalConfig{
			Beta: BetaConfig{
				Source:          BetaSourcePeers,
				ReleverToTarget: true,
			},
			CapitalStructure: CapitalStructureConfig{
				Mode: CapitalStructureTarget,
			},
		},
		DCF: DCFConfig{
			ForecastYears:     5,
			FadeYears:         5,
			MidYearConvention: true,
			Terminal: TerminalConfig{
				Method: TerminalGordon,
			},
		},
		Output: DefaultOutputConfig(),
	}
}

// DefaultRiskRunConfig returns a fresh RiskRunConfig with safe defaults and no
// shared mutable state.
func DefaultRiskRunConfig() RiskRunConfig {
	return RiskRunConfig{
		Run: DefaultRunConfig(),
		Portfolio: PortfolioConfig{
			BaseCurrency: "USD",
		},
		Risk: RiskConfig{
			ConfidenceLevels: []float64{0.95, 0.99},
			HorizonDays:      1,
			Volatility: VolatilityConfig{
				Method:      VolatilityEWMA,
				Lambda:      0.94,
				TradingDays: 252,
			},
			Covariance: CovarianceConfig{
				Estimator: CovarianceLedoitWolf,
			},
			VarMethods: []VarMethod{VarHistorical, VarParametric, VarCornishFisher, VarMonteCarlo},
			MonteCarlo: &RiskMonteCarloConfig{
				Simulations: 100000,
				Innovations: InnovationStudentT,
				DoF:         5,
			},
			Backtest: &BacktestConfig{
				Enabled:          true,
				EstimationWindow: 250,
			},
		},
		Output: DefaultOutputConfig(),
	}
}

// DefaultServerConfig returns a fresh local-first ServerFileConfig bound
// strictly to 127.0.0.1 with auth.mode "none".
func DefaultServerConfig() ServerFileConfig {
	return ServerFileConfig{
		Server: ServerConfig{
			Addr:    "127.0.0.1:8080",
			ServeUI: true,
			Auth: AuthConfig{
				Mode: AuthModeNone,
			},
			Audit: AuditConfig{
				Enabled: true,
				Sink:    "./out/audit.jsonl",
			},
			Storage: StorageConfig{
				Mode: StorageModeMemory,
			},
		},
	}
}
