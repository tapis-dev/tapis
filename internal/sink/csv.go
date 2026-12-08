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
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
)

// CSVSink appends idempotent CSV rows to a local file, writing headers automatically.
type CSVSink struct {
	Path    string
	Columns []string
}

func NewCSV(path string, columns []string) *CSVSink {
	return &CSVSink{Path: path, Columns: columns}
}

func (c *CSVSink) Name() string { return "csv" }

func (c *CSVSink) Deliver(_ context.Context, idempotencyKey string, data map[string]any) (plugin.DeliveryResult, error) {
	unlock := lockSinkPath(c.Path)
	defer unlock()

	if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
		return plugin.DeliveryResult{}, fmt.Errorf("mkdir csv dir: %w", err)
	}

	existingCols, alreadyExists, err := c.inspectExisting(idempotencyKey)
	if err != nil {
		return plugin.DeliveryResult{}, err
	}
	if alreadyExists {
		return plugin.DeliveryResult{
			SinkType:       c.Name(),
			IdempotencyKey: idempotencyKey,
			StatusCode:     200,
			Detail:         "already delivered to csv (idempotent no-op)",
		}, nil
	}

	cols := existingCols
	needHeader := len(cols) == 0
	if needHeader {
		cols = c.resolveColumns(data)
	}

	f, err := os.OpenFile(c.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return plugin.DeliveryResult{}, err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	if needHeader {
		if err := w.Write(cols); err != nil {
			return plugin.DeliveryResult{}, err
		}
	}

	row := make([]string, len(cols))
	now := time.Now().UTC().Format(time.RFC3339)
	for i, col := range cols {
		switch col {
		case "idempotency_key":
			row[i] = sanitizeCSVCell(idempotencyKey)
		case "delivered_at":
			row[i] = now
		default:
			row[i] = formatCSVValue(data[col])
		}
	}
	if err := w.Write(row); err != nil {
		return plugin.DeliveryResult{}, err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return plugin.DeliveryResult{}, err
	}

	return plugin.DeliveryResult{
		SinkType:       c.Name(),
		IdempotencyKey: idempotencyKey,
		StatusCode:     200,
		Detail:         "appended row to " + c.Path,
	}, nil
}

func (c *CSVSink) inspectExisting(key string) ([]string, bool, error) {
	f, err := os.Open(c.Path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	records, err := r.ReadAll()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, fmt.Errorf("read existing csv %s: %w", c.Path, err)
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

func (c *CSVSink) resolveColumns(data map[string]any) []string {
	cols := []string{"idempotency_key", "delivered_at"}
	if len(c.Columns) > 0 {
		return append(cols, c.Columns...)
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return append(cols, keys...)
}
