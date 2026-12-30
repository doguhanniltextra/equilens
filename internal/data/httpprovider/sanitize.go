// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package httpprovider

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

const redactedPlaceholder = "[REDACTED]"

var (
	authSchemePattern = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[^\s,;]+`)
	sensitiveQueryPat = regexp.MustCompile(`(?i)([?&](?:api[_-]?key|token|access[_-]?token|secret|password|passwd|auth|key|signature|sig|client[_-]?secret)=)[^&\s"']+`)
)

type sanitizedError struct {
	msg string
	err error
}

func (e *sanitizedError) Error() string {
	return e.msg
}

func (e *sanitizedError) Unwrap() error {
	return e.err
}

// RedactString strips explicit secrets, Bearer/Basic credentials, and
// sensitive query parameters from s.
func RedactString(s string, secrets ...string) string {
	if s == "" {
		return s
	}
	out := s
	for _, secret := range secrets {
		if secret != "" {
			out = strings.ReplaceAll(out, secret, redactedPlaceholder)
		}
	}
	out = authSchemePattern.ReplaceAllString(out, "$1 "+redactedPlaceholder)
	out = sensitiveQueryPat.ReplaceAllString(out, "$1"+redactedPlaceholder)
	return out
}

// SanitizeError returns an error whose message has all secrets, auth tokens,
// and sensitive query parameters redacted while preserving error unwrapping.
func SanitizeError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		cleanUE := &url.Error{
			Op:  ue.Op,
			URL: RedactString(ue.URL, secrets...),
			Err: SanitizeError(ue.Err, secrets...),
		}
		if err == ue {
			return cleanUE
		}
		return &sanitizedError{
			msg: RedactString(err.Error(), secrets...),
			err: cleanUE,
		}
	}
	cleanMsg := RedactString(err.Error(), secrets...)
	if cleanMsg == err.Error() {
		return err
	}
	return &sanitizedError{
		msg: cleanMsg,
		err: err,
	}
}
