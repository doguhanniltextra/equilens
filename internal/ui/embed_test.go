package ui

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesEntryAndSPAFallback(t *testing.T) {
	for _, path := range []string{"/", "/valuation", "/risk"} {
		r := httptest.NewRecorder()
		Handler().ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		if r.Code != 200 || !strings.Contains(r.Body.String(), "Equilens") {
			t.Fatalf("GET %s: status=%d body=%q", path, r.Code, r.Body.String())
		}
		if r.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("GET %s cache header=%q", path, r.Header().Get("Cache-Control"))
		}
	}
}
