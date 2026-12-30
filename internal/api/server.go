// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/equilens/equilens/internal/audit"
	"github.com/equilens/equilens/internal/auth"
	"github.com/equilens/equilens/internal/config"
	"github.com/equilens/equilens/internal/fin"
	"github.com/equilens/equilens/internal/mathx/linalg"
	"github.com/equilens/equilens/internal/report"
	"github.com/equilens/equilens/internal/risk"
	"github.com/equilens/equilens/internal/store"
	webui "github.com/equilens/equilens/internal/ui"
	"github.com/equilens/equilens/internal/valuation"
)

const maxBodyBytes = 2 << 20

// Options configures the HTTP transport. Identity is deliberately supplied by
// the caller; until an auth provider is configured, unauthenticated operation
// is accepted only on a loopback listener.
type Options struct {
	Config            config.ServerConfig
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	MaxStoredRuns     int
	MaxStoredDatasets int
	RunRetention      time.Duration
	Store             store.Store
	SkipRecovery      bool
	EnableUI          bool
	RateLimit         int
	SoftwareVersion   string
}

// Server owns the HTTP server and its configured run/dataset store.
type Server struct {
	http            *http.Server
	mu              sync.RWMutex
	jobs            sync.WaitGroup
	store           store.Store
	ownsStore       bool
	cancels         map[string]context.CancelFunc
	keys            map[string]config.APIKeyConfig
	authenticator   auth.Authenticator
	auditSink       audit.Sink
	strictAudit     bool
	limit           int
	clients         map[string]bucket
	semaphore       chan struct{}
	metrics         metricSet
	enableUI        bool
	uiOIDC          *config.OIDCConfig
	uiAuthMode      config.AuthMode
	softwareVersion string
	draining        atomic.Bool
}

type bucket struct {
	tokens  float64
	updated time.Time
}
type metricSet struct {
	requests atomic.Uint64
	inFlight atomic.Int64
}
type identity struct{ org, owner, role string }
type identityKey struct{}

