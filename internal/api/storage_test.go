// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/store"
)

func hashKey(secret string) string {
	d := sha256.Sum256([]byte(secret))
	return "sha256:" + hex.EncodeToString(d[:])
}

func newTestServer(t *testing.T, storageDir string, skipRecovery bool) *Server {
	t.Helper()
	cfg := config.ServerConfig{
		Addr: "127.0.0.1:0",
		Auth: config.AuthConfig{
			Mode: config.AuthModeAPIKey,
			APIKeys: []config.APIKeyConfig{
				{Name: "alice", KeyHash: hashKey("key-alice"), OrgID: "org-a", Role: config.RoleAnalyst},
				{Name: "bob", KeyHash: hashKey("key-bob"), OrgID: "org-a", Role: config.RoleAnalyst},
				{Name: "eve", KeyHash: hashKey("key-eve"), OrgID: "org-b", Role: config.RoleAdmin},
			},
		},
		Storage: config.StorageConfig{
			Mode:           config.StorageModeFile,
			Path:           storageDir,
			MaxRuns:        50,
			MaxDatasets:    50,
			RetentionHours: 24,
		},
	}
	srv, err := New(Options{Config: cfg, SkipRecovery: skipRecovery})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	return srv
}

func TestPersistentStoreRestartRecoveryAndMultiInstanceIsolation(t *testing.T) {
	dir := t.TempDir()

	// Seed an in-flight run directly to simulate a crash leaving a pending run.
	st, err := store.NewFileStore(dir, store.Options{})
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	now := time.Now().UTC()
	if err := st.PutRun(context.Background(), store.RunRecord{
		ID:        "run_crashed",
		Status:    store.StatusRunning,
		CreatedAt: now,
		UpdatedAt: now,
		OrgID:     "org-a",
		OwnerID:   "alice",
	}); err != nil {
		t.Fatalf("PutRun crashed: %v", err)
	}
	_ = st.Close()

	// Start server A (recovers run_crashed -> failed).
	srvA := newTestServer(t, dir, false)
	defer srvA.Shutdown(context.Background())

	req := httptest.NewRequest(http.MethodGet, "/v1/runs/run_crashed", nil)
	req.Header.Set("X-API-Key", "key-alice")
	rec := httptest.NewRecorder()
	srvA.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET recovered run: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got store.RunRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode run: %v", err)
	}
	if got.Status != store.StatusFailed {
		t.Fatalf("expected failed after recovery, got %q", got.Status)
	}

	// Upload a price dataset via server A as alice (org-a).
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", "prices")
	_ = mw.WriteField("ticker", "TEST")
	fw, _ := mw.CreateFormFile("file", "prices.csv")
	_, _ = fw.Write([]byte("date,open,high,low,close,adj_close,volume\n2024-01-02,100,101,99,100,100,1000\n2024-01-03,100,103,99,102,102,1200\n2024-01-04,102,104,100,101,101,1100\n"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/v1/imports", &body)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("X-API-Key", "key-alice")
	upRec := httptest.NewRecorder()
	srvA.Handler().ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/imports: status=%d body=%s", upRec.Code, upRec.Body.String())
	}

	// Start server B sharing the same directory; alice sees her dataset, bob and eve do not.
	srvB := newTestServer(t, dir, true)
	defer srvB.Shutdown(context.Background())

	listAlice := httptest.NewRequest(http.MethodGet, "/v1/imports", nil)
	listAlice.Header.Set("X-API-Key", "key-alice")
	laRec := httptest.NewRecorder()
	srvB.Handler().ServeHTTP(laRec, listAlice)
	if laRec.Code != http.StatusOK || !bytes.Contains(laRec.Body.Bytes(), []byte("TEST")) {
		t.Fatalf("alice on srvB should see dataset: status=%d body=%s", laRec.Code, laRec.Body.String())
	}

	listEve := httptest.NewRequest(http.MethodGet, "/v1/imports", nil)
	listEve.Header.Set("X-API-Key", "key-eve")
	leRec := httptest.NewRecorder()
	srvB.Handler().ServeHTTP(leRec, listEve)
	if leRec.Code != http.StatusOK || bytes.Contains(leRec.Body.Bytes(), []byte("TEST")) {
		t.Fatalf("eve (org-b) should not see org-a dataset: status=%d body=%s", leRec.Code, leRec.Body.String())
	}

	// Same-org different analyst (bob) gets 403 on alice's run; other org (eve) gets 404.
	bobReq := httptest.NewRequest(http.MethodGet, "/v1/runs/run_crashed", nil)
	bobReq.Header.Set("X-API-Key", "key-bob")
	bobRec := httptest.NewRecorder()
	srvB.Handler().ServeHTTP(bobRec, bobReq)
	if bobRec.Code != http.StatusForbidden {
		t.Fatalf("bob should get 403 on alice run, got %d", bobRec.Code)
	}

	eveReq := httptest.NewRequest(http.MethodGet, "/v1/runs/run_crashed", nil)
	eveReq.Header.Set("X-API-Key", "key-eve")
	eveRec := httptest.NewRecorder()
	srvB.Handler().ServeHTTP(eveRec, eveReq)
	if eveRec.Code != http.StatusNotFound {
		t.Fatalf("eve should get 404 on org-a run, got %d", eveRec.Code)
	}

	// Readiness returns 200 when store is healthy and 503 after store close.
	rReq := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rRec := httptest.NewRecorder()
	srvB.Handler().ServeHTTP(rRec, rReq)
	if rRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /readyz, got %d", rRec.Code)
	}
	_ = srvB.store.Close()
	rRec2 := httptest.NewRecorder()
	srvB.Handler().ServeHTTP(rRec2, rReq)
	if rRec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 from /readyz when store closed, got %d", rRec2.Code)
	}
}

