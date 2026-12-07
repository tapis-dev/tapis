package expr

import "testing"

func TestCELFinancialAndComplianceFunctions(t *testing.T) {
	doc := map[string]any{
		"invoice_date":   "2026-12-01",
		"due_date":       "2026-12-31",
		"reverse_charge": true,
		"vat_amount":     0.0,
		"iban":           "DE89 3704 0044 0532 0130 00",
		"card_ref":       "79927398713",
		"tax":            140.0,
		"line_items": []any{
			map[string]any{"description": "Exempt goods", "amount": 500.0, "tax_rate": 0.0},
			map[string]any{"description": "Consulting", "amount": 1000.0, "tax_rate": 0.06},
			map[string]any{"description": "Cloud Infra", "amount": 1000.0, "tax_rate": 0.08},
		},
	}

	cases := []struct {
		name string
		expr string
		want bool
	}{
		{
			name: "due date on or after invoice date",
			expr: `!has_field(doc, "due_date") || get_str(doc, "due_date") >= get_str(doc, "invoice_date")`,
			want: true,
		},
		{
			name: "mixed line tax rates match total tax",
			expr: `abs(sum_product(doc.line_items, "amount", "tax_rate") - get_num(doc, "tax")) <= 0.02`,
			want: true,
		},
		{
			name: "sum_by line amounts",
			expr: `sum_by(doc.line_items, "amount") == 2500.0`,
			want: true,
		},
		{
			name: "reverse charge requires zero vat",
			expr: `!get_bool(doc, "reverse_charge") || get_num(doc, "vat_amount") == 0.0`,
			want: true,
		},
		{
			name: "valid German IBAN mod-97",
			expr: `iban_valid(get_str(doc, "iban"))`,
			want: true,
		},
		{
			name: "invalid IBAN caught",
			expr: `iban_valid("DE89 3704 0044 0532 0130 01")`,
			want: false,
		},
		{
			name: "valid Luhn check digit",
			expr: `luhn_valid(get_str(doc, "card_ref"))`,
			want: true,
		},
		{
			name: "invalid Luhn caught",
			expr: `luhn_valid("79927398714")`,
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EvalBool(tc.expr, doc)
			if err != nil {
				t.Fatalf("EvalBool(%q) error: %v", tc.expr, err)
			}
			if got != tc.want {
				t.Fatalf("EvalBool(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}

	if _, err := Compile(`1 + 2`); err == nil {
		t.Fatalf("expected non-bool expression to fail compile")
	}
	if _, err := Compile(`get_num(doc, "total"`); err == nil {
		t.Fatalf("expected syntax error expression to fail compile")
	}
}
