// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"errors"
	"net/http"

	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/portfolio"
	"github.com/equilens/equilens/internal/valuation"
)

type portfolioPnLRequest struct {
	BaseCurrency fin.Currency            `json:"base_currency"`
	Positions    []portfolio.PnLLotInput `json:"positions"`
}

func (s *Server) simpleMultiples(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req valuation.SimpleMultiplesInputs
	if err := decodeStrict(r.Body, &req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return
	}
	res, err := valuation.CalculateSimpleMultiples(req)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) dividendIncome(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req valuation.DividendIncomeInputs
	if err := decodeStrict(r.Body, &req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return
	}
	res, err := valuation.CalculateDividendIncome(req)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) portfolioPnL(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req portfolioPnLRequest
	if err := decodeStrict(r.Body, &req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return
	}
	res, err := portfolio.CalculatePnL(req.BaseCurrency, req.Positions)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type concentrationRequest struct {
	Positions []portfolio.ConcentrationPosition `json:"positions"`
}

func (s *Server) portfolioConcentration(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req concentrationRequest
	if err := decodeStrict(r.Body, &req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return
	}
	res, err := portfolio.AnalyzeConcentration(req.Positions)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) realReturn(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req valuation.RealReturnInputs
	if err := decodeStrict(r.Body, &req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return
	}
	res, err := valuation.CalculateRealReturns(req)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) compoundInterest(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req valuation.CompoundInputs
	if err := decodeStrict(r.Body, &req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return
	}
	res, err := valuation.CalculateCompoundInterest(req)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
