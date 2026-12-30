// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package auth_test

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/equilens/equilens/internal/auth"
	"github.com/equilens/equilens/internal/config"
)

func TestLocalModeIgnoresCredentialsAndRequiresLoopback(t *testing.T) {
	a, err := auth.NewAuthenticator(config.ServerConfig{Addr: "127.0.0.1:8080", Auth: config.AuthConfig{Mode: config.AuthModeNone}})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer invalid")
	r.Header.Set("X-API-Key", "invalid")
	p, err := a.Authenticate(r)
	if err != nil || p.Subject != "local-user" || p.OrgID != "local" || p.Role != config.RoleAdmin {
		t.Fatalf("principal=%+v err=%v", p, err)
	}
	if _, err = auth.NewAuthenticator(config.ServerConfig{Addr: "0.0.0.0:8080", Auth: config.AuthConfig{Mode: config.AuthModeNone}}); err == nil {
		t.Fatal("non-loopback none mode accepted")
	}
}

func TestAPIKeyRotationAndTenantPrincipal(t *testing.T) {
	secret := "test-secret"
	sum := sha256.Sum256([]byte(secret))
	hash := fmt.Sprintf("sha256:%x", sum)
	cfg := config.ServerConfig{Addr: "0.0.0.0:8080", Auth: config.AuthConfig{Mode: config.AuthModeAPIKey, APIKeys: []config.APIKeyConfig{{Name: "pipeline-v1", KeyHash: hash, OrgID: "tenant-a", Role: config.RoleAnalyst}}}}
	a, err := auth.NewAuthenticator(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-API-Key", secret)
	p, err := a.Authenticate(r)
	if err != nil || p.Subject != "pipeline-v1" || p.OrgID != "tenant-a" || p.Role != config.RoleAnalyst {
		t.Fatalf("principal=%+v err=%v", p, err)
	}
	r.Header.Set("X-API-Key", "wrong")
	if _, err = a.Authenticate(r); err == nil {
		t.Fatal("invalid key accepted")
	}
}
