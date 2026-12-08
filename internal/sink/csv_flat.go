package sink

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
)

// ExportRecord represents a single approved document for batch CSV export.
type ExportRecord struct {
	DocumentID     string
	IdempotencyKey string
	Data           map[string]any
}

// CSVFlatSink appends flattened Master+Detail rows (1 row per child array item,
// repeating header scalar fields on every line) directly compatible with
// AutoCount, SQL Accounting, Xero, and Bukku batch CSV import templates.
type CSVFlatSink struct {
	path       string
	arrayField string
	columns    []string
}

func NewCSVFlat(path, arrayField string, columns []string) *CSVFlatSink {
	return &CSVFlatSink{
		path:       path,
		arrayField: strings.TrimSpace(arrayField),
		columns:    columns,
	}
}

func (s *CSVFlatSink) Name() string { return "csv_flat" }

func (s *CSVFlatSink) Deliver(_ context.Context, idempotencyKey string, data map[string]any) (plugin.DeliveryResult, error) {
	unlock := lockSinkPath(s.path)
	defer unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return plugin.DeliveryResult{}, fmt.Errorf("create csv_flat dir: %w", err)
	}

	existingCols, alreadyExists, err := s.inspectExisting(idempotencyKey)
	if err != nil {
		return plugin.DeliveryResult{}, err
	}
	if alreadyExists {
		return plugin.DeliveryResult{
			SinkType:       s.Name(),
			IdempotencyKey: idempotencyKey,
			StatusCode:     200,
			Detail:         "already delivered to csv_flat (idempotent no-op)",
		}, nil
	}

	colsToUse := s.columns
	if len(existingCols) > 0 {
		colsToUse = existingCols
	}
	cols, rows := FlattenRecordRows(data, s.arrayField, colsToUse, "", idempotencyKey)
	needHeader := len(existingCols) == 0

	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return plugin.DeliveryResult{}, fmt.Errorf("open csv_flat %s: %w", s.path, err)
	}
	defer f.Close()

	w := csv.NewWriter(f)
	if needHeader {
		if err := w.Write(cols); err != nil {
			return plugin.DeliveryResult{}, err
		}
	}
	for _, row := range rows {
		if err := w.Write(row); err != nil {
			return plugin.DeliveryResult{}, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return plugin.DeliveryResult{}, err
	}

	return plugin.DeliveryResult{
		SinkType:       s.Name(),
		IdempotencyKey: idempotencyKey,
		StatusCode:     200,
		Detail:         fmt.Sprintf("appended %d flat accounting row(s) to %s", len(rows), s.path),
	}, nil
}

func (s *CSVFlatSink) inspectExisting(key string) ([]string, bool, error) {
	f, err := os.Open(s.path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	records, err := csv.NewReader(f).ReadAll()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, fmt.Errorf("read existing csv_flat %s: %w", s.path, err)
	}
	if len(records) == 0 {
		return nil, false, nil
	}
	header := records[0]
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\xEF\xBB\xBF")
	}
	keyIdx := -1
	for i, h := range header {
		if h == "idempotency_key" {
			keyIdx = i
			break
		}
	}
	if keyIdx >= 0 {
		sanitizedKey := sanitizeCSVCell(key)
		for _, rec := range records[1:] {
			if keyIdx < len(rec) && (rec[keyIdx] == key || rec[keyIdx] == sanitizedKey) {
				return header, true, nil
			}
		}
	}
	return header, false, nil
}