// New constructs an HTTP server. Auth mode none is rejected for non-loopback
// addresses. Other auth modes require an upstream identity middleware and are
// rejected here rather than silently treated as unauthenticated.
func New(opts Options) (*Server, error) {
	addr := strings.TrimSpace(opts.Config.Addr)
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	if opts.Config.Auth.Mode == "" {
		opts.Config.Auth.Mode = config.AuthModeNone
	}
	var authenticator auth.Authenticator
	var err error
	if opts.Config.Auth.Mode == config.AuthModeOIDC {
		if opts.Config.Auth.OIDC == nil {
			return nil, errors.New("api: OIDC configuration is required")
		}
		authenticator, err = auth.NewOIDCAuthenticator(*opts.Config.Auth.OIDC, opts.Config.Auth.APIKeys)
	} else {
		opts.Config.Addr = addr
		authenticator, err = auth.NewAuthenticator(opts.Config)
	}
	if err != nil {
		return nil, err
	}
	if opts.MaxStoredRuns <= 0 {
		opts.MaxStoredRuns = opts.Config.Storage.MaxRuns
	}
	if opts.MaxStoredRuns <= 0 {
		opts.MaxStoredRuns = 1000
	}
	if opts.MaxStoredDatasets <= 0 {
		opts.MaxStoredDatasets = opts.Config.Storage.MaxDatasets
	}
	if opts.MaxStoredDatasets <= 0 {
		opts.MaxStoredDatasets = 1000
	}
	if opts.RunRetention <= 0 && opts.Config.Storage.RetentionHours > 0 {
		opts.RunRetention = time.Duration(opts.Config.Storage.RetentionHours) * time.Hour
	}
	if opts.RunRetention <= 0 {
		opts.RunRetention = 24 * time.Hour
	}
	if opts.RateLimit <= 0 {
		opts.RateLimit = 60
	}
	softwareVersion := strings.TrimSpace(opts.SoftwareVersion)
	if softwareVersion == "" {
		softwareVersion = "dev"
	}
	st := opts.Store
	ownsStore := false
	if st == nil {
		storeOpts := store.Options{
			MaxRuns:     opts.MaxStoredRuns,
			MaxDatasets: opts.MaxStoredDatasets,
			Retention:   opts.RunRetention,
		}
		mode := opts.Config.Storage.Mode
		if mode == "" {
			mode = config.StorageModeMemory
		}
		switch mode {
		case config.StorageModeMemory:
			st = store.NewMemoryStore(storeOpts)
		case config.StorageModeFile:
			st, err = store.NewFileStore(opts.Config.Storage.Path, storeOpts)
			if err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("api: unknown storage mode %q", mode)
		}
		ownsStore = true
	}
	if !opts.SkipRecovery {
		if recovered, recErr := st.RecoverInFlight(context.Background(), time.Now().UTC()); recErr != nil {
			if ownsStore {
				_ = st.Close()
			}
			return nil, recErr
		} else if recovered > 0 {
			slog.Info("recovered interrupted in-flight runs on startup", "count", recovered)
		}
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 4 {
		workers = 4
	}
	s := &Server{store: st, ownsStore: ownsStore, cancels: make(map[string]context.CancelFunc), limit: opts.RateLimit, clients: make(map[string]bucket), semaphore: make(chan struct{}, workers), enableUI: opts.EnableUI || opts.Config.ServeUI, keys: make(map[string]config.APIKeyConfig), authenticator: authenticator, softwareVersion: softwareVersion}
	if opts.Config.Auth.Mode == config.AuthModeOIDC {
		s.uiOIDC = opts.Config.Auth.OIDC
	}
	s.uiAuthMode = opts.Config.Auth.Mode
	if opts.Config.Audit.Enabled {
		s.auditSink = audit.NewFileSink(opts.Config.Audit.Sink)
		s.strictAudit = true
	}
	for _, k := range opts.Config.Auth.APIKeys {
		s.keys[k.KeyHash] = k
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)
	mux.HandleFunc("POST /v1/valuations", s.valuation)
	mux.HandleFunc("POST /v1/valuations/sensitivity", s.valuationSensitivity)
	mux.HandleFunc("POST /v1/valuations/tornado", s.valuationTornado)
	mux.HandleFunc("POST /v1/valuations/scenarios", s.valuationScenarios)
	mux.HandleFunc("POST /v1/valuations/ddm", s.valuationDDM)
	mux.HandleFunc("POST /v1/valuations/monte-carlo", s.valuationMonteCarlo)
	mux.HandleFunc("POST /v1/valuations/football-field", s.valuationFootballField)
	mux.HandleFunc("POST /v1/valuations/multiples", s.simpleMultiples)
	mux.HandleFunc("POST /v1/valuations/dividend-income", s.dividendIncome)
	mux.HandleFunc("POST /v1/portfolio/pnl", s.portfolioPnL)
	mux.HandleFunc("POST /v1/portfolio/concentration", s.portfolioConcentration)
	mux.HandleFunc("POST /v1/portfolio/rebalance", s.portfolioRebalance)
	mux.HandleFunc("POST /v1/tools/real-return", s.realReturn)
	mux.HandleFunc("POST /v1/tools/compound-interest", s.compoundInterest)
	mux.HandleFunc("POST /v1/data/validate", s.validateData)
	mux.HandleFunc("POST /v1/imports", s.importData)
	mux.HandleFunc("GET /v1/imports", s.listImports)
	mux.HandleFunc("GET /v1/imports/{id}/validate", s.validateImport)
	mux.HandleFunc("DELETE /v1/imports/{id}", s.deleteImport)
	mux.HandleFunc("GET /v1/me", s.me)
	mux.HandleFunc("POST /v1/risk/var", s.varRisk)
	mux.HandleFunc("POST /v1/risk/dashboard", s.riskDashboard)
	mux.HandleFunc("POST /v1/risk/backtest", s.backtest)
	mux.HandleFunc("POST /v1/risk/stress", s.stress)
	mux.HandleFunc("POST /v1/risk/attribution", s.riskAttribution)
	mux.HandleFunc("GET /v1/runs", s.listRuns)
	mux.HandleFunc("GET /v1/runs/compare", s.compareRuns)
	mux.HandleFunc("GET /v1/runs/{id}", s.getRun)
	mux.HandleFunc("GET /v1/runs/{id}/report", s.getRunReport)
	mux.HandleFunc("DELETE /v1/runs/{id}", s.deleteRun)
	mux.HandleFunc("GET /metrics", s.metricsHandler)
	if s.enableUI {
		mux.HandleFunc("GET /ui-config", s.uiConfig)
		mux.Handle("GET /", webui.Handler())
	}
	s.http = &http.Server{Addr: addr, Handler: s.middleware(mux), ReadHeaderTimeout: duration(opts.ReadHeaderTimeout, 5*time.Second), ReadTimeout: duration(opts.ReadTimeout, 30*time.Second), WriteTimeout: duration(opts.WriteTimeout, 60*time.Second), IdleTimeout: duration(opts.IdleTimeout, 120*time.Second)}
	return s, nil
}

// Handler returns the configured handler for embedding or httptest use.
func (s *Server) Handler() http.Handler { return s.http.Handler }

// ListenAndServe starts the HTTP listener.
func (s *Server) ListenAndServe() error { return s.http.ListenAndServe() }

// Shutdown marks the service unready, cancels active local jobs, and drains HTTP requests.
func (s *Server) Shutdown(ctx context.Context) error {
	s.draining.Store(true)
	s.mu.Lock()
	for _, cancel := range s.cancels {
		if cancel != nil {
			cancel()
		}
	}
	s.mu.Unlock()
	if err := s.http.Shutdown(ctx); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { s.jobs.Wait(); close(done) }()
	select {
	case <-done:
		if s.ownsStore {
			return s.store.Close()
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func duration(v, fallback time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return fallback
}

type errorEnvelope struct {
	Error apiError `json:"error"`
}
type apiError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
	Retryable bool   `json:"retryable"`
}
type requestIDKey struct{}
type auditHashKey struct{}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.metrics.inFlight.Add(1)
		defer s.metrics.inFlight.Add(-1)
		s.metrics.requests.Add(1)
		id := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if len(id) == 0 || len(id) > 128 {
			id = randomID("req_")
		}
		w.Header().Set("X-Request-Id", id)
		defer func() {
			if recover() != nil {
				writeError(w, r, http.StatusInternalServerError, "ERR_INTERNAL", "internal server error", false)
			}
		}()
		r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id))
		requestHasher := sha256.New()
		if r.Body != nil {
			r.Body = io.NopCloser(io.TeeReader(r.Body, requestHasher))
		}
		r = r.WithContext(context.WithValue(r.Context(), auditHashKey{}, requestHasher))
		if strings.HasPrefix(r.URL.Path, "/v1/") || r.URL.Path == "/metrics" {
			principal, authErr := s.authenticator.Authenticate(r)
			if authErr != nil {
				if !s.auditDenied(r, id, http.StatusUnauthorized) && s.strictAudit {
					writeError(w, r, 500, "ERR_INTERNAL", "audit write failed", false)
					return
				}
				writeError(w, r, http.StatusUnauthorized, "ERR_UNAUTHORIZED", "valid bearer token or API key required", false)
				return
			}
			ident := identity{org: principal.OrgID, owner: principal.Subject, role: string(principal.Role)}
			if !authorized(ident.role, principal.Scopes, r.Method, r.URL.Path) {
				if !s.auditDenied(r, id, http.StatusForbidden) && s.strictAudit {
					writeError(w, r, 500, "ERR_INTERNAL", "audit write failed", false)
					return
				}
				writeError(w, r, http.StatusForbidden, "ERR_FORBIDDEN", "principal lacks permission for this operation", false)
				return
			}
			r = r.WithContext(auth.WithPrincipal(r.Context(), principal))
			r = r.WithContext(context.WithValue(r.Context(), identityKey{}, ident))
			// Read-only catalog and run-status requests are frequent UI polling
			// operations. Keep the quota for requests that start or change work.
			if strings.HasPrefix(r.URL.Path, "/v1/") && r.Method != http.MethodGet && !s.allow(ident.org+":"+ident.owner) {
				w.Header().Set("Retry-After", "1")
				writeError(w, r, http.StatusTooManyRequests, "ERR_RATE_LIMITED", "request rate limit exceeded", true)
				return
			}
		}
		if s.auditSink == nil || !strings.HasPrefix(r.URL.Path, "/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		rec := &responseCapture{header: make(http.Header)}
		next.ServeHTTP(rec, r)
		p, _ := auth.FromContext(r.Context())
		outcome := "succeeded"
		if rec.status >= 400 {
			outcome = "failed"
		}
		if r.Context().Err() != nil {
			outcome = "cancelled"
		}
		hasher, _ := r.Context().Value(auditHashKey{}).(hash.Hash)
		cfgHash, traceHash := "", ""
		if hasher != nil {
			cfgHash = hex.EncodeToString(hasher.Sum(nil))
		}
		if rec.body.Len() > 0 {
			digest := sha256.Sum256(rec.body.Bytes())
			traceHash = hex.EncodeToString(digest[:])
		}
		event := audit.Event{Timestamp: time.Now().UTC(), RequestID: id, Subject: p.Subject, OrgID: p.OrgID, Role: string(p.Role), AuthMethod: p.AuthMethod, Action: r.Method + " " + routeTemplate(r), Outcome: outcome, StatusCode: rec.status, DurationMS: time.Since(started).Milliseconds(), ConfigHash: cfgHash, TraceDigest: traceHash, Workers: cap(s.semaphore), SoftwareVersion: s.softwareVersion}
		if err := s.auditSink.Write(event); err != nil {
			slog.Error("audit event write failed", "request_id", id, "error", err)
			if s.strictAudit {
				rec = errorCapture(r, id)
			}
		}
		for k, vs := range rec.header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = w.Write(rec.body.Bytes())
	})
}

