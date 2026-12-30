// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// MaxConfigBytes limits configuration file size to prevent excessive memory use.
	MaxConfigBytes = 1 << 20 // 1 MiB

	// MaxYAMLDepth limits YAML nesting depth to guard against deeply nested payloads.
	MaxYAMLDepth = 32
)

type yamlPos struct {
	Line   int
	Column int
}

var yamlTypeErrLineRe = regexp.MustCompile(`^line (\d+):\s*(.+)$`)

func yamlBytesReader(b []byte) io.Reader {
	return bytes.NewReader(b)
}

// LoadValuation reads, strictly parses, and validates a ValuationConfig YAML file.
func LoadValuation(path string) (ValuationConfig, error) {
	data, err := readConfigFile(path)
	if err != nil {
		return ValuationConfig{}, err
	}
	return ParseValuation(path, data)
}

// ParseValuation strictly parses and validates ValuationConfig YAML bytes.
func ParseValuation(file string, data []byte) (ValuationConfig, error) {
	cfg := DefaultValuationConfig()
	locs, err := decodeStrictYAML(file, data, &cfg)
	if err != nil {
		return ValuationConfig{}, err
	}
	if err := validateValuationWithLocs(file, cfg, locs); err != nil {
		return ValuationConfig{}, err
	}
	return cfg, nil
}

// LoadRisk reads, strictly parses, and validates a RiskRunConfig YAML file.
func LoadRisk(path string) (RiskRunConfig, error) {
	data, err := readConfigFile(path)
	if err != nil {
		return RiskRunConfig{}, err
	}
	return ParseRisk(path, data)
}

// ParseRisk strictly parses and validates RiskRunConfig YAML bytes.
func ParseRisk(file string, data []byte) (RiskRunConfig, error) {
	cfg := DefaultRiskRunConfig()
	locs, err := decodeStrictYAML(file, data, &cfg)
	if err != nil {
		return RiskRunConfig{}, err
	}
	if err := validateRiskWithLocs(file, cfg, locs); err != nil {
		return RiskRunConfig{}, err
	}
	return cfg, nil
}

// LoadServer reads, strictly parses, and validates a ServerFileConfig YAML file.
func LoadServer(path string) (ServerFileConfig, error) {
	data, err := readConfigFile(path)
	if err != nil {
		return ServerFileConfig{}, err
	}
	return ParseServer(path, data)
}

// ParseServer strictly parses and validates ServerFileConfig YAML bytes.
func ParseServer(file string, data []byte) (ServerFileConfig, error) {
	cfg := DefaultServerConfig()
	locs, err := decodeStrictYAML(file, data, &cfg)
	if err != nil {
		return ServerFileConfig{}, err
	}
	if err := validateServerWithLocs(file, cfg, locs); err != nil {
		return ServerFileConfig{}, err
	}
	return cfg, nil
}

func readConfigFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, ValidationError{File: path, Message: fmt.Sprintf("cannot stat configuration file: %v", err)}
	}
	if info.Size() > MaxConfigBytes {
		return nil, ValidationError{
			File:    path,
			Message: fmt.Sprintf("configuration file exceeds %d bytes", MaxConfigBytes),
			Hint:    "split or trim the configuration file",
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, ValidationError{File: path, Message: fmt.Sprintf("cannot read configuration file: %v", err)}
	}
	return data, nil
}

