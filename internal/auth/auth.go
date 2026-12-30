// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package auth authenticates HTTP requests and carries immutable principals.
package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/equilens/equilens/internal/config"
)

var ErrUnauthenticated = errors.New("authentication required")

type Principal struct {
	Subject    string
	OrgID      string
	Role       config.Role
	AuthMethod string
	Scopes     []string
	Portfolios []string
}

type Authenticator interface {
	Authenticate(*http.Request) (Principal, error)
}
type contextKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	p.Scopes = append([]string(nil), p.Scopes...)
	p.Portfolios = append([]string(nil), p.Portfolios...)
	return context.WithValue(ctx, contextKey{}, p)
}
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(contextKey{}).(Principal)
	return p, ok
}

// NewAuthenticator builds the supported API-key and loopback-local authenticators.
func NewAuthenticator(cfg config.ServerConfig) (Authenticator, error) {
	if cfg.Auth.Mode == "" {
		cfg.Auth.Mode = config.AuthModeNone
	}
	if err := cfg.Auth.Mode.Validate(); err != nil {
		return nil, err
	}
	if cfg.Auth.Mode == config.AuthModeNone && !config.IsLoopbackAddr(cfg.Addr) {
		return nil, errors.New("auth: auth.mode=none requires loopback address")
	}
	if cfg.Auth.Mode == config.AuthModeOIDC {
		return nil, errors.New("auth: OIDC requires NewOIDCAuthenticator")
	}
	if cfg.Auth.Mode == config.AuthModeAPIKey && len(cfg.Auth.APIKeys) == 0 {
		return nil, errors.New("auth: at least one API key is required")
	}
	for _, k := range cfg.Auth.APIKeys {
		digest, err := hex.DecodeString(strings.TrimPrefix(k.KeyHash, "sha256:"))
		if !strings.HasPrefix(k.KeyHash, "sha256:") || err != nil || len(digest) != sha256.Size || strings.TrimSpace(k.Name) == "" || strings.TrimSpace(k.OrgID) == "" || k.Role.Validate() != nil {
			return nil, errors.New("auth: invalid API key configuration")
		}
	}
	return &authenticator{mode: cfg.Auth.Mode, keys: append([]config.APIKeyConfig(nil), cfg.Auth.APIKeys...)}, nil
}

type authenticator struct {
	mode config.AuthMode
	keys []config.APIKeyConfig
}

func (a *authenticator) Authenticate(r *http.Request) (Principal, error) {
	if a.mode == config.AuthModeNone {
		return Principal{Subject: "local-user", OrgID: "local", Role: config.RoleAdmin, AuthMethod: "none"}, nil
	}
	if strings.TrimSpace(r.Header.Get("Authorization")) != "" {
		return Principal{}, ErrUnauthenticated
	}
	key := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if key == "" {
		return Principal{}, ErrUnauthenticated
	}
	d := sha256.Sum256([]byte(key))
	candidate := []byte("sha256:" + fmtHex(d[:]))
	var found *config.APIKeyConfig
	for i := range a.keys {
		expected := []byte(a.keys[i].KeyHash)
		if len(expected) == len(candidate) && subtle.ConstantTimeCompare(candidate, expected) == 1 {
			found = &a.keys[i]
		}
	}
	if found == nil {
		return Principal{}, ErrUnauthenticated
	}
	return Principal{Subject: found.Name, OrgID: found.OrgID, Role: found.Role, AuthMethod: "api_key", Scopes: found.Scopes, Portfolios: found.Portfolios}, nil
}
func fmtHex(b []byte) string {
	const h = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[2*i] = h[v>>4]
		out[2*i+1] = h[v&15]
	}
	return string(out)
}
