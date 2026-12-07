package sink

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"
)

func TestCSVFlatSinkExpandsLineItemsForAccountingImport(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "autocount_export.csv")
	s := NewCSVFlat(outPath, "line_items", nil)

	data := map[string]any{
		"vendor_name": "ABC Sdn Bhd",
		"invoice_no":  "INV-1",
		"total":       1314.40,
		"line_items": []any{
			map[string]any{"description": "Bearing Kit", "qty": 10, "amount": 1000.0},
			map[string]any{"description": "Handling", "qty": 1, "amount": 240.0},
		},
	}

	receipt, err := s.Deliver(context.Background(), "my_sst_einvoice:C258::INV-1", data)
	if err != nil {
		t.Fatalf("Deliver failed: %v", err)
	}
	if receipt.SinkType != "csv_flat" {
		t.Fatalf("unexpected sink type %q", receipt.SinkType)
	}

	// Second delivery with same idempotency key must be an idempotent no-op.
	if _, err := s.Deliver(context.Background(), "my_sst_einvoice:C258::INV-1", data); err != nil {
		t.Fatalf("second idempotent Deliver failed: %v", err)
	}

	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("open csv: %v", err)
	}
	defer f.Close()

	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows (header + 2 line items, deduped on replay), got %d: %+v", len(rows), rows)
	}
}