func decodeStrictYAML(file string, data []byte, target any) (map[string]yamlPos, error) {
	if len(data) > MaxConfigBytes {
		return nil, ValidationError{
			File:    file,
			Message: fmt.Sprintf("configuration exceeds %d bytes", MaxConfigBytes),
			Hint:    "reduce configuration size",
		}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, ValidationError{
			File:    file,
			Message: "configuration is empty",
			Hint:    "provide a valid YAML mapping",
		}
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, ValidationError{
			File:    file,
			Message: fmt.Sprintf("YAML parse error: %v", err),
		}
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return nil, ValidationError{File: file, Message: "configuration has no root YAML document"}
	}

	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		line := extra.Line
		if line == 0 && len(extra.Content) > 0 {
			line = extra.Content[0].Line
		}
		return nil, ValidationError{
			File:    file,
			Line:    line,
			Message: "multiple YAML documents are not allowed",
			Hint:    "keep only a single YAML document per config file",
		}
	}

	locs := make(map[string]yamlPos)
	if err := walkYAMLNode(file, doc.Content[0], "", 1, locs); err != nil {
		return nil, err
	}

	// Re-encode the parsed AST node and decode with KnownFields(true) for strict checking.
	rawDoc, err := yaml.Marshal(doc.Content[0])
	if err != nil {
		return nil, ValidationError{File: file, Message: fmt.Sprintf("YAML internal encode error: %v", err)}
	}
	strictDec := yaml.NewDecoder(bytes.NewReader(rawDoc))
	strictDec.KnownFields(true)
	if err := strictDec.Decode(target); err != nil {
		return nil, mapYAMLDecodeError(file, err, locs)
	}
	return locs, nil
}

func walkYAMLNode(file string, node *yaml.Node, prefix string, depth int, locs map[string]yamlPos) error {
	if depth > MaxYAMLDepth {
		return ValidationError{
			File:    file,
			Path:    prefix,
			Line:    node.Line,
			Column:  node.Column,
			Message: fmt.Sprintf("YAML nesting exceeds maximum depth of %d", MaxYAMLDepth),
			Hint:    "flatten deeply nested structures",
		}
	}
	if node.Kind == yaml.AliasNode && node.Alias != nil {
		return walkYAMLNode(file, node.Alias, prefix, depth+1, locs)
	}

	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			valNode := node.Content[i+1]
			childPath := keyNode.Value
			if prefix != "" {
				childPath = prefix + "." + keyNode.Value
			}
			locs[childPath] = yamlPos{Line: keyNode.Line, Column: keyNode.Column}
			if err := walkYAMLNode(file, valNode, childPath, depth+1, locs); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for idx, item := range node.Content {
			childPath := fmt.Sprintf("%s[%d]", prefix, idx)
			locs[childPath] = yamlPos{Line: item.Line, Column: item.Column}
			if err := walkYAMLNode(file, item, childPath, depth+1, locs); err != nil {
				return err
			}
		}
	}
	return nil
}

func mapYAMLDecodeError(file string, err error, locs map[string]yamlPos) error {
	var typeErr *yaml.TypeError
	if errors.As(err, &typeErr) {
		var out ValidationErrors
		for _, msg := range typeErr.Errors {
			ve := ValidationError{
				File:    file,
				Message: msg,
			}
			if m := yamlTypeErrLineRe.FindStringSubmatch(msg); len(m) == 3 {
				if lineNum, convErr := strconv.Atoi(m[1]); convErr == nil {
					ve.Line = lineNum
				}
				ve.Message = m[2]
			}
			if strings.Contains(ve.Message, "not found in type") {
				ve.Err = ErrUnknownField
				ve.Hint = "remove or rename the unrecognized YAML key"
			}
			// Try to match original line/column from locs if re-marshaling shifted line numbers.
			if field := extractUnknownFieldName(ve.Message); field != "" {
				for path, pos := range locs {
					if path == field || strings.HasSuffix(path, "."+field) {
						ve.Path = path
						ve.Line = pos.Line
						ve.Column = pos.Column
						break
					}
				}
			}
			out = append(out, ve)
		}
		if len(out) == 1 {
			return out[0]
		}
		if len(out) > 1 {
			return out
		}
	}
	return ValidationError{File: file, Message: err.Error()}
}

func extractUnknownFieldName(msg string) string {
	const prefix = "field "
	idx := strings.Index(msg, prefix)
	if idx < 0 {
		return ""
	}
	rest := msg[idx+len(prefix):]
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}
