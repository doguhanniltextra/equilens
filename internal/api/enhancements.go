// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/equilens/equilens/internal/data/validate"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/portfolio"
	"github.com/equilens/equilens/internal/risk"
	"github.com/equilens/equilens/internal/store"
	"github.com/equilens/equilens/internal/valuation"
)

type riskAttributionRequest struct {
	Mode            string      `json:"mode,omitempty"`
	Tickers         []string    `json:"tickers"`
	Weights         []float64   `json:"weights"`
	Means           []float64   `json:"means,omitempty"`
	Covariance      [][]float64 `json:"covariance"`
	ConfidenceLevel float64     `json:"confidence_level,omitempty"`
	HorizonDays     int         `json:"horizon_days,omitempty"`
	PortfolioValue  float64     `json:"portfolio_value,omitempty"`
	TradingDays     int         `json:"trading_days,omitempty"`
}

func (s *Server) riskAttribution(w http.ResponseWriter, r *http.Request) {
	var req riskAttributionRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	n := len(req.Tickers)
	if n == 0 || len(req.Weights) != n || len(req.Covariance) != n {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "tickers, weights, and square covariance are required", false)
		return
	}
	flat := make([]float64, 0, n*n)
	for _, row := range req.Covariance {
		if len(row) != n {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "covariance must be square", false)
			return
		}
		flat = append(flat, row...)
	}
	cov, err := linalg.NewMatrix(n, n, flat)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "both"
	}
	if mode != "var" && mode != "es" && mode != "volatility" && mode != "both" {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "mode must be var, es, volatility, or both", false)
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()

	resp := make(map[string]any)
	if mode == "volatility" || mode == "both" {
		td := req.TradingDays
		if td == 0 {
			td = 252
		}
		volRes, volErr := risk.DecomposeVolatility(req.Tickers, req.Weights, cov, td)
		if volErr != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", volErr.Error(), false)
			return
		}
		resp["volatility"] = volRes
	}
	if mode == "var" || mode == "es" || mode == "both" {
		means := req.Means
		if len(means) == 0 {
			means = make([]float64, n)
		}
		if len(means) != n {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "means length must match tickers", false)
			return
		}
		conf := req.ConfidenceLevel
		if conf == 0 {
			conf = 0.95
		}
		horizon := req.HorizonDays
		if horizon == 0 {
			horizon = 1
		}
		if mode == "var" || mode == "both" {
			varRes, varErr := risk.DecomposeParametricVaR(req.Tickers, req.Weights, means, cov, conf, horizon, req.PortfolioValue)
			if varErr != nil {
				writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", varErr.Error(), false)
				return
			}
			resp["var"] = varRes
		}
		if mode == "es" || mode == "both" {
			esRes, esErr := risk.DecomposeParametricES(req.Tickers, req.Weights, means, cov, conf, horizon, req.PortfolioValue)
			if esErr != nil {
				writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", esErr.Error(), false)
				return
			}
			resp["es"] = esRes
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

type portfolioRebalanceRequest struct {
	Tickers       []string                     `json:"tickers"`
	TargetWeights []float64                    `json:"target_weights"`
	Returns       map[string]risk.ReturnSeries `json:"returns"`
	Schedule      portfolio.RebalanceSchedule  `json:"schedule"`
}

func (s *Server) portfolioRebalance(w http.ResponseWriter, r *http.Request) {
	var req portfolioRebalanceRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()

	res, err := portfolio.SimulateRebalance(req.Tickers, req.TargetWeights, req.Returns, req.Schedule)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type dataValidateRequest struct {
	Kind         string            `json:"kind"`
	Source       string            `json:"source,omitempty"`
	Prices       []fin.PricePoint  `json:"prices,omitempty"`
	Fundamentals *fin.Fundamentals `json:"fundamentals,omitempty"`
}

func (s *Server) validateData(w http.ResponseWriter, r *http.Request) {
	var req dataValidateRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	src := strings.TrimSpace(req.Source)
	if src == "" {
		src = "api"
	}
	cfg := validate.DefaultConfig()
	var res validate.ValidationResult
	switch kind {
	case "prices":
		if len(req.Prices) == 0 {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "prices array is required for kind=prices", false)
			return
		}
		res = validate.ValidatePrices(src, req.Prices, cfg)
	case "fundamentals":
		if req.Fundamentals == nil {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "fundamentals object is required for kind=fundamentals", false)
			return
		}
		res = validate.ValidateFundamentals(src, *req.Fundamentals, cfg)
	default:
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "kind must be prices or fundamentals", false)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"kind":       kind,
		"source":     src,
		"has_errors": res.HasErrors(),
		"issues":     res.Issues,
		"warnings":   res.Warnings,
	})
}

