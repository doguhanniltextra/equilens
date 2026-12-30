// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/data/csvprovider"
	"github.com/equilens/equilens/internal/data/validate"
	"github.com/equilens/equilens/internal/data/xlsx"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/store"
)

const maxImportBytes = 20 << 20

// listImports returns the current principal's dataset catalog without exposing
// the parsed financial records themselves. Supports optional ?limit=N.
func (s *Server) listImports(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "limit must be a positive integer", false)
			return
		}
		limit = n
	}
	ident, _ := r.Context().Value(identityKey{}).(identity)
	records, err := s.store.ListDatasets(r.Context(), ident.org, ident.owner)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
		return
	}
	if limit > 0 && len(records) > limit {
		records = records[:limit]
	}
	items := make([]map[string]any, 0, len(records))
	for _, ds := range records {
		items = append(items, datasetInfo(ds))
	}
	writeJSON(w, http.StatusOK, map[string]any{"datasets": items})
}

func (s *Server) deleteImport(w http.ResponseWriter, r *http.Request) {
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
	if ident.role != "admin" && ds.OwnerID != ident.owner {
		writeError(w, r, http.StatusForbidden, "ERR_FORBIDDEN", "only the dataset owner or an org admin may delete it", false)
		return
	}
	if err := s.store.DeleteDataset(r.Context(), id); err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "deleted"})
}

func (s *Server) importData(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)
	if err := r.ParseMultipartForm(maxImportBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "uploaded file exceeds the 20 MB limit", false)
			return
		}
		writeError(w, r, http.StatusBadRequest, "ERR_INVALID_UPLOAD", "upload must contain a file and a data type", false)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	kind := strings.ToLower(strings.TrimSpace(r.FormValue("kind")))
	if kind != "prices" && kind != "fundamentals" {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "kind must be prices or fundamentals", false)
		return
	}
	f, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ERR_INVALID_UPLOAD", "file is required", false)
		return
	}
	defer f.Close()

	content, err := io.ReadAll(f)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ERR_INVALID_UPLOAD", "could not read uploaded file", false)
		return
	}
	filename := path.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	ext := strings.ToLower(path.Ext(filename))
	if ext == ".xlsx" {
		content, err = xlsx.ReadFirstSheet(content)
		if err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "ERR_INVALID_XLSX", err.Error(), false)
			return
		}
		ext = ".csv"
	}

	ds := store.DatasetRecord{ID: randomID("data_"), Name: filename, Kind: kind, CreatedAt: time.Now().UTC()}
	switch {
	case kind == "prices" && ext == ".csv":
		ds.Prices, err = csvprovider.ParsePricesCSV(r.Context(), bytes.NewReader(content))
	case kind == "prices" && ext == ".json":
		ds.Prices, err = csvprovider.ParsePricesJSON(r.Context(), bytes.NewReader(content))
	case kind == "fundamentals" && ext == ".csv":
		ds.Fundamentals, err = csvprovider.ParseFundamentalsCSV(r.Context(), bytes.NewReader(content))
	case kind == "fundamentals" && ext == ".json":
		ds.Fundamentals, err = csvprovider.ParseFundamentalsJSON(r.Context(), bytes.NewReader(content))
	default:
		err = fmt.Errorf("file extension %q is not supported for %s", ext, kind)
	}
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_INVALID_DATA", err.Error(), false)
		return
	}
	if ds.Prices != nil {
		ds.Rows = len(ds.Prices)
		ds.Ticker = strings.ToUpper(strings.TrimSpace(r.FormValue("ticker")))
		if ds.Ticker == "" {
			ds.Ticker = "PRICE SERIES"
		}
	}
	if ds.Fundamentals != nil {
		ds.Rows = len(ds.Fundamentals.Periods)
		ds.Ticker = ds.Fundamentals.Ticker
	}
	ident, _ := r.Context().Value(identityKey{}).(identity)
	ds.OrgID = ident.org
	ds.OwnerID = ident.owner

	if err := s.store.PutDataset(r.Context(), ds); err != nil {
		if errors.Is(err, store.ErrFull) {
			writeError(w, r, http.StatusServiceUnavailable, "ERR_DATA_CATALOG_FULL", "data catalog is full", true)
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
		return
	}

	var warnings []fin.Warning
	if ds.Prices != nil {
		warnings = validate.ValidatePrices(ds.Name, ds.Prices, validate.DefaultConfig()).Warnings
	} else if ds.Fundamentals != nil {
		warnings = validate.ValidateFundamentals(ds.Name, *ds.Fundamentals, validate.DefaultConfig()).Warnings
	}
	resp := map[string]any{
		"dataset":             datasetInfo(ds),
		"message":             "File validated and added to your data catalog.",
		"validation_warnings": warnings,
	}
	writeJSON(w, http.StatusCreated, resp)
}

func datasetInfo(ds store.DatasetRecord) map[string]any {
	info := map[string]any{"id": ds.ID, "name": ds.Name, "kind": ds.Kind, "ticker": ds.Ticker, "rows": ds.Rows}
	if ds.Fundamentals != nil {
		f := ds.Fundamentals
		latest := f.Periods[len(f.Periods)-1]
		margin, daToSales, capexToSales, nwcToSales, revenueGrowth := 0.0, 0.0, 0.0, 0.0, 0.0
		if latest.Revenue != 0 {
			margin = latest.EBIT / latest.Revenue
			daToSales = latest.DandA / latest.Revenue
			capexToSales = latest.CapEx / latest.Revenue
			// Fundamentals stores change in NWC, not the NWC balance.
			nwcToSales = latest.ChangeNWC / latest.Revenue
		}
		if len(f.Periods) > 1 {
			previous := f.Periods[len(f.Periods)-2]
			if previous.Revenue != 0 {
				revenueGrowth = latest.Revenue/previous.Revenue - 1
			}
		}
		info["valuation_inputs"] = map[string]any{
			"ticker": f.Ticker, "currency": f.Currency, "base_revenue": latest.Revenue,
			"diluted_shares": f.DilutedShares, "shares_out": f.SharesOut,
			"cash": latest.Cash, "debt": latest.Debt, "minority_interest": latest.MinorityInterest,
			"preferred_equity": latest.PreferredEquity, "ebit_margin": margin,
			"d_and_a_to_sales": daToSales, "capex_to_sales": capexToSales,
			"change_nwc_to_sales": nwcToSales, "revenue_growth": revenueGrowth,
		}
	}
	return info
}
