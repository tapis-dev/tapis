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
		{
			name: "digits_only folds Arabic-Indic and punctuation",
			expr: `digits_only("٣٠-٧١٢٣٤٥٦٧-١") == "30712345671"`,
			want: true,
		},
		{
			name: "Argentina CUIT Mod-11 valid via weighted_sum",
			expr: `size(digits_only("30-71234567-1")) == 11 && ((weighted_sum("30-71234567-1", [5,4,3,2,7,6,5,4,3,2]) % 11 == 0 ? 0 : (weighted_sum("30-71234567-1", [5,4,3,2,7,6,5,4,3,2]) % 11 == 1 ? 9 : 11 - (weighted_sum("30-71234567-1", [5,4,3,2,7,6,5,4,3,2]) % 11))) == digit_at("30-71234567-1", 10))`,
			want: true,
		},
		{
			name: "Argentina CUIT Mod-11 tampered digit caught",
			expr: `((weighted_sum("30-71234567-9", [5,4,3,2,7,6,5,4,3,2]) % 11 == 0 ? 0 : (weighted_sum("30-71234567-9", [5,4,3,2,7,6,5,4,3,2]) % 11 == 1 ? 9 : 11 - (weighted_sum("30-71234567-9", [5,4,3,2,7,6,5,4,3,2]) % 11))) == digit_at("30-71234567-9", 10))`,
			want: false,
		},
		{
			name: "Brazil CNPJ dual Mod-11 valid via weighted_sum",
			expr: `size(digits_only("11.222.333/0001-81")) == 14 && ((weighted_sum("11.222.333/0001-81", [5,4,3,2,9,8,7,6,5,4,3,2]) % 11 < 2 ? 0 : 11 - (weighted_sum("11.222.333/0001-81", [5,4,3,2,9,8,7,6,5,4,3,2]) % 11)) == digit_at("11.222.333/0001-81", 12)) && ((weighted_sum("11.222.333/0001-81", [6,5,4,3,2,9,8,7,6,5,4,3,2]) % 11 < 2 ? 0 : 11 - (weighted_sum("11.222.333/0001-81", [6,5,4,3,2,9,8,7,6,5,4,3,2]) % 11)) == digit_at("11.222.333/0001-81", 13))`,
			want: true,
		},
		{
			name: "Brazil CNPJ tampered check digit caught",
			expr: `((weighted_sum("11.222.333/0001-82", [6,5,4,3,2,9,8,7,6,5,4,3,2]) % 11 < 2 ? 0 : 11 - (weighted_sum("11.222.333/0001-82", [6,5,4,3,2,9,8,7,6,5,4,3,2]) % 11)) == digit_at("11.222.333/0001-82", 13))`,
			want: false,
		},
		{
			name: "Japan Corporate Number Mod-9 via weighted_sum with leading zero weight",
			expr: `(9 - (weighted_sum("T3000012010001", [0,2,1,2,1,2,1,2,1,2,1,2,1]) % 9)) == digit_at("T3000012010001", 0)`,
			want: true,
		},
		{
			name: "EU locale string parsed by num() in CEL",
			expr: `abs(num("AR$ 1.240,50") - 1240.50) < 0.001`,
			want: true,
		},
		{
			name: "Luhn rejects all-zero placeholder",
			expr: `luhn_valid("0000000000000000")`,
			want: false,
		},
		{
			name: "distinct_chars catches all-zero CNPJ placeholder",
			expr: `distinct_chars(digits_only("00.000.000/0000-00")) > 1`,
			want: false,
		},
		{
			name: "Spain NIF Mod-23 alphanumeric check via char_at",
			expr: `char_at("TRWAGMYFPDXBNJZSQVHLCKE", int(digits_only("12345678Z")) % 23) == char_at("12345678Z", 8)`,
			want: true,
		},
		{
			name: "weighted_sum_alphabet Base-36 alphanumeric ID",
			expr: `weighted_sum_alphabet("A1B", "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ", [1, 2, 3]) == (10*1 + 1*2 + 11*3)`,
			want: true,
		},
		{
			name: "luhn_mod_n Base-36 rejects all-same and validates genuine check char",
			expr: `luhn_mod_n("27AAPFU0939F1ZV", "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ") && !luhn_mod_n("000000000000000", "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ")`,
			want: true,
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