func (s *Server) auditDenied(r *http.Request, id string, status int) bool {
	if s.auditSink == nil || !strings.HasPrefix(r.URL.Path, "/v1/") {
		return true
	}
	err := s.auditSink.Write(audit.Event{Timestamp: time.Now().UTC(), RequestID: id, Action: r.Method + " " + routeTemplate(r), Outcome: "denied", StatusCode: status})
	if err != nil {
		slog.Error("audit event write failed", "request_id", id, "error", err)
	}
	return err == nil
}

type responseCapture struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (c *responseCapture) Header() http.Header { return c.header }
func (c *responseCapture) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}
func (c *responseCapture) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	return c.body.Write(b)
}
func errorCapture(r *http.Request, id string) *responseCapture {
	c := &responseCapture{header: make(http.Header), status: http.StatusInternalServerError}
	c.header.Set("Content-Type", "application/json")
	_ = json.NewEncoder(&c.body).Encode(errorEnvelope{Error: apiError{Code: "ERR_INTERNAL", Message: "audit write failed", RequestID: id}})
	return c
}
func routeTemplate(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, "/v1/runs/") {
		if r.URL.Path == "/v1/runs/compare" {
			return "/v1/runs/compare"
		}
		if strings.HasSuffix(r.URL.Path, "/report") {
			return "/v1/runs/{id}/report"
		}
		return "/v1/runs/{id}"
	}
	if strings.HasPrefix(r.URL.Path, "/v1/imports/") {
		if strings.HasSuffix(r.URL.Path, "/validate") {
			return "/v1/imports/{id}/validate"
		}
		return "/v1/imports/{id}"
	}
	return r.URL.Path
}

func authorized(role string, scopes []string, method, path string) bool {
	if !roleAuthorized(role, method, path) {
		return false
	}
	return scopeAuthorized(scopes, method, path)
}

func roleAuthorized(role, method, path string) bool {
	if path == "/v1/me" {
		return method == http.MethodGet && (role == "analyst" || role == "pm" || role == "auditor" || role == "admin")
	}
	if path == "/metrics" {
		return method == http.MethodGet && (role == "auditor" || role == "admin")
	}
	if path == "/v1/runs" {
		return method == http.MethodGet && (role == "analyst" || role == "pm" || role == "auditor" || role == "admin")
	}
	if strings.HasPrefix(path, "/v1/runs/") {
		if method == http.MethodGet {
			return role == "analyst" || role == "pm" || role == "auditor" || role == "admin"
		}
		return method == http.MethodDelete && (role == "analyst" || role == "pm" || role == "admin")
	}
	if strings.HasPrefix(path, "/v1/imports/") {
		if strings.HasSuffix(path, "/validate") && method == http.MethodGet {
			return role == "analyst" || role == "pm" || role == "auditor" || role == "admin"
		}
		return method == http.MethodDelete && (role == "analyst" || role == "pm" || role == "admin")
	}
	if path == "/v1/imports" {
		return (method == http.MethodGet || method == http.MethodPost) && (role == "analyst" || role == "pm" || role == "admin")
	}
	if path == "/v1/valuations" || path == "/v1/valuations/sensitivity" || path == "/v1/valuations/tornado" || path == "/v1/valuations/scenarios" || path == "/v1/valuations/ddm" || path == "/v1/valuations/monte-carlo" || path == "/v1/valuations/football-field" || path == "/v1/valuations/multiples" || path == "/v1/valuations/dividend-income" || path == "/v1/portfolio/pnl" || path == "/v1/portfolio/concentration" || path == "/v1/portfolio/rebalance" || path == "/v1/tools/real-return" || path == "/v1/tools/compound-interest" || path == "/v1/data/validate" || path == "/v1/risk/var" || path == "/v1/risk/dashboard" || path == "/v1/risk/backtest" || path == "/v1/risk/stress" || path == "/v1/risk/attribution" {
		return method == http.MethodPost && (role == "analyst" || role == "pm" || role == "admin")
	}
	return false
}

