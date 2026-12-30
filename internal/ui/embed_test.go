// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestHandlerServesEntryAndSPAFallback(t *testing.T) {
	h := Handler()
	for _, path := range []string{"/", "/valuation", "/risk", "/tools"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		if r.Code != 200 || !strings.Contains(r.Body.String(), "Equilens") {
			t.Fatalf("GET %s: status=%d body=%q", path, r.Code, r.Body.String())
		}
		if r.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("GET %s cache header=%q", path, r.Header().Get("Cache-Control"))
		}
	}

	// Every asset referenced by index.html must be embedded and served with 200.
	index := httptest.NewRecorder()
	h.ServeHTTP(index, httptest.NewRequest("GET", "/", nil))
	re := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`)
	matches := re.FindAllStringSubmatch(index.Body.String(), -1)
	if len(matches) < 2 {
		t.Fatalf("expected script and stylesheet assets in index.html, got %q", index.Body.String())
	}
	for _, m := range matches {
		asset := httptest.NewRecorder()
		h.ServeHTTP(asset, httptest.NewRequest("GET", m[1], nil))
		if asset.Code != 200 || asset.Body.Len() == 0 {
			t.Fatalf("GET %s: status=%d len=%d", m[1], asset.Code, asset.Body.Len())
		}
	}
}