func TestDeleteImportAndScopeEnforcement(t *testing.T) {
	dir := t.TempDir()
	cfg := config.ServerConfig{
		Addr: "127.0.0.1:0",
		Auth: config.AuthConfig{
			Mode: config.AuthModeAPIKey,
			APIKeys: []config.APIKeyConfig{
				{Name: "alice", KeyHash: hashKey("key-alice"), OrgID: "org-a", Role: config.RoleAnalyst},
				{Name: "bob", KeyHash: hashKey("key-bob"), OrgID: "org-a", Role: config.RoleAnalyst},
				{Name: "eve", KeyHash: hashKey("key-eve"), OrgID: "org-b", Role: config.RoleAdmin},
				{Name: "ro", KeyHash: hashKey("key-ro"), OrgID: "org-a", Role: config.RoleAnalyst, Scopes: []string{"read"}},
			},
		},
		Storage: config.StorageConfig{Mode: config.StorageModeFile, Path: dir},
	}
	srv, err := New(Options{Config: cfg})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	defer srv.Shutdown(context.Background())

	// Read-only scope key can GET /v1/imports but is denied POST /v1/imports.
	getRO := httptest.NewRequest(http.MethodGet, "/v1/imports", nil)
	getRO.Header.Set("X-API-Key", "key-ro")
	getRORec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getRORec, getRO)
	if getRORec.Code != http.StatusOK {
		t.Fatalf("read-only scope should allow GET /v1/imports, got %d", getRORec.Code)
	}

	postRO := httptest.NewRequest(http.MethodPost, "/v1/imports", nil)
	postRO.Header.Set("X-API-Key", "key-ro")
	postRORec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(postRORec, postRO)
	if postRORec.Code != http.StatusForbidden {
		t.Fatalf("read-only scope should deny POST /v1/imports, got %d", postRORec.Code)
	}

	// Upload dataset as alice (no scopes -> role-based).
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", "prices")
	_ = mw.WriteField("ticker", "DEL")
	fw, _ := mw.CreateFormFile("file", "prices.csv")
	_, _ = fw.Write([]byte("date,open,high,low,close,adj_close,volume\n2024-01-02,100,101,99,100,100,1000\n2024-01-03,100,103,99,102,102,1200\n"))
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/v1/imports", &body)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("X-API-Key", "key-alice")
	upRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/imports failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var resp struct {
		Dataset struct {
			ID string `json:"id"`
		} `json:"dataset"`
	}
	if err := json.Unmarshal(upRec.Body.Bytes(), &resp); err != nil || resp.Dataset.ID == "" {
		t.Fatalf("decode dataset id: %v body=%s", err, upRec.Body.String())
	}

	// bob (same org, not owner) gets 403; eve (other org) gets 404; alice deletes (200); second delete is 404.
	for _, tc := range []struct {
		key  string
		want int
	}{
		{"key-bob", http.StatusForbidden},
		{"key-eve", http.StatusNotFound},
		{"key-alice", http.StatusOK},
		{"key-alice", http.StatusNotFound},
	} {
		delReq := httptest.NewRequest(http.MethodDelete, "/v1/imports/"+resp.Dataset.ID, nil)
		delReq.Header.Set("X-API-Key", tc.key)
		delRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(delRec, delReq)
		if delRec.Code != tc.want {
			t.Fatalf("DELETE /v1/imports/%s with %s: got %d, want %d (body=%s)", resp.Dataset.ID, tc.key, delRec.Code, tc.want, delRec.Body.String())
		}
	}
}