// scopeAuthorized enforces coarse scopes ("read", "write", "admin", "*") when
// a principal carries explicit scope claims. Principals without scopes rely on
// RBAC role authorization alone for backwards compatibility.
func scopeAuthorized(scopes []string, method, path string) bool {
	if len(scopes) == 0 || path == "/v1/me" {
		return true
	}
	need := "write"
	if method == http.MethodGet {
		need = "read"
	}
	for _, s := range scopes {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "*", "admin", need:
			return true
		}
	}
	return false
}

func (s *Server) metricsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "equilens_http_requests_total %d\nequilens_http_in_flight %d\n", s.metrics.requests.Load(), s.metrics.inFlight.Load())
}
func (s *Server) ui(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, "<!doctype html><html><head><meta charset=utf-8><title>Equilens</title></head><body><main><h1>Equilens</h1><p>HTTP API is ready.</p><a href='/healthz'>Health</a></main></body></html>")
}

func (s *Server) uiConfig(w http.ResponseWriter, _ *http.Request) {
	if s.uiAuthMode != config.AuthModeOIDC {
		writeJSON(w, http.StatusOK, map[string]any{"auth_mode": s.uiAuthMode})
		return
	}
	clientID := s.uiOIDC.ClientID
	if clientID == "" {
		clientID = s.uiOIDC.Audience
	}
	writeJSON(w, http.StatusOK, map[string]any{"auth_mode": "oidc", "issuer_url": s.uiOIDC.IssuerURL, "client_id": clientID})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "ERR_UNAUTHORIZED", "authentication required", false)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subject": p.Subject, "org_id": p.OrgID, "role": p.Role, "auth_method": p.AuthMethod})
}

func (s *Server) allow(client string) bool {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.clients[client]
	if b.updated.IsZero() {
		b.tokens = float64(s.limit)
		b.updated = now
	}
	b.tokens += now.Sub(b.updated).Seconds() * float64(s.limit) / 60
	if b.tokens > float64(s.limit) {
		b.tokens = float64(s.limit)
	}
	b.updated = now
	if b.tokens < 1 {
		s.clients[client] = b
		return false
	}
	b.tokens--
	s.clients[client] = b
	return true
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if s.draining.Load() {
		writeError(w, r, http.StatusServiceUnavailable, "ERR_NOT_READY", "server is draining", true)
		return
	}
	if err := s.store.Health(r.Context()); err != nil {
		slog.Error("storage health check failed", "error", err)
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "storage backend is unavailable", true)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

type valuationRequest struct {
	Ticker string              `json:"ticker"`
	Async  bool                `json:"async,omitempty"`
	Inputs valuation.DCFInputs `json:"inputs"`
}

func (s *Server) valuation(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req valuationRequest
	if err := decodeStrict(r.Body, &req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return
	}
	if req.Ticker == "" {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "ticker is required", false)
		return
	}
	if req.Async {
		run, err := s.enqueue(r.Context(), req)
		if err != nil {
			w.Header().Set("Retry-After", "1")
			if errors.Is(err, store.ErrFull) {
				writeError(w, r, http.StatusServiceUnavailable, "ERR_OVERLOADED", "run store is full", true)
			} else {
				writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "run store is unavailable", true)
			}
			return
		}
		w.Header().Set("Location", "/v1/runs/"+run.ID)
		writeJSON(w, http.StatusAccepted, map[string]any{"run_id": run.ID, "status": store.StatusPending, "poll_url": "/v1/runs/" + run.ID, "created_at": run.CreatedAt})
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()
	result, err := valuation.CalculateDCF(req.Inputs)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": makeDCFReport(req, result, "", s.softwareVersion), "result": result})
}

