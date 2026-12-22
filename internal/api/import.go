package api

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/equilens/equilens/internal/data/csvprovider"
	"github.com/equilens/equilens/internal/store"
)

const maxImportBytes = 20 << 20
const maxXLSXEntryBytes = 16 << 20

// listImports returns the current principal's dataset catalog without exposing
// the parsed financial records themselves.
func (s *Server) listImports(w http.ResponseWriter, r *http.Request) {
	ident, _ := r.Context().Value(identityKey{}).(identity)
	records, err := s.store.ListDatasets(r.Context(), ident.org, ident.owner)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
		return
	}
	items := make([]map[string]any, 0, len(records))
	for _, ds := range records {
		items = append(items, datasetInfo(ds))
	}
	writeJSON(w, http.StatusOK, map[string]any{"datasets": items})
}

func (s *Server) deleteImport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ds, err := s.store.GetDataset(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "dataset not found", false)
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
		return
	}
	ident, _ := r.Context().Value(identityKey{}).(identity)
	if ds.OrgID != ident.org {
		writeError(w, r, http.StatusNotFound, "ERR_DATASET_NOT_FOUND", "dataset not found", false)
		return
	}
	if ident.role != "admin" && ds.OwnerID != ident.owner {
		writeError(w, r, http.StatusForbidden, "ERR_FORBIDDEN", "only the dataset owner or an org admin may delete it", false)
		return
	}
	if err := s.store.DeleteDataset(r.Context(), id); err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "deleted"})
}

func (s *Server) importData(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)
	if err := r.ParseMultipartForm(maxImportBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "ERR_PAYLOAD_TOO_LARGE", "uploaded file exceeds the 20 MB limit", false)
			return
		}
		writeError(w, r, http.StatusBadRequest, "ERR_INVALID_UPLOAD", "upload must contain a file and a data type", false)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	kind := strings.ToLower(strings.TrimSpace(r.FormValue("kind")))
	if kind != "prices" && kind != "fundamentals" {
		writeError(w, r, http.StatusBadRequest, "ERR_VALIDATION", "kind must be prices or fundamentals", false)
		return
	}
	f, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ERR_INVALID_UPLOAD", "file is required", false)
		return
	}
	defer f.Close()

	content, err := io.ReadAll(f)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ERR_INVALID_UPLOAD", "could not read uploaded file", false)
		return
	}
	filename := path.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	ext := strings.ToLower(path.Ext(filename))
	if ext == ".xlsx" {
		content, err = xlsxFirstSheet(content)
		if err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "ERR_INVALID_XLSX", err.Error(), false)
			return
		}
		ext = ".csv"
	}

	ds := store.DatasetRecord{ID: randomID("data_"), Name: filename, Kind: kind, CreatedAt: time.Now().UTC()}
	switch {
	case kind == "prices" && ext == ".csv":
		ds.Prices, err = csvprovider.ParsePricesCSV(r.Context(), bytes.NewReader(content))
	case kind == "prices" && ext == ".json":
		ds.Prices, err = csvprovider.ParsePricesJSON(r.Context(), bytes.NewReader(content))
	case kind == "fundamentals" && ext == ".csv":
		ds.Fundamentals, err = csvprovider.ParseFundamentalsCSV(r.Context(), bytes.NewReader(content))
	case kind == "fundamentals" && ext == ".json":
		ds.Fundamentals, err = csvprovider.ParseFundamentalsJSON(r.Context(), bytes.NewReader(content))
	default:
		err = fmt.Errorf("file extension %q is not supported for %s", ext, kind)
	}
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "ERR_INVALID_DATA", err.Error(), false)
		return
	}
	if ds.Prices != nil {
		ds.Rows = len(ds.Prices)
		ds.Ticker = strings.ToUpper(strings.TrimSpace(r.FormValue("ticker")))
		if ds.Ticker == "" {
			ds.Ticker = "PRICE SERIES"
		}
	}
	if ds.Fundamentals != nil {
		ds.Rows = len(ds.Fundamentals.Periods)
		ds.Ticker = ds.Fundamentals.Ticker
	}
	ident, _ := r.Context().Value(identityKey{}).(identity)
	ds.OrgID = ident.org
	ds.OwnerID = ident.owner

	if err := s.store.PutDataset(r.Context(), ds); err != nil {
		if errors.Is(err, store.ErrFull) {
			writeError(w, r, http.StatusServiceUnavailable, "ERR_DATA_CATALOG_FULL", "data catalog is full", true)
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "ERR_STORAGE_UNAVAILABLE", "dataset store is unavailable", true)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"dataset": datasetInfo(ds), "message": "File validated and added to your data catalog."})
}

func datasetInfo(ds store.DatasetRecord) map[string]any {
	info := map[string]any{"id": ds.ID, "name": ds.Name, "kind": ds.Kind, "ticker": ds.Ticker, "rows": ds.Rows}
	if ds.Fundamentals != nil {
		f := ds.Fundamentals
		latest := f.Periods[len(f.Periods)-1]
		margin, daToSales, capexToSales, nwcToSales, revenueGrowth := 0.0, 0.0, 0.0, 0.0, 0.0
		if latest.Revenue != 0 {
			margin = latest.EBIT / latest.Revenue
			daToSales = latest.DandA / latest.Revenue
			capexToSales = latest.CapEx / latest.Revenue
			// Fundamentals stores change in NWC, not the NWC balance.
			nwcToSales = latest.ChangeNWC / latest.Revenue
		}
		if len(f.Periods) > 1 {
			previous := f.Periods[len(f.Periods)-2]
			if previous.Revenue != 0 {
				revenueGrowth = latest.Revenue/previous.Revenue - 1
			}
		}
		info["valuation_inputs"] = map[string]any{
			"ticker": f.Ticker, "currency": f.Currency, "base_revenue": latest.Revenue,
			"diluted_shares": f.DilutedShares, "shares_out": f.SharesOut,
			"cash": latest.Cash, "debt": latest.Debt, "minority_interest": latest.MinorityInterest,
			"preferred_equity": latest.PreferredEquity, "ebit_margin": margin,
			"d_and_a_to_sales": daToSales, "capex_to_sales": capexToSales,
			"change_nwc_to_sales": nwcToSales, "revenue_growth": revenueGrowth,
		}
	}
	return info
}

// xlsxFirstSheet converts the first worksheet of an XLSX workbook to CSV.
// It supports shared strings and inline strings without extracting files to disk.
func xlsxFirstSheet(data []byte) ([]byte, error) {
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
		b, err := io.ReadAll(io.LimitReader(rc, maxXLSXEntryBytes+1))
		if err != nil {
			return nil, err
		}
		if len(b) > maxXLSXEntryBytes {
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
