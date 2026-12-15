// Package portfolio converts position definitions (shares or weights) in a
// single base currency into valued snapshots, aligned portfolio return series,
// covariance-based portfolio volatility, deterministic risk inputs, and
// transaction-cost-aware rebalancing simulations.
//
// Weights are never silently normalized; normalization requires an explicit
// opt-in and emits a structured fin.Warning. Missing prices, missing FX rates,
// or delisted/zero-price positions fail loudly.
package portfolio