func makeDCFReport(req valuationRequest, result valuation.DCFResult, runID, version string) *report.Report {
	if strings.TrimSpace(version) == "" {
		version = "dev"
	}
	encoded, _ := json.Marshal(struct {
		Ticker string              `json:"ticker"`
		Inputs valuation.DCFInputs `json:"inputs"`
	}{req.Ticker, req.Inputs})
	hash := sha256.Sum256(encoded)
	meta := report.Metadata{Title: "DCF Valuation — " + req.Ticker, RunID: runID, Ticker: req.Ticker, GeneratedAt: time.Now().UTC(), SoftwareVersion: version, ConfigHash: hex.EncodeToString(hash[:]), Workers: runtime.GOMAXPROCS(0), BaseCurrency: result.Valuation.Currency}
	r := report.NewReport(meta)
	r.Trace = append([]fin.TraceStep(nil), result.Valuation.Trace...)
	r.Warnings = append(r.Warnings, result.Valuation.Warnings...)
	execMetrics := []report.MetricRow{{Label: "Per-share value", Value: fmt.Sprintf("%.6g", result.Valuation.PerShare), Currency: string(result.Valuation.Currency)}, {Label: "Equity value", Value: fmt.Sprintf("%.6g", result.Valuation.EquityValue), Currency: string(result.Valuation.Currency)}}
	if result.MarginOfSafety != nil {
		execMetrics = append(execMetrics, report.MetricRow{Label: "Current price", Value: fmt.Sprintf("%.6g", result.MarginOfSafety.CurrentPrice), Currency: string(result.Valuation.Currency)})
		execMetrics = append(execMetrics, report.MetricRow{Label: "Upside vs. price", Value: fmt.Sprintf("%.2f%%", result.MarginOfSafety.UpsidePct*100)})
		if result.MarginOfSafety.MarginOfSafetyPct != nil {
			execMetrics = append(execMetrics, report.MetricRow{Label: "Margin of safety", Value: fmt.Sprintf("%.2f%%", *result.MarginOfSafety.MarginOfSafetyPct*100)})
		}
		execMetrics = append(execMetrics, report.MetricRow{Label: "Price status", Value: string(result.MarginOfSafety.Status)})
	}
	r.ExecutiveSummary = report.Section{ID: "executive_summary", Title: "Executive Summary", Available: true, Metrics: execMetrics}
	r.DCFBreakdown = report.Section{ID: "dcf_breakdown", Title: "DCF Breakdown", Available: true, Note: "Detailed forecast is included in result.", Metrics: []report.MetricRow{{Label: "Enterprise value", Value: fmt.Sprintf("%.6g", result.Valuation.EnterpriseValue), Currency: string(result.Valuation.Currency)}, {Label: "Present value of terminal value", Value: fmt.Sprintf("%.6g", result.PresentValueOfTerminal), Currency: string(result.Valuation.Currency)}}}
	inputs := req.Inputs
	add := func(name string, value float64, unit string) {
		r.Assumptions = append(r.Assumptions, report.Assumption{Name: name, Value: strconv.FormatFloat(value, 'g', -1, 64), Unit: unit, Source: "API input"})
	}
	addDriver := func(name string, driver config.DriverSpec, unit string) {
		value := driverSummary(driver)
		r.Assumptions = append(r.Assumptions, report.Assumption{Name: name, Value: value, Unit: unit, Source: "API input"})
	}
	add("Base revenue", inputs.BaseRevenue, string(inputs.Currency))
	addDriver("Revenue growth", inputs.Config.Drivers.RevenueGrowth, "annual decimal")
	add("Terminal growth", inputs.Config.Terminal.Growth, "annual decimal")
	addDriver("EBIT margin", inputs.Config.Drivers.EBITMargin, "revenue fraction")
	addDriver("D&A / sales", inputs.Config.Drivers.DAToSales, "revenue fraction")
	add("Tax rate", inputs.TaxRate, "fraction")
	addDriver("CapEx / sales", inputs.Config.Drivers.CapexToSales, "revenue fraction")
	addDriver("NWC / sales", inputs.Config.Drivers.NWCToSales, "revenue fraction")
	add("Discount rate", inputs.DiscountRate, "annual decimal")
	add("Debt", inputs.Debt, string(inputs.Currency))
	add("Cash", inputs.Cash, string(inputs.Currency))
	add("Minority interest", inputs.MinorityInterest, string(inputs.Currency))
	add("Preferred equity", inputs.PreferredEquity, string(inputs.Currency))
	add("Diluted shares", inputs.DilutedShares, "shares")
	if inputs.CurrentPrice != nil {
		add("Current price", *inputs.CurrentPrice, string(inputs.Currency))
	}
	add("Forecast years", float64(inputs.Config.ForecastYears), "years")
	add("Fade years", float64(inputs.Config.FadeYears), "years")
	r.Assumptions = append(r.Assumptions,
		report.Assumption{Name: "Cash flow", Value: string(inputs.CashFlow), Source: "API input"},
		report.Assumption{Name: "Terminal method", Value: string(inputs.Config.Terminal.Method), Source: "API input"},
		report.Assumption{Name: "Mid-year convention", Value: strconv.FormatBool(inputs.Config.MidYearConvention), Source: "API input"},
	)
	return r
}

func driverSummary(driver config.DriverSpec) string {
	if driver.Constant != nil {
		return strconv.FormatFloat(*driver.Constant, 'g', -1, 64)
	}
	if len(driver.Values) > 0 {
		values := make([]string, len(driver.Values))
		for i, value := range driver.Values {
			values[i] = strconv.FormatFloat(value, 'g', -1, 64)
		}
		return strings.Join(values, ", ")
	}
	if driver.Start != nil && driver.End != nil {
		return strconv.FormatFloat(*driver.Start, 'g', -1, 64) + " → " + strconv.FormatFloat(*driver.End, 'g', -1, 64)
	}
	return "not supplied"
}

type varRequest struct {
	Method         string                `json:"method"`
	DatasetID      string                `json:"dataset_id,omitempty"`
	Returns        []float64             `json:"returns"`
	Confidence     []float64             `json:"confidence_levels"`
	HorizonDays    int                   `json:"horizon_days"`
	PortfolioValue float64               `json:"portfolio_value"`
	Means          []float64             `json:"means,omitempty"`
	Weights        []float64             `json:"weights,omitempty"`
	Covariance     [][]float64           `json:"covariance,omitempty"`
	Simulations    int                   `json:"simulations,omitempty"`
	Seed           uint64                `json:"seed,omitempty"`
	Innovations    config.InnovationDist `json:"innovations,omitempty"`
	DoF            float64               `json:"dof,omitempty"`
}

type backtestRequest struct {
	DatasetID        string    `json:"dataset_id,omitempty"`
	Returns          []float64 `json:"returns"`
	Dates            []string  `json:"dates"`
	EstimationWindow int       `json:"estimation_window"`
	Confidence       float64   `json:"confidence_level"`
	Method           string    `json:"method"`
}

type dashboardRequest struct {
	DatasetID        string    `json:"dataset_id,omitempty"`
	Returns          []float64 `json:"returns,omitempty"`
	Dates            []string  `json:"dates,omitempty"`
	Confidence       float64   `json:"confidence_level"`
	Horizon          int       `json:"horizon_days"`
	PortfolioValue   float64   `json:"portfolio_value"`
	EstimationWindow int       `json:"estimation_window,omitempty"`
	Method           string    `json:"method,omitempty"`
	PeriodsPerYear   int       `json:"periods_per_year,omitempty"`
}