func (s *Server) validateImport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ds, err := s.store.GetDataset(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "dataset not found", false)
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
		return
	}
	ident, _ := r.Context().Value(identityKey{}).(identity)
	if ds.OrgID != ident.org {
		writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "dataset not found", false)
		return
	}
	if (ident.role == "analyst" || ident.role == "pm") && ds.OwnerID != ident.owner {
		writeError(w, r, http.StatusForbidden, "ERR_FORBIDDEN", "dataset is outside the caller scope", false)
		return
	}
	cfg := validate.DefaultConfig()
	var res validate.ValidationResult
	switch ds.Kind {
	case "prices":
		res = validate.ValidatePrices(ds.Name, ds.Prices, cfg)
	case "fundamentals":
		if ds.Fundamentals != nil {
			res = validate.ValidateFundamentals(ds.Name, *ds.Fundamentals, cfg)
		}
	default:
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", "unsupported dataset kind", false)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dataset_id": ds.ID,
		"kind":       ds.Kind,
		"name":       ds.Name,
		"has_errors": res.HasErrors(),
		"issues":     res.Issues,
		"warnings":   res.Warnings,
	})
}

type tornadoRequest struct {
	Inputs      valuation.DCFInputs `json:"inputs"`
	Assumptions []string            `json:"assumptions"`
	Flex        float64             `json:"flex"`
}

func (s *Server) valuationTornado(w http.ResponseWriter, r *http.Request) {
	var req tornadoRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()

	base, items, err := valuation.CalculateTornado(r.Context(), req.Inputs, req.Assumptions, req.Flex, cap(s.semaphore))
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"base_per_share": base,
		"items":          items,
	})
}

type scenariosRequest struct {
	Inputs    valuation.DCFInputs  `json:"inputs"`
	Scenarios []valuation.Scenario `json:"scenarios"`
}

