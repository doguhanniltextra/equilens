// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

// Package xlsx converts the first worksheet of an XLSX workbook into CSV bytes
// using only the Go standard library without extracting files to disk.
package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

const maxEntryBytes = 16 << 20

// ReadFirstSheet converts the first worksheet of an XLSX workbook to CSV.
// It supports shared strings and inline strings without extracting files to disk.
func ReadFirstSheet(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid XLSX workbook: %w", err)
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[f.Name] = f
	}
	read := func(name string) ([]byte, error) {
		f := files[name]
		if f == nil {
			return nil, fmt.Errorf("XLSX is missing %s", name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, maxEntryBytes+1))
		if err != nil {
			return nil, err
		}
		if len(b) > maxEntryBytes {
			return nil, fmt.Errorf("XLSX entry %s exceeds the supported size", name)
		}
		return b, nil
	}

	var shared []string
	if b, err := read("xl/sharedStrings.xml"); err == nil {
		var ss struct {
			Items []struct {
				Text string `xml:"t"`
				Runs []struct {
					Text string `xml:"t"`
				} `xml:"r"`
			} `xml:"si"`
		}
		if err := xml.Unmarshal(b, &ss); err != nil {
			return nil, errors.New("invalid XLSX shared strings")
		}
		for _, item := range ss.Items {
			value := item.Text
			for _, run := range item.Runs {
				value += run.Text
			}
			shared = append(shared, value)
		}
	}

	sheet := "xl/worksheets/sheet1.xml"
	if workbook, err := read("xl/workbook.xml"); err == nil {
		var w struct {
			Sheets []struct {
				RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
			} `xml:"sheets>sheet"`
		}
		if err := xml.Unmarshal(workbook, &w); err != nil {
			return nil, errors.New("invalid XLSX workbook metadata")
		}
		if len(w.Sheets) > 0 {
			relationships, err := read("xl/_rels/workbook.xml.rels")
			if err != nil {
				return nil, err
			}
			var rels struct {
				Items []struct {
					ID     string `xml:"Id,attr"`
					Target string `xml:"Target,attr"`
				} `xml:"Relationship"`
			}
			if err := xml.Unmarshal(relationships, &rels); err != nil {
				return nil, errors.New("invalid XLSX relationships")
			}
			found := false
			for _, rel := range rels.Items {
				if rel.ID == w.Sheets[0].RID {
					target := strings.TrimPrefix(rel.Target, "/")
					if !strings.HasPrefix(target, "xl/") {
						target = path.Join("xl", target)
					}
					sheet = path.Clean(target)
					found = true
					break
				}
			}
			if !found {
				return nil, errors.New("XLSX first worksheet relationship is missing")
			}
		}
	}

	b, err := read(sheet)
	if err != nil {
		return nil, err
	}
	var ws struct {
		Rows []struct {
			Cells []struct {
				Ref    string `xml:"r,attr"`
				Type   string `xml:"t,attr"`
				Value  string `xml:"v"`
				Inline struct {
					Text string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(b, &ws); err != nil {
		return nil, fmt.Errorf("invalid XLSX worksheet: %w", err)
	}
	var out bytes.Buffer
	for _, row := range ws.Rows {
		values := make(map[int]string, len(row.Cells))
		maxColumn := -1
		for _, cell := range row.Cells {
			column := columnIndex(cell.Ref)
			if column < 0 {
				continue
			}
			value := cell.Value
			switch cell.Type {
			case "s":
				i, err := strconv.Atoi(value)
				if err != nil || i < 0 || i >= len(shared) {
					return nil, errors.New("invalid XLSX shared-string reference")
				}
				value = shared[i]
			case "inlineStr":
				value = cell.Inline.Text
			}
			values[column] = value
			if column > maxColumn {
				maxColumn = column
			}
		}
		for column := 0; column <= maxColumn; column++ {
			if column > 0 {
				out.WriteByte(',')
			}
			out.WriteString(csvEscape(values[column]))
		}
		out.WriteByte('\n')
	}
	if out.Len() == 0 {
		return nil, errors.New("XLSX first worksheet is empty")
	}
	return out.Bytes(), nil
}

func columnIndex(ref string) int {
	n := 0
	for _, r := range strings.ToUpper(ref) {
		if r < 'A' || r > 'Z' {
			break
		}
		n = n*26 + int(r-'A'+1)
	}
	if n == 0 {
		return -1
	}
	return n - 1
}

func csvEscape(value string) string {
	if !strings.ContainsAny(value, ",\"\r\n") {
		return value
	}
	return "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
}