func (s *Server) riskDashboard(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req dashboardRequest
	if err := decodeStrict(r.Body, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		return
	}
	if req.DatasetID != "" {
		ident, _ := r.Context().Value(identityKey{}).(identity)
		ds, err := s.store.GetDataset(r.Context(), req.DatasetID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "price dataset not found for this user", false)
				return
			}
			writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
			return
		}
		if ds.OrgID != ident.org || ds.OwnerID != ident.owner || ds.Kind != "prices" {
			writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "price dataset not found for this user", false)
			return
		}
		series, err := risk.ComputeReturns(ds.Prices, risk.ReturnSimple)
		if err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
			return
		}
		req.Returns, req.Dates = series.Values(), make([]string, len(series.Points))
		for i, p := range series.Points {
			req.Dates[i] = string(p.Date)
		}
	}
	if len(req.Returns) < 2 || (len(req.Dates) != 0 && len(req.Dates) != len(req.Returns)) || req.Confidence <= 0 || req.Confidence >= 1 || req.Horizon < 1 || req.PortfolioValue <= 0 {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "returns, confidence_level, horizon_days and positive portfolio_value are required", false)
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()
	if len(req.Dates) == 0 {
		start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		req.Dates = make([]string, len(req.Returns))
		for i := range req.Dates {
			req.Dates[i] = start.AddDate(0, 0, i).Format("2006-01-02")
		}
	}
	pts := make([]risk.ReturnPoint, len(req.Returns))
	for i, v := range req.Returns {
		pts[i] = risk.ReturnPoint{Date: fin.Date(req.Dates[i]), Value: v}
	}
	series := risk.ReturnSeries{Kind: risk.ReturnSimple, Points: pts}
	varResult, err := risk.HistoricalVaRES(series, []float64{req.Confidence}, req.Horizon, req.PortfolioValue)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	drawdown, err := risk.ComputeDrawdownFromReturns(series, req.PortfolioValue, 5)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	ppy := req.PeriodsPerYear
	if ppy == 0 {
		ppy = 252
	}
	ratios, err := risk.ComputePerformanceRatios(series, risk.RatiosConfig{PeriodsPerYear: ppy})
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	response := map[string]any{"var": varResult, "drawdown": drawdown, "performance": ratios}
	window := req.EstimationWindow
	if window == 0 {
		window = mathMinInt(252, len(req.Returns)-2)
	}
	if window >= 2 && window+2 <= len(req.Returns) {
		method := strings.ToLower(req.Method)
		estimator := risk.HistoricalVaREstimator
		if method == "parametric" {
			estimator = risk.ParametricNormalVaREstimator
		} else if method != "" && method != "historical" {
			writeError(w, r, 400, "ERR_VALIDATION", "method must be historical or parametric", false)
			return
		}
		bt, e := risk.RollingVaRBacktest(series, window, req.Confidence, estimator)
		if e != nil {
			writeError(w, r, 422, "ERR_DOMAIN_RULE", e.Error(), false)
			return
		}
		response["backtest"] = bt
	}
	writeJSON(w, http.StatusOK, response)
}

func mathMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (s *Server) backtest(w http.ResponseWriter, r *http.Request) {
	var req backtestRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if req.DatasetID != "" {
		ident, _ := r.Context().Value(identityKey{}).(identity)
		ds, err := s.store.GetDataset(r.Context(), req.DatasetID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "price dataset not found for this user", false)
				return
			}
			writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
			return
		}
		if ds.OrgID != ident.org || ds.OwnerID != ident.owner || ds.Kind != "prices" {
			writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "price dataset not found for this user", false)
			return
		}
		series, err := risk.ComputeReturns(ds.Prices, risk.ReturnSimple)
		if err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
			return
		}
		req.Returns, req.Dates = series.Values(), make([]string, len(series.Points))
		for i, p := range series.Points {
			req.Dates[i] = string(p.Date)
		}
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()
	if len(req.Returns) < 4 || len(req.Returns) != len(req.Dates) || req.EstimationWindow < 2 || req.EstimationWindow+2 > len(req.Returns) {
		writeError(w, r, 400, "ERR_VALIDATION", "returns, dates and a valid estimation_window are required", false)
		return
	}
	pts := make([]risk.ReturnPoint, len(req.Returns))
	for i := range pts {
		pts[i] = risk.ReturnPoint{Date: fin.Date(req.Dates[i]), Value: req.Returns[i]}
	}
	method := strings.ToLower(req.Method)
	estimator := risk.HistoricalVaREstimator
	if method == "parametric" {
		estimator = risk.ParametricNormalVaREstimator
	} else if method != "" && method != "historical" {
		writeError(w, r, 400, "ERR_VALIDATION", "method must be historical or parametric", false)
		return
	}
	res, err := risk.RollingVaRBacktest(risk.ReturnSeries{Kind: risk.ReturnSimple, Points: pts}, req.EstimationWindow, req.Confidence, estimator)
	if err != nil {
		writeError(w, r, 422, "ERR_DOMAIN_RULE", "backtest inputs do not satisfy domain requirements", false)
		return
	}
	writeJSON(w, 200, res)
}

type stressRequest struct {
	Mode           string                        `json:"mode"`
	Tickers        []string                      `json:"tickers"`
	Weights        []float64                     `json:"weights"`
	Shocks         []risk.FactorShock            `json:"shocks"`
	Betas          map[string]map[string]float64 `json:"betas"`
	BetaSource     string                        `json:"beta_source"`
	PortfolioValue float64                       `json:"portfolio_value"`
	Returns        map[string]risk.ReturnSeries  `json:"returns"`
	StartDate      fin.Date                      `json:"start_date"`
	EndDate        fin.Date                      `json:"end_date"`
	TargetLoss     float64                       `json:"target_loss"`
	Sensitivities  []float64                     `json:"sensitivities"`
	MaxAbsShock    float64                       `json:"max_abs_shock"`
	Tolerance      float64                       `json:"tolerance"`
}

