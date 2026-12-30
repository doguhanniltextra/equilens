// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package xlsx

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func buildTestZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestReadFirstSheetSharedAndInlineStrings(t *testing.T) {
	data := buildTestZip(t, map[string]string{
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>date</t></si>
  <si><r><t>close</t></r><r><t>_px</t></r></si>
  <si><t>2024-01-02</t></si>
</sst>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/custom1.xml"/>
</Relationships>`,
		"xl/worksheets/custom1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
      <c r="C1" t="inlineStr"><is><t>note,1</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>2</v></c>
      <c r="B2"><v>101.5</v></c>
      <c r="C2" t="inlineStr"><is><t>ok</t></is></c>
    </row>
  </sheetData>
</worksheet>`,
	})

	csvBytes, err := ReadFirstSheet(data)
	if err != nil {
		t.Fatalf("ReadFirstSheet: %v", err)
	}
	want := "date,close_px,\"note,1\"\n2024-01-02,101.5,ok\n"
	if string(csvBytes) != want {
		t.Fatalf("got %q, want %q", string(csvBytes), want)
	}
}

func TestReadFirstSheetErrors(t *testing.T) {
	if _, err := ReadFirstSheet([]byte("not a zip")); err == nil {
		t.Fatal("expected error for invalid zip")
	}

	empty := buildTestZip(t, map[string]string{
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData></sheetData></worksheet>`,
	})
	if _, err := ReadFirstSheet(empty); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty worksheet error, got %v", err)
	}
}
