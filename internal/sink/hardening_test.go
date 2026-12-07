package sink

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
)

func TestCSVFormulaSanitizationAndLargeNumbers(t *testing.T) {
	if got := sanitizeCSVCell("=HYPERLINK(\"http://evil\")"); got != "'=HYPERLINK(\"http://evil\")" {
		t.Fatalf("expected formula prefix quote, got %q", got)
	}
	if got := sanitizeCSVCell("@SUM(A1:A2)"); got != "'@SUM(A1:A2)" {
		t.Fatalf("expected @ formula prefix quote, got %q", got)
	}
	if got := sanitizeCSVCell("-125.50"); got != "-125.50" {
		t.Fatalf("negative accounting amount must NOT be quoted, got %q", got)
	}
	if got := sanitizeCSVCell("+1+cmd|' /C calc'!A0"); !strings.HasPrefix(got, "'") {
		t.Fatalf("non-numeric + formula must be quoted, got %q", got)
	}
	if got := formatCSVValue(float64(1250000)); got != "1250000" {
		t.Fatalf("large float must not use scientific notation, got %q", got)
	}
	if got := formatSQLScalar(nil); got != nil {
		t.Fatalf("nil SQL scalar must remain SQL NULL (nil), got %#v", got)
	}
	if got := formatSQLScalar(float64(1500000.25)); got != "1500000.25" {
		t.Fatalf("SQL float must not use scientific notation, got %#v", got)
	}
}

func TestFileSinkConcurrentIdempotencyAcrossInstances(t *testing.T) {
	tmp := t.TempDir()
	csvPath := filepath.Join(tmp, "out.csv")
	jsonlPath := filepath.Join(tmp, "out.jsonl")

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			// Each goroutine constructs a brand new sink instance pointing at the same file.
			s := NewCSV(csvPath, []string{"vendor", "total"})
			if _, err := s.Deliver(context.Background(), "key-same", map[string]any{"vendor": "Acme", "total": 100.0}); err != nil {
				t.Errorf("csv deliver: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			s := NewJSONL(jsonlPath)
			if _, err := s.Deliver(context.Background(), "key-same", map[string]any{"vendor": "Acme", "big": strings.Repeat("x", 70*1024)}); err != nil {
				t.Errorf("jsonl deliver: %v", err)
			}
		}()
	}
	wg.Wait()

	f, err := os.Open(csvPath)
	if err != nil {
		t.Fatalf("open csv: %v", err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	if len(recs) != 2 { // 1 header + 1 deduplicated row
		t.Fatalf("expected exactly 2 CSV lines (header + 1 row), got %d", len(recs))
	}

	rawJSONL, err := os.ReadFile(jsonlPath)
	if err != nil {
		t.Fatalf("read jsonl: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawJSONL)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 deduplicated >64KB JSONL line, got %d", len(lines))
	}
}

func TestFlattenRecordRowsDoesNotShadowTopLevelItemPrefix(t *testing.T) {
	cols, rows := FlattenRecordRows(map[string]any{
		"item_count": 2,
		"line_items": []map[string]any{
			{"description": "Widget", "amount": 50.0},
		},
	}, "line_items", []string{"item_count", "item_description", "item_amount"}, "doc_1", "k1")
	if len(cols) != 3 || len(rows) != 1 {
		t.Fatalf("unexpected shape: cols=%v rows=%v", cols, rows)
	}
	if rows[0][0] != "2" || rows[0][1] != "Widget" || rows[0][2] != "50" {
		t.Fatalf("expected [2 Widget 50], got %v", rows[0])
	}
}

func TestPostgresBuiltInColumnCollisionRejected(t *testing.T) {
	_, err := NewPostgresFromConfig("inv", pipeline.SinkConfig{
		DSN:       "postgres://localhost/db",
		Table:     "invoices",
		ColumnMap: map[string]string{"payload": "vendor"},
	})
	if err == nil || !strings.Contains(err.Error(), "collides") {
		t.Fatalf("expected built-in column collision error, got %v", err)
	}
}