func (s *Server) stress(w http.ResponseWriter, r *http.Request) {
	var req stressRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()
	var result any
	var err error
	switch req.Mode {
	case "historical":
		result, err = risk.RunHistoricalStress("api", req.Tickers, req.Weights, req.Returns, req.StartDate, req.EndDate, req.PortfolioValue)
	case "factor":
		result, err = risk.RunFactorStress("api", req.Tickers, req.Weights, req.Shocks, req.Betas, req.BetaSource, req.PortfolioValue)
	case "reverse":
		result, err = risk.RunReverseStress(req.Tickers, req.Weights, req.Sensitivities, req.TargetLoss, req.MaxAbsShock, req.Tolerance)
	default:
		writeError(w, r, 400, "ERR_VALIDATION", "mode must be historical, factor, or reverse", false)
		return
	}
	if err != nil {
		writeError(w, r, 422, "ERR_DOMAIN_RULE", "stress inputs do not satisfy domain requirements", false)
		return
	}
	writeJSON(w, 200, result)
}
func decodeRequest(w http.ResponseWriter, r *http.Request, v any) bool {
	if !jsonContentType(r) {
		writeError(w, r, 415, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := decodeStrict(r.Body, v); err != nil {
		var me *http.MaxBytesError
		if errors.As(err, &me) {
			writeError(w, r, 413, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, 400, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return false
	}
	return true
}

func (s *Server) varRisk(w http.ResponseWriter, r *http.Request) {
	if !jsonContentType(r) {
		writeError(w, r, http.StatusUnsupportedMediaType, "ERR_UNSUPPORTED_MEDIA_TYPE", "content type must be application/json", false)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req varRequest
	if err := decodeStrict(r.Body, &req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "request body exceeds limit", false)
		} else {
			writeError(w, r, http.StatusBadRequest, "ERR_INVALID_JSON", "request body must contain one valid JSON object", false)
		}
		return
	}
	if req.DatasetID != "" {
		ident, _ := r.Context().Value(identityKey{}).(identity)
		ds, err := s.store.GetDataset(r.Context(), req.DatasetID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "price dataset not found for this user", false)
				return
			}
			writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
			return
		}
		if ds.OrgID != ident.org || ds.OwnerID != ident.owner || len(ds.Prices) < 2 {
			writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "price dataset not found for this user", false)
			return
		}
		series, err := risk.ComputeReturns(ds.Prices, risk.ReturnSimple)
		if err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
			return
		}
		req.Returns = series.Values()
	}
	methodName := strings.ToLower(req.Method)
	if (methodName != "monte_carlo" && len(req.Returns) < 2) || len(req.Confidence) == 0 || req.HorizonDays < 1 || req.PortfolioValue < 0 {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "returns, confidence levels, horizon and portfolio value are required", false)
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()
	var result risk.VaRESResult
	var err error
	switch strings.ToLower(req.Method) {
	case "monte_carlo":
		n := len(req.Means)
		if n == 0 || len(req.Weights) != n || len(req.Covariance) != n {
			writeError(w, r, 400, "ERR_VALIDATION", "means, weights and square covariance are required for monte_carlo", false)
			return
		}
		flat := make([]float64, 0, n*n)
		for _, row := range req.Covariance {
			if len(row) != n {
				writeError(w, r, 400, "ERR_VALIDATION", "covariance must be square", false)
				return
			}
			flat = append(flat, row...)
		}
		var cov linalg.Matrix
		cov, err = linalg.NewMatrix(n, n, flat)
		if err == nil {
			result, err = risk.MonteCarloVaRES(r.Context(), risk.MonteCarloVaRESConfig{Means: req.Means, Weights: req.Weights, Covariance: cov, Simulations: req.Simulations, HorizonDays: req.HorizonDays, Confidences: req.Confidence, PortfolioValue: req.PortfolioValue, Innovations: req.Innovations, DoF: req.DoF, Seed: req.Seed})
		}
	case "historical":
		points := make([]risk.ReturnPoint, len(req.Returns))
		for i, v := range req.Returns {
			points[i].Value = v
		}
		result, err = risk.HistoricalVaRES(risk.ReturnSeries{Kind: risk.ReturnSimple, Points: points}, req.Confidence, req.HorizonDays, req.PortfolioValue)
	case "parametric", "parametric_normal":
		result, err = risk.ParametricNormalVaRES(req.Returns, req.Confidence, req.HorizonDays, req.PortfolioValue)
	case "cornish_fisher":
		result, err = risk.CornishFisherVaRES(req.Returns, req.Confidence, req.HorizonDays, req.PortfolioValue)
	default:
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "method must be historical, parametric, cornish_fisher, or monte_carlo", false)
		return
	}
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) enqueue(parent context.Context, req valuationRequest) (store.RunRecord, error) {
	now := time.Now().UTC()
	id := randomID("run_")
	ctx, cancel := context.WithCancel(context.Background())
	select {
	case s.semaphore <- struct{}{}:
	default:
		cancel()
		return store.RunRecord{}, store.ErrFull
	}
	ident, _ := parent.Value(identityKey{}).(identity)
	rec := store.RunRecord{ID: id, Status: store.StatusPending, CreatedAt: now, UpdatedAt: now, OrgID: ident.org, OwnerID: ident.owner}
	if err := s.store.PutRun(parent, rec); err != nil {
		cancel()
		<-s.semaphore
		return store.RunRecord{}, err
	}
	s.mu.Lock()
	s.cancels[id] = cancel
	s.mu.Unlock()
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer func() { <-s.semaphore }()
		defer func() {
			s.mu.Lock()
			delete(s.cancels, id)
			s.mu.Unlock()
		}()
		cur, err := s.store.GetRun(context.Background(), id)
		if err != nil || cur.Status != store.StatusPending {
			return
		}
		cur.Status = store.StatusRunning
		cur.UpdatedAt = time.Now().UTC()
		if err := s.store.UpdateRun(context.Background(), cur); err != nil {
			slog.Error("failed to mark run running", "run_id", id, "error", err)
			return
		}
		result, calcErr := valuation.CalculateDCF(req.Inputs)
		cur.UpdatedAt = time.Now().UTC()
		if ctx.Err() != nil {
			cur.Status = store.StatusCancelled
		} else if calcErr != nil {
			cur.Status = store.StatusFailed
			cur.Error = "valuation failed"
		} else {
			cur.Status = store.StatusSucceeded
			cur.Result = &result
			cur.Report = makeDCFReport(req, result, cur.ID, s.softwareVersion)
		}
		if err := s.store.UpdateRun(context.Background(), cur); err != nil {
			slog.Error("failed to persist completed run", "run_id", id, "error", err)
		}
	}()
	return rec, nil
}

func (s *Server) acquire(w http.ResponseWriter, r *http.Request) bool {
	select {
	case s.semaphore <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "1")
		writeError(w, r, http.StatusServiceUnavailable, "ERR_OVERLOADED", "calculation capacity is full", true)
		return false
	}
}

type sensitivityRequest struct {
	Inputs valuation.DCFInputs    `json:"inputs"`
	Grid   config.SensitivityGrid `json:"grid"`
}

