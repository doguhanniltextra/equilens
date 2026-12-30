// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package audit writes append-only, redacted JSONL security events.
package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Event struct {
	Timestamp       time.Time         `json:"timestamp"`
	RequestID       string            `json:"request_id,omitempty"`
	RunID           string            `json:"run_id,omitempty"`
	Subject         string            `json:"subject,omitempty"`
	OrgID           string            `json:"org_id,omitempty"`
	Role            string            `json:"role,omitempty"`
	AuthMethod      string            `json:"auth_method,omitempty"`
	Action          string            `json:"action"`
	Outcome         string            `json:"outcome"`
	StatusCode      int               `json:"status_code"`
	DurationMS      int64             `json:"duration_ms"`
	ConfigHash      string            `json:"config_hash,omitempty"`
	DataHashes      map[string]string `json:"data_hashes,omitempty"`
	Seed            int64             `json:"seed,omitempty"`
	Workers         int               `json:"workers,omitempty"`
	SoftwareVersion string            `json:"software_version,omitempty"`
	TraceDigest     string            `json:"trace_digest,omitempty"`
}
type Sink interface{ Write(Event) error }
type FileSink struct {
	mu   sync.Mutex
	path string
}

func NewFileSink(path string) *FileSink { return &FileSink{path: path} }
func (s *FileSink) Write(e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dir := filepath.Dir(s.path); dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return err
	}
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	return json.NewEncoder(f).Encode(e)
}
