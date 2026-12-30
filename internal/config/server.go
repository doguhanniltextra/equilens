// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"net"
	"strings"
)

// AuthMode identifies the server authentication mode.
type AuthMode string

const (
	AuthModeNone   AuthMode = "none"
	AuthModeOIDC   AuthMode = "oidc"
	AuthModeAPIKey AuthMode = "api_key"
)

// Validate checks whether m is a supported authentication mode.
func (m AuthMode) Validate() error {
	switch m {
	case AuthModeNone, AuthModeOIDC, AuthModeAPIKey:
		return nil
	default:
		return fmt.Errorf("%w: unknown auth mode %q", ErrInvalidConfig, m)
	}
}

// Role identifies an RBAC role for API keys and OIDC principals.
type Role string

const (
	RoleAnalyst Role = "analyst"
	RolePM      Role = "pm"
	RoleAuditor Role = "auditor"
	RoleAdmin   Role = "admin"
)

// Validate checks whether r is a supported RBAC role.
func (r Role) Validate() error {
	switch r {
	case RoleAnalyst, RolePM, RoleAuditor, RoleAdmin:
		return nil
	default:
		return fmt.Errorf("%w: unknown role %q", ErrInvalidConfig, r)
	}
}

// ServerFileConfig is the top-level wrapper matching server.yaml ("server: ...").
type ServerFileConfig struct {
	Server ServerConfig `json:"server" yaml:"server"`
}

// StorageMode identifies the run and dataset persistence backend.
type StorageMode string

const (
	StorageModeMemory StorageMode = "memory"
	StorageModeFile   StorageMode = "file"
)

// Validate checks whether m is a supported storage backend mode.
func (m StorageMode) Validate() error {
	switch m {
	case StorageModeMemory, StorageModeFile:
		return nil
	default:
		return fmt.Errorf("%w: unknown storage mode %q", ErrInvalidConfig, m)
	}
}

// StorageConfig configures persistence for runs and imported datasets.
type StorageConfig struct {
	Mode           StorageMode `json:"mode" yaml:"mode"`
	Path           string      `json:"path,omitempty" yaml:"path,omitempty"`
	MaxRuns        int         `json:"max_runs,omitempty" yaml:"max_runs,omitempty"`
	MaxDatasets    int         `json:"max_datasets,omitempty" yaml:"max_datasets,omitempty"`
	RetentionHours int         `json:"retention_hours,omitempty" yaml:"retention_hours,omitempty"`
}

// ServerConfig configures the HTTP API server, embedded Web UI, auth, audit, and storage.
type ServerConfig struct {
	Addr    string        `json:"addr" yaml:"addr"`
	ServeUI bool          `json:"serve_ui" yaml:"serve_ui"`
	Auth    AuthConfig    `json:"auth" yaml:"auth"`
	Audit   AuditConfig   `json:"audit" yaml:"audit"`
	Storage StorageConfig `json:"storage,omitempty" yaml:"storage,omitempty"`
}

// AuthConfig configures authentication mode, OIDC, and hashed API keys.
type AuthConfig struct {
	Mode    AuthMode       `json:"mode" yaml:"mode"`
	OIDC    *OIDCConfig    `json:"oidc,omitempty" yaml:"oidc,omitempty"`
	APIKeys []APIKeyConfig `json:"api_keys,omitempty" yaml:"api_keys,omitempty"`
}

// OIDCConfig configures enterprise OIDC token verification.
type OIDCConfig struct {
	IssuerURL string `json:"issuer_url" yaml:"issuer_url"`
	Audience  string `json:"audience" yaml:"audience"`
	ClientID  string `json:"client_id,omitempty" yaml:"client_id,omitempty"`
	RoleClaim string `json:"role_claim" yaml:"role_claim"`
}

// APIKeyConfig defines a machine-to-machine API key entry.
// KeyHash must store a SHA-256 digest prefixed with "sha256:", never plaintext.
type APIKeyConfig struct {
	Name       string   `json:"name" yaml:"name"`
	KeyHash    string   `json:"key_hash" yaml:"key_hash"`
	OrgID      string   `json:"org_id" yaml:"org_id"`
	Role       Role     `json:"role" yaml:"role"`
	Scopes     []string `json:"scopes,omitempty" yaml:"scopes,omitempty"`
	Portfolios []string `json:"portfolios,omitempty" yaml:"portfolios,omitempty"`
}

// AuditConfig configures immutable calculation audit logging.
type AuditConfig struct {
	Enabled bool   `json:"enabled" yaml:"enabled"`
	Sink    string `json:"sink" yaml:"sink"`
}

// IsLoopbackAddr reports whether addr binds strictly to a loopback host
// (127.0.0.1, ::1, or localhost). Used to enforce that auth.mode: "none" is
// never exposed on non-loopback interfaces.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
