// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrInvalidConfig indicates one or more schema or cross-field validation failures.
	ErrInvalidConfig = errors.New("invalid configuration")

	// ErrUnknownField indicates an unrecognized key in a strict configuration file.
	ErrUnknownField = errors.New("unknown configuration field")
)

// ValidationError describes a single actionable configuration error with optional
// file and YAML line/column location. Sensitive values (such as raw secrets or
// API keys) must never be included in Message or Hint.
type ValidationError struct {
	File    string
	Path    string
	Line    int
	Column  int
	Message string
	Hint    string
	Err     error
}

// Error formats the location, path, message, and optional hint.
func (e ValidationError) Error() string {
	var b strings.Builder
	if e.File != "" {
		b.WriteString(e.File)
		if e.Line > 0 {
			fmt.Fprintf(&b, ":%d", e.Line)
			if e.Column > 0 {
				fmt.Fprintf(&b, ":%d", e.Column)
			}
		}
		b.WriteString(": ")
	} else if e.Line > 0 {
		fmt.Fprintf(&b, "line %d: ", e.Line)
	}
	if e.Path != "" {
		b.WriteString(e.Path)
		b.WriteString(": ")
	}
	b.WriteString(e.Message)
	if e.Hint != "" {
		b.WriteString(" (hint: ")
		b.WriteString(e.Hint)
		b.WriteString(")")
	}
	return b.String()
}

// Unwrap returns the underlying sentinel error, defaulting to ErrInvalidConfig.
func (e ValidationError) Unwrap() error {
	if e.Err != nil {
		return e.Err
	}
	return ErrInvalidConfig
}

// ValidationErrors aggregates multiple ValidationError items.
type ValidationErrors []ValidationError

// Error joins all validation errors into a readable multi-line message.
func (e ValidationErrors) Error() string {
	if len(e) == 0 {
		return ""
	}
	lines := make([]string, len(e))
	for i, item := range e {
		lines[i] = item.Error()
	}
	return strings.Join(lines, "; ")
}

// Unwrap allows errors.Is/As matching against ErrInvalidConfig or item errors.
func (e ValidationErrors) Unwrap() []error {
	errs := make([]error, 0, len(e)+1)
	errs = append(errs, ErrInvalidConfig)
	for _, item := range e {
		errs = append(errs, item.Unwrap())
	}
	return errs
}