func (s *Server) valuationSensitivity(w http.ResponseWriter, r *http.Request) {
	var req sensitivityRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if req.Grid.Steps > 25 {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "sensitivity steps must be <= 25 for API requests", false)
		return
	}
	if !s.acquire(w, r) {
		return
	}
	defer func() { <-s.semaphore }()
	res, err := valuation.CalculateSensitivityGrid(r.Context(), req.Inputs, req.Grid, cap(s.semaphore))
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_DOMAIN_RULE", err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	tickerFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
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
	ownerFilter := ident.owner
	if ident.role == "auditor" || ident.role == "admin" {
		ownerFilter = ""
	}
	records, err := s.store.ListRuns(r.Context(), ident.org, ownerFilter)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "run store is unavailable", true)
		return
	}
	items := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		if statusFilter != "" && strings.ToLower(rec.Status) != statusFilter {
			continue
		}
		if tickerFilter != "" {
			if rec.Report == nil || strings.ToUpper(strings.TrimSpace(rec.Report.Metadata.Ticker)) != tickerFilter {
				continue
			}
		}
		item := map[string]any{
			"run_id":     rec.ID,
			"status":     rec.Status,
			"created_at": rec.CreatedAt,
			"updated_at": rec.UpdatedAt,
			"owner_id":   rec.OwnerID,
		}
		if rec.Report != nil {
			item["ticker"] = rec.Report.Metadata.Ticker
			item["title"] = rec.Report.Metadata.Title
		}
		if rec.Result != nil {
			item["per_share"] = rec.Result.Valuation.PerShare
			item["currency"] = rec.Result.Valuation.Currency
		}
		if rec.Error != "" {
			item["error"] = rec.Error
		}
		items = append(items, item)
		if limit > 0 && len(items) >= limit {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": items})
}

func (s *Server) getRunReport(w http.ResponseWriter, r *http.Request) {
	rec, err := s.store.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, "ERR_NOT_FOUND", "run not found", false)
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "run store is unavailable", true)
		return
	}
	if !sameTenant(r, rec) {
		writeError(w, r, http.StatusNotFound, "ERR_NOT_FOUND", "run not found", false)
		return
	}
	ident, _ := r.Context().Value(identityKey{}).(identity)
	if (ident.role == "analyst" || ident.role == "pm") && rec.OwnerID != ident.owner {
		writeError(w, r, http.StatusForbidden, "ERR_FORBIDDEN", "run is outside the caller scope", false)
		return
	}
	if rec.Report == nil {
		writeError(w, r, http.StatusConflict, "ERR_REPORT_UNAVAILABLE", "run does not have a completed report", false)
		return
	}
	rawFmt := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if rawFmt == "" {
		rawFmt = "json"
	}
	format := report.Format(rawFmt)
	if err := format.Validate(); err != nil {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "format must be json, table, csv, md, or html", false)
		return
	}
	out, err := report.Render(rec.Report, format)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "ERR_INTERNAL", "failed to render report", false)
		return
	}
	ct := "application/json"
	ext := "json"
	switch format {
	case report.FormatHTML:
		ct = "text/html; charset=utf-8"
		ext = "html"
	case report.FormatMD:
		ct = "text/markdown; charset=utf-8"
		ext = "md"
	case report.FormatCSV:
		ct = "text/csv; charset=utf-8"
		ext = "csv"
	case report.FormatTable:
		ct = "text/plain; charset=utf-8"
		ext = "txt"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", rec.ID+"."+ext))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	rec, err := s.store.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, "ERR_NOT_FOUND", "run not found", false)
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "run store is unavailable", true)
		return
	}
	if !sameTenant(r, rec) {
		writeError(w, r, http.StatusNotFound, "ERR_NOT_FOUND", "run not found", false)
		return
	}
	ident, _ := r.Context().Value(identityKey{}).(identity)
	if (ident.role == "analyst" || ident.role == "pm") && rec.OwnerID != ident.owner {
		writeError(w, r, http.StatusForbidden, "ERR_FORBIDDEN", "run is outside the caller scope", false)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) deleteRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.store.GetRun(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, "ERR_NOT_FOUND", "run not found", false)
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "run store is unavailable", true)
		return
	}
	if !sameTenant(r, rec) {
		writeError(w, r, http.StatusNotFound, "ERR_NOT_FOUND", "run not found", false)
		return
	}
	ident, _ := r.Context().Value(identityKey{}).(identity)
	if ident.role != "admin" && rec.OwnerID != ident.owner {
		writeError(w, r, http.StatusForbidden, "ERR_FORBIDDEN", "only the run owner may delete it", false)
		return
	}
	s.mu.Lock()
	cancel := s.cancels[id]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if rec.Status == store.StatusPending || rec.Status == store.StatusRunning {
		rec.Status = store.StatusCancelled
		rec.UpdatedAt = time.Now().UTC()
		if err := s.store.UpdateRun(r.Context(), rec); err != nil && !errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "run store is unavailable", true)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"run_id": rec.ID, "status": rec.Status})
		return
	}
	if err := s.store.DeleteRun(r.Context(), id); err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "run store is unavailable", true)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"run_id": rec.ID, "status": rec.Status})
}

func sameTenant(r *http.Request, rec store.RunRecord) bool {
	ident, _ := r.Context().Value(identityKey{}).(identity)
	return rec.OrgID == ident.org
}

func decodeStrict(r io.Reader, v any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}
func jsonContentType(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]), "application/json")
}
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, retryable bool) {
	id, _ := r.Context().Value(requestIDKey{}).(string)
	writeJSON(w, status, errorEnvelope{Error: apiError{Code: code, Message: message, RequestID: id, Retryable: retryable}})
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func randomID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + time.Now().UTC().Format("20060102150405.000000000")
	}
	return prefix + hex.EncodeToString(b[:])
}

// Address returns the configured listener address.
func (s *Server) Address() net.Addr {
	if s.http.Addr == "" {
		return nil
	}
	a, _ := net.ResolveTCPAddr("tcp", s.http.Addr)
	return a
}