// FlattenRecordRows converts one document's header + child array items into tabular CSV rows.
func FlattenRecordRows(data map[string]any, arrayField string, explicitCols []string, docID, idemKey string) ([]string, [][]string) {
	if arrayField == "" {
		arrayField = detectFirstArrayField(data)
	}
	items := extractRowMaps(data[arrayField])

	var cols []string
	if len(explicitCols) > 0 {
		cols = explicitCols
	} else {
		cols = []string{"idempotency_key"}
		if docID != "" {
			cols = append(cols, "document_id")
		}
		headerKeys := make([]string, 0)
		for k, v := range data {
			if strings.HasPrefix(k, "_") || k == arrayField {
				continue
			}
			if _, isSlice := v.([]any); isSlice {
				continue
			}
			if _, isMapSlice := v.([]map[string]any); isMapSlice {
				continue
			}
			headerKeys = append(headerKeys, k)
		}
		sort.Strings(headerKeys)
		cols = append(cols, headerKeys...)

		itemKeySet := make(map[string]bool)
		for _, it := range items {
			for k := range it {
				itemKeySet[k] = true
			}
		}
		itemKeys := make([]string, 0, len(itemKeySet))
		for k := range itemKeySet {
			itemKeys = append(itemKeys, k)
		}
		sort.Strings(itemKeys)
		for _, k := range itemKeys {
			cols = append(cols, "item_"+k)
		}
	}

	buildRow := func(item map[string]any) []string {
		row := make([]string, len(cols))
		for i, col := range cols {
			switch col {
			case "document_id":
				row[i] = sanitizeCSVCell(docID)
			case "idempotency_key":
				row[i] = sanitizeCSVCell(idemKey)
			default:
				if v, ok := data[col]; ok && v != nil {
					row[i] = formatCSVValue(v)
				} else if strings.HasPrefix(col, "item_") {
					ik := strings.TrimPrefix(col, "item_")
					if item != nil && item[ik] != nil {
						row[i] = formatCSVValue(item[ik])
					}
				} else if item != nil && item[col] != nil {
					row[i] = formatCSVValue(item[col])
				}
			}
		}
		return row
	}

	if len(items) == 0 {
		return cols, [][]string{buildRow(nil)}
	}
	rows := make([][]string, 0, len(items))
	for _, it := range items {
		rows = append(rows, buildRow(it))
	}
	return cols, rows
}

// WriteFlatCSVBatch writes a multi-document accounting flat CSV stream.
func WriteFlatCSVBatch(w io.Writer, cfg *pipeline.Config, records []ExportRecord) error {
	schemaKeys := make([]string, 0, len(cfg.Schema))
	for k := range cfg.Schema {
		schemaKeys = append(schemaKeys, k)
	}
	sort.Strings(schemaKeys)

	arrayField := cfg.Sink.ChildArrayField
	if arrayField == "" {
		for _, k := range schemaKeys {
			if cfg.Schema[k].Type == "array" {
				arrayField = k
				break
			}
		}
	}

	var cols []string
	if len(cfg.Sink.Columns) > 0 {
		cols = append([]string(nil), cfg.Sink.Columns...)
	} else {
		cols = []string{"document_id", "idempotency_key"}
		scalarKeys := make([]string, 0)
		itemKeys := make([]string, 0)
		for _, k := range schemaKeys {
			spec := cfg.Schema[k]
			if spec.Type == "array" {
				if k == arrayField {
					for ik := range spec.Items {
						itemKeys = append(itemKeys, ik)
					}
				}
				continue
			}
			scalarKeys = append(scalarKeys, k)
		}
		sort.Strings(itemKeys)
		cols = append(cols, scalarKeys...)
		for _, ik := range itemKeys {
			cols = append(cols, "item_"+ik)
		}
	}

	cw := csv.NewWriter(w)
	if err := cw.Write(cols); err != nil {
		return err
	}
	for _, rec := range records {
		_, rows := FlattenRecordRows(rec.Data, arrayField, cols, rec.DocumentID, rec.IdempotencyKey)
		for _, row := range rows {
			if err := cw.Write(row); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}

func detectFirstArrayField(data map[string]any) string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.HasPrefix(k, "_") {
			continue
		}
		if len(extractRowMaps(data[k])) > 0 {
			return k
		}
	}
	return "line_items"
}

func extractRowMaps(v any) []map[string]any {
	switch s := v.(type) {
	case []map[string]any:
		return s
	case []any:
		out := make([]map[string]any, 0, len(s))
		for _, elem := range s {
			if m, ok := elem.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}
