// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/equilens/equilens/internal/config"
)

// NewOIDCAuthenticator creates an RS256 verifier with bounded JWKS fetches and cache lifetime.
func NewOIDCAuthenticator(cfg config.OIDCConfig, keys []config.APIKeyConfig) (Authenticator, error) {
	issuer, err := url.ParseRequestURI(strings.TrimSpace(cfg.IssuerURL))
	if err != nil || issuer.Scheme != "https" || issuer.Host == "" || issuer.User != nil || strings.TrimSpace(cfg.Audience) == "" {
		return nil, errors.New("auth: HTTPS OIDC issuer and audience are required")
	}
	return &oidcAuth{cfg: cfg, keys: append([]config.APIKeyConfig(nil), keys...), client: &http.Client{Timeout: 5 * time.Second}, ttl: time.Hour, cooldown: 30 * time.Second, now: time.Now}, nil
}

type oidcAuth struct {
	cfg           config.OIDCConfig
	keys          []config.APIKeyConfig
	client        *http.Client
	ttl, cooldown time.Duration
	now           func() time.Time
	mu            sync.Mutex
	jwksURL       string
	fetched       time.Time
	refresh       time.Time
	rsaKeys       map[string]*rsa.PublicKey
}
type discovery struct {
	Issuer  string `json:"issuer"`
	JWKSURI string `json:"jwks_uri"`
}
type jwksDoc struct {
	Keys []struct {
		Kty string `json:"kty"`
		Kid string `json:"kid"`
		Alg string `json:"alg"`
		N   string `json:"n"`
		E   string `json:"e"`
	} `json:"keys"`
}

func (a *oidcAuth) Authenticate(r *http.Request) (Principal, error) {
	if strings.TrimSpace(r.Header.Get("X-API-Key")) != "" {
		if strings.TrimSpace(r.Header.Get("Authorization")) != "" {
			return Principal{}, ErrUnauthenticated
		}
		return (&authenticator{mode: config.AuthModeAPIKey, keys: a.keys}).Authenticate(r)
	}
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(h, "Bearer ") {
		return Principal{}, ErrUnauthenticated
	}
	parts := strings.Split(strings.TrimSpace(strings.TrimPrefix(h, "Bearer ")), ".")
	if len(parts) != 3 {
		return Principal{}, ErrUnauthenticated
	}
	var head struct{ Alg, Kid string }
	if decodePart(parts[0], &head) != nil || head.Alg != "RS256" || head.Kid == "" {
		return Principal{}, ErrUnauthenticated
	}
	key, err := a.key(r.Context(), head.Kid)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig) != nil {
		return Principal{}, ErrUnauthenticated
	}
	var c map[string]any
	if decodePart(parts[1], &c) != nil {
		return Principal{}, ErrUnauthenticated
	}
	if c["iss"] != a.cfg.IssuerURL || !audienceOK(c["aud"], a.cfg.Audience) {
		return Principal{}, ErrUnauthenticated
	}
	now := float64(a.now().Unix())
	skew := float64(30)
	if exp, ok := numeric(c["exp"]); !ok || now-skew > exp {
		return Principal{}, ErrUnauthenticated
	}
	if nbf, ok := numeric(c["nbf"]); ok && now+skew < nbf {
		return Principal{}, ErrUnauthenticated
	}
	if iat, ok := numeric(c["iat"]); ok && now+skew < iat {
		return Principal{}, ErrUnauthenticated
	}
	sub, _ := c["sub"].(string)
	org, _ := c["org_id"].(string)
	claim := a.cfg.RoleClaim
	if claim == "" {
		claim = "roles"
	}
	role := config.Role("")
	if roleText, ok := c[claim].(string); ok {
		role = config.Role(roleText)
	} else if roles, ok := c[claim].([]any); ok {
		for _, v := range roles {
			if text, ok := v.(string); !ok || config.Role(text).Validate() != nil {
				return Principal{}, ErrUnauthenticated
			} else {
				if role != "" {
					return Principal{}, ErrUnauthenticated
				}
				role = config.Role(text)
			}
		}
	}
	if sub == "" || org == "" || role.Validate() != nil {
		return Principal{}, ErrUnauthenticated
	}
	return Principal{Subject: sub, OrgID: org, Role: role, AuthMethod: "oidc", Scopes: stringList(c["scope"]), Portfolios: stringList(c["portfolio_ids"])}, nil
}
func stringList(v any) []string {
	switch x := v.(type) {
	case string:
		return strings.Fields(x)
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			value, ok := item.(string)
			if !ok {
				return nil
			}
			out = append(out, value)
		}
		return out
	default:
		return nil
	}
}
func (a *oidcAuth) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if now.Before(a.fetched.Add(a.ttl)) {
		if k := a.rsaKeys[kid]; k != nil {
			return k, nil
		}
	}
	if !a.refresh.IsZero() && now.Before(a.refresh.Add(a.cooldown)) {
		return nil, errors.New("auth: JWKS refresh limited")
	}
	a.refresh = now
	get := func(u string, dst any) error {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if e != nil {
			return e
		}
		resp, e := a.client.Do(req)
		if e != nil {
			return e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("auth: upstream status %d", resp.StatusCode)
		}
		body, e := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
		if e != nil {
			return e
		}
		if len(body) > 1<<20 {
			return errors.New("auth: OIDC response exceeds 1 MiB")
		}
		return json.Unmarshal(body, dst)
	}
	if a.jwksURL == "" {
		var d discovery
		if err := get(strings.TrimRight(a.cfg.IssuerURL, "/")+"/.well-known/openid-configuration", &d); err != nil {
			return nil, err
		}
		jwks, err := url.ParseRequestURI(d.JWKSURI)
		if d.Issuer != a.cfg.IssuerURL || err != nil || jwks.Scheme != "https" || jwks.Host == "" || jwks.User != nil {
			return nil, errors.New("auth: invalid discovery")
		}
		a.jwksURL = d.JWKSURI
	}
	var doc jwksDoc
	if err := get(a.jwksURL, &doc); err != nil {
		return nil, err
	}
	next := map[string]*rsa.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kty != "RSA" || k.Kid == "" || (k.Alg != "" && k.Alg != "RS256") {
			continue
		}
		nb, e1 := base64.RawURLEncoding.DecodeString(k.N)
		eb, e2 := base64.RawURLEncoding.DecodeString(k.E)
		if e1 != nil || e2 != nil {
			continue
		}
		ei := new(big.Int).SetBytes(eb)
		if !ei.IsInt64() || ei.Int64() < 3 {
			continue
		}
		next[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: int(ei.Int64())}
	}
	a.rsaKeys = next
	a.fetched = now
	if k := next[kid]; k != nil {
		return k, nil
	}
	return nil, errors.New("auth: unknown signing key")
}
func decodePart(s string, v any) error {
	b, e := base64.RawURLEncoding.DecodeString(s)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func audienceOK(v any, want string) bool {
	if s, ok := v.(string); ok {
		return s == want
	}
	if xs, ok := v.([]any); ok {
		for _, x := range xs {
			if x == want {
				return true
			}
		}
	}
	return false
}
func numeric(v any) (float64, bool) { n, ok := v.(float64); return n, ok }
