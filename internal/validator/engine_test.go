package validator

import (
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
)

func TestDeterministicMathCatch(t *testing.T) {
	cfg, err := pipeline.LoadFile("../../examples/pipelines/supplier_invoices.yaml")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	// Intentional RM 10.00 tax/total mismatch
	bad := map[string]any{
		"vendor_name":  "ABC Trading Sdn Bhd",
		"invoice_no":   "INV-2026-0891",
		"invoice_date": "2026-12-01",
		"currency":     "MYR",
		"line_items": []any{
			map[string]any{"description": "Bearing Kit A", "qty": 10.0, "unit_price": 100.0, "amount": 1000.0},
			map[string]any{"description": "Express Freight", "qty": 1.0, "unit_price": 240.0, "amount": 240.0},
		},
		"subtotal": 1240.0,
		"tax":      0.0,
		"total":    1250.0,
	}

	errs := Evaluate(cfg, bad)
	if len(errs) != 1 {
		t.Fatalf("expected 1 validation error, got %d: %+v", len(errs), errs)
	}
	if errs[0].Rule != "grand_total_math" || errs[0].Field != "total" {
		t.Fatalf("unexpected validation error: %+v", errs[0])
	}

	// Fix tax to 10.0 -> all rules should pass cleanly
	bad["tax"] = 10.0
	errs = Evaluate(cfg, bad)
	if len(errs) != 0 {
		t.Fatalf("expected 0 errors after fix, got %+v", errs)
	}
}
