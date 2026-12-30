// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package audit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/equilens/equilens/internal/audit"
)

func TestFileSinkAppendsJSONLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	s := audit.NewFileSink(path)
	for i := 0; i < 2; i++ {
		if err := s.Write(audit.Event{Timestamp: time.Now().UTC(), Action: "POST /v1/valuations", Outcome: "succeeded", StatusCode: 200}); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, c := range b {
		if c == '\n' {
			lines++
		}
	}
	if lines != 2 {
		t.Fatalf("got %d JSONL lines", lines)
	}
	var e audit.Event
	if err := json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &e); err != nil || e.Outcome != "succeeded" {
		t.Fatalf("event=%+v err=%v", e, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("permissions=%o", info.Mode().Perm())
	}
}
