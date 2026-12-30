// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package httpprovider implements a vendor-agnostic, optional REST
// data.DataProvider using only the Go standard library and internal/{data,fin}.
//
// No vendor URLs, schemas, or credentials are hardcoded. Callers supply:
//   - EndpointFunc (or TemplateEndpoints) to build request URLs per Request.
//   - Optional AuthInjector (such as BearerTokenAuth or HeaderAuth) to attach
//     authentication headers without embedding secrets in logs or errors.
//   - Optional ResponseDecoder to parse vendor payloads into fin.PriceSeries
//     and fin.Fundamentals (defaulting to JSONDecoder).
//
// Reliability and safety controls:
//   - Enforced per-attempt RequestTimeout and context.Context cancellation.
//   - Bounded MaxResponseBytes to prevent unbounded memory consumption.
//   - Safe scheme and redirect policy: HTTPS is required for non-loopback
//     hosts unless AllowInsecureHTTP is true; redirects are bounded by
//     MaxRedirects, restricted to AllowedHosts (or same-host by default), and
//     strip sensitive authentication headers on cross-host hops.
//   - Retryable error classification (429, 5xx, and transient network/timeout
//     errors) vs. permanent errors (4xx, policy violations, oversized bodies,
//     and schema/domain validation failures), with bounded MaxRetries, total
//     RetryBudget, Retry-After support, and exponential backoff with jitter.
//   - Concurrency-safe per-host token-bucket rate limiting.
//   - Error sanitization that redacts configured secrets, injected auth header
//     values, Bearer/Basic tokens, and sensitive query parameters.
//   - Domain validation via fin.NewPriceSeries and fin.Fundamentals.Normalize
//     before returning values to callers.
package httpprovider
