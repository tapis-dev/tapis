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

func TestConditionalRatioInAndReviewTriggers(t *testing.T) {
	yamlCfg := `
pipeline: my_sst_test
schema:
  currency: { type: string, required: true, enum: [MYR, USD] }
  subtotal: { type: number, required: true }
  tax: { type: number, default: 0 }
  total: { type: number, required: true }
validators:
  - name: my_sst_rate
    type: ratio_in
    when:
      field: tax
      gt: 0
    field: tax
    denominator_field: subtotal
    allowed_ratios: [0.06, 0.08]
    tolerance: 0.003
    message: "SST must be 6% or 8%"
routing:
  require_review_if:
    - field: total
      op: gte
      value: 10000
      message: "Invoices >= 10,000 require human finance sign-off"
sink:
  type: jsonl
  path: ./data/test.jsonl
`
	cfg, err := pipeline.Parse([]byte(yamlCfg))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// 1. Tax = 0 -> conditional ratio_in skipped cleanly!
	if errs := Evaluate(cfg, map[string]any{"currency": "MYR", "subtotal": 100.0, "tax": 0.0, "total": 100.0}); len(errs) != 0 {
		t.Fatalf("expected tax=0 to skip ratio_in, got %+v", errs)
	}

	// 2. Tax = 12% -> ratio_in catches invalid SST rate!
	if errs := Evaluate(cfg, map[string]any{"currency": "MYR", "subtotal": 100.0, "tax": 12.0, "total": 112.0}); len(errs) != 1 || errs[0].Rule != "my_sst_rate" {
		t.Fatalf("expected my_sst_rate error, got %+v", errs)
	}

	// 3. Invalid enum currency -> schema_enum catches it!
	if errs := Evaluate(cfg, map[string]any{"currency": "EUR", "subtotal": 100.0, "tax": 6.0, "total": 106.0}); len(errs) != 1 || errs[0].Rule != "schema_enum" {
		t.Fatalf("expected schema_enum error, got %+v", errs)
	}

	// 4. High value >= 10,000 -> require_review_if fires even though math & SST 8% pass!
	trigs := EvaluateReviewTriggers(cfg, map[string]any{"currency": "MYR", "subtotal": 10000.0, "tax": 800.0, "total": 10800.0})
	if len(trigs) != 1 || trigs[0].Rule != "require_review_if" {
		t.Fatalf("expected require_review_if trigger, got %+v", trigs)
	}
}