func (s *Server) valuationScenarios(w http.ResponseWriter, r *http.Request) {
	var req scenariosRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()

	res, err := valuation.CalculateScenarios(r.Context(), req.Inputs, req.Scenarios, cap(s.semaphore))
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type ddmRequest struct {
	Model          string                          `json:"model"`
	DDM            *valuation.DDMInputs            `json:"ddm,omitempty"`
	ResidualIncome *valuation.ResidualIncomeInputs `json:"residual_income,omitempty"`
}

func (s *Server) valuationDDM(w http.ResponseWriter, r *http.Request) {
	var req ddmRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()

	model := strings.ToLower(strings.TrimSpace(req.Model))
	var res valuation.ValuationResult
	var err error
	switch model {
	case "gordon":
		if req.DDM == nil {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "ddm inputs are required for model=gordon", false)
			return
		}
		res, err = valuation.CalculateGordonDDM(*req.DDM)
	case "two_stage":
		if req.DDM == nil {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "ddm inputs are required for model=two_stage", false)
			return
		}
		res, err = valuation.CalculateTwoStageDDM(*req.DDM)
	case "h_model":
		if req.DDM == nil {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "ddm inputs are required for model=h_model", false)
			return
		}
		res, err = valuation.CalculateHModelDDM(*req.DDM)
	case "residual_income":
		if req.ResidualIncome == nil {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "residual_income inputs are required for model=residual_income", false)
			return
		}
		res, err = valuation.CalculateResidualIncome(*req.ResidualIncome)
	default:
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "model must be gordon, two_stage, h_model, or residual_income", false)
		return
	}
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) valuationMonteCarlo(w http.ResponseWriter, r *http.Request) {
	var req valuation.MonteCarloInputs
	if !decodeRequest(w, r, &req) {
		return
	}
	if req.Workers <= 0 || req.Workers > cap(s.semaphore) {
		req.Workers = cap(s.semaphore)
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()

	res, err := valuation.CalculateMonteCarloDCF(r.Context(), req)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type footballFieldRequest struct {
	Methods []valuation.FootballFieldRange `json:"methods"`
	Market  *valuation.MarketQuote         `json:"market,omitempty"`
}

func (s *Server) valuationFootballField(w http.ResponseWriter, r *http.Request) {
	var req footballFieldRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()

	res, err := valuation.BuildFootballField(req.Methods, req.Market)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) compareRuns(w http.ResponseWriter, r *http.Request) {
	rawIDs := strings.TrimSpace(r.URL.Query().Get("ids"))
	if rawIDs == "" {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "ids query parameter is required (comma-separated run IDs)", false)
		return
	}
	parts := strings.Split(rawIDs, ",")
	ids := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		id := strings.TrimSpace(p)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) < 2 {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "at least two distinct run IDs are required to compare", false)
		return
	}
	if len(ids) > 10 {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "at most 10 runs can be compared at once", false)
		return
	}

	ident, _ := r.Context().Value(identityKey{}).(identity)
	entries := make([]map[string]any, 0, len(ids))
	var basePerShare *float64
	deltas := make([]map[string]any, 0, len(ids))

	for i, id := range ids {
		rec, err := s.store.GetRun(r.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, r, http.StatusNotFound, "ERR_NOT_FOUND", "run not found: "+id, false)
				return
			}
			writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "run store is unavailable", true)
			return
		}
		if !sameTenant(r, rec) {
			writeError(w, r, http.StatusNotFound, "ERR_NOT_FOUND", "run not found: "+id, false)
			return
		}
		if (ident.role == "analyst" || ident.role == "pm") && rec.OwnerID != ident.owner {
			writeError(w, r, http.StatusForbidden, "ERR_FORBIDDEN", "run is outside the caller scope: "+id, false)
			return
		}
		entry := map[string]any{
			"run_id":     rec.ID,
			"status":     rec.Status,
			"created_at": rec.CreatedAt,
			"updated_at": rec.UpdatedAt,
			"owner_id":   rec.OwnerID,
		}
		if rec.Result != nil {
			ps := rec.Result.Valuation.PerShare
			entry["per_share"] = ps
			entry["equity_value"] = rec.Result.Valuation.EquityValue
			entry["enterprise_value"] = rec.Result.Valuation.EnterpriseValue
			entry["currency"] = rec.Result.Valuation.Currency
			if i == 0 {
				v := ps
				basePerShare = &v
			}
		}
		if rec.Report != nil {
			entry["ticker"] = rec.Report.Metadata.Ticker
			entry["config_hash"] = rec.Report.Metadata.ConfigHash
			entry["software_version"] = rec.Report.Metadata.SoftwareVersion
			assumptions := make(map[string]string, len(rec.Report.Assumptions))
			for _, a := range rec.Report.Assumptions {
				assumptions[a.Name] = a.Value
				if strings.EqualFold(a.Name, "Discount rate") {
					entry["discount_rate"] = a.Value
				}
			}
			entry["assumptions"] = assumptions
		} else {
			entry["assumptions"] = map[string]string{}
		}
		entries = append(entries, entry)

		delta := map[string]any{"run_id": rec.ID}
		if basePerShare != nil && rec.Result != nil {
			diff := rec.Result.Valuation.PerShare - *basePerShare
			delta["per_share_delta"] = diff
			if *basePerShare != 0 {
				delta["per_share_pct_delta"] = diff / *basePerShare
			}
		}
		deltas = append(deltas, delta)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"runs":        entries,
		"base_run_id": ids[0],
		"deltas":      deltas,
	})
}