func TestListRunsReportExportAndSensitivity(t *testing.T) {
	dir := t.TempDir()
	srv := newTestServer(t, dir, false)
	defer srv.Shutdown(context.Background())

	// Seed a completed run with a report by calling POST /v1/valuations? async=true.
	dcfBody := `{
		"ticker": "ACME",
		"async": true,
		"inputs": {
			"currency": "USD",
			"base_revenue": 1000,
			"cash_flow": "fcff",
			"tax_rate": 0.21,
			"discount_rate": 0.09,
			"debt": 200,
			"cash": 100,
			"diluted_shares": 100,
			"config": {
				"forecast_years": 3,
				"mid_year_convention": true,
				"drivers": {
					"revenue_growth": {"constant": 0.05},
					"ebit_margin": {"constant": 0.20},
					"da_to_sales": {"constant": 0.03},
					"capex_to_sales": {"constant": 0.04},
					"nwc_to_sales": {"constant": 0.01}
				},
				"terminal": {"method": "gordon", "growth": 0.025}
			}
		}
	}`
	valReq := httptest.NewRequest(http.MethodPost, "/v1/valuations", bytes.NewBufferString(dcfBody))
	valReq.Header.Set("Content-Type", "application/json")
	valReq.Header.Set("X-API-Key", "key-alice")
	valRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(valRec, valReq)
	if valRec.Code != http.StatusAccepted {
		t.Fatalf("POST /v1/valuations async: status=%d body=%s", valRec.Code, valRec.Body.String())
	}
	var accepted struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(valRec.Body.Bytes(), &accepted); err != nil || accepted.RunID == "" {
		t.Fatalf("decode run_id: %v body=%s", err, valRec.Body.String())
	}

	// Wait briefly for the async DCF job to finish.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rReq := httptest.NewRequest(http.MethodGet, "/v1/runs/"+accepted.RunID, nil)
		rReq.Header.Set("X-API-Key", "key-alice")
		rRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rRec, rReq)
		if bytes.Contains(rRec.Body.Bytes(), []byte(`"status":"succeeded"`)) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// GET /v1/runs shows alice's run to alice, not to bob or eve.
	for _, tc := range []struct {
		key  string
		want bool
	}{
		{"key-alice", true},
		{"key-bob", false},
		{"key-eve", false},
	} {
		listReq := httptest.NewRequest(http.MethodGet, "/v1/runs", nil)
		listReq.Header.Set("X-API-Key", tc.key)
		listRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(listRec, listReq)
		has := bytes.Contains(listRec.Body.Bytes(), []byte(accepted.RunID))
		if listRec.Code != http.StatusOK || has != tc.want {
			t.Fatalf("GET /v1/runs as %s: status=%d has=%v want=%v body=%s", tc.key, listRec.Code, has, tc.want, listRec.Body.String())
		}
	}

	// GET /v1/runs/{id}/report?format=md|html|csv|json returns the formatted report.
	for _, tc := range []struct {
		format string
		wantCT string
	}{
		{"md", "text/markdown"},
		{"html", "text/html"},
		{"csv", "text/csv"},
		{"json", "application/json"},
	} {
		repReq := httptest.NewRequest(http.MethodGet, "/v1/runs/"+accepted.RunID+"/report?format="+tc.format, nil)
		repReq.Header.Set("X-API-Key", "key-alice")
		repRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(repRec, repReq)
		if repRec.Code != http.StatusOK || !bytes.Contains([]byte(repRec.Header().Get("Content-Type")), []byte(tc.wantCT)) {
			t.Fatalf("GET report format=%s: status=%d ct=%q body=%s", tc.format, repRec.Code, repRec.Header().Get("Content-Type"), repRec.Body.String())
		}
	}

	// POST /v1/valuations/sensitivity returns a 3x3 WACC x terminal growth grid.
	sensBody := `{
		"inputs": {
			"currency": "USD",
			"base_revenue": 1000,
			"cash_flow": "fcff",
			"tax_rate": 0.21,
			"discount_rate": 0.09,
			"debt": 200,
			"cash": 100,
			"diluted_shares": 100,
			"config": {
				"forecast_years": 3,
				"mid_year_convention": true,
				"drivers": {
					"revenue_growth": {"constant": 0.05},
					"ebit_margin": {"constant": 0.20},
					"da_to_sales": {"constant": 0.03},
					"capex_to_sales": {"constant": 0.04},
					"nwc_to_sales": {"constant": 0.01}
				},
				"terminal": {"method": "gordon", "growth": 0.025}
			}
		},
		"grid": {
			"x": "discount_rate",
			"x_step": 0.01,
			"y": "terminal_growth",
			"y_step": 0.005,
			"steps": 1
		}
	}`
	sReq := httptest.NewRequest(http.MethodPost, "/v1/valuations/sensitivity", bytes.NewBufferString(sensBody))
	sReq.Header.Set("Content-Type", "application/json")
	sReq.Header.Set("X-API-Key", "key-alice")
	sRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sRec, sReq)
	if sRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/valuations/sensitivity: status=%d body=%s", sRec.Code, sRec.Body.String())
	}
	var grid struct {
		Cells [][]struct {
			Status string `json:"status"`
		} `json:"cells"`
	}
	if err := json.Unmarshal(sRec.Body.Bytes(), &grid); err != nil || len(grid.Cells) != 3 || len(grid.Cells[0]) != 3 {
		t.Fatalf("expected 3x3 sensitivity grid, err=%v body=%s", err, sRec.Body.String())
	}
}
