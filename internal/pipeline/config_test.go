package pipeline

import "testing"

func TestParseAndRenderIdempotencyKey(t *testing.T) {
	yamlCfg := `
pipeline: supplier_invoices
version: 1
extractor:
  provider: auto
schema:
  vendor_name: { type: string, required: true }
  invoice_no: { type: string, required: true }
  total: { type: number, required: true }
validators:
  - name: pos_total
    type: gt
    field: total
    value: 0
sink:
  type: jsonl
  path: ./data/out.jsonl
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
`
	cfg, err := Parse([]byte(yamlCfg))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if cfg.Routing.MinConfidence != 0.90 {
		t.Fatalf("expected default min_confidence 0.90, got %v", cfg.Routing.MinConfidence)
	}
	key := cfg.RenderIdempotencyKey(map[string]any{
		"vendor_name": "  ABC Trading   Sdn Bhd ",
		"invoice_no":  "INV-2026-0891",
	}, "doc_1")
	want := "supplier_invoices:abc_trading_sdn_bhd:inv-2026-0891"
	if key != want {
		t.Fatalf("got key %q, want %q", key, want)
	}
}

func TestParseRejectsInvalidValidator(t *testing.T) {
	yamlCfg := `
pipeline: bad_pipe
schema:
  total: { type: number }
validators:
  - name: broken
    type: unknown_rule
`
	if _, err := Parse([]byte(yamlCfg)); err == nil {
		t.Fatal("expected error for unsupported validator type")
	}
}

func TestParseRejectsUnknownNormalizerOp(t *testing.T) {
	yamlCfg := `
pipeline: bad_norm
schema:
  issue_date: { type: date, normalize: [date_to_is0] }
`
	if _, err := Parse([]byte(yamlCfg)); err == nil {
		t.Fatal("expected error for unsupported normalizer op typo")
	}
}

func TestParseStrictKnownFieldsAndContractInvariants(t *testing.T) {
	badCases := []struct {
		name string
		yaml string
	}{
		{
			name: "typo normalise rejected by KnownFields",
			yaml: "pipeline: typo_norm\nschema:\n  a: { type: string, normalise: [trim] }\n",
		},
		{
			name: "typo localOnly rejected by KnownFields",
			yaml: "pipeline: typo_local\ncompliance:\n  localOnly: true\nschema:\n  a: { type: string }\n",
		},
		{
			name: "typo when.equal rejected by KnownFields",
			yaml: "pipeline: typo_when\nschema:\n  a: { type: string }\nvalidators:\n  - name: r1\n    type: regex\n    field: a\n    pattern: '^a$'\n    when: { field: a, equal: 'a' }\n",
		},
		{
			name: "unsupported future version rejected",
			yaml: "pipeline: future_ver\nversion: 99\nschema:\n  a: { type: string }\n",
		},
		{
			name: "invalid on_duplicate rejected",
			yaml: "pipeline: bad_dup\nrouting:\n  on_duplicate: ignore_forever\nschema:\n  a: { type: string }\n",
		},
		{
			name: "empty when operator rejected",
			yaml: "pipeline: empty_when\nschema:\n  a: { type: string }\nvalidators:\n  - name: r1\n    type: regex\n    field: a\n    pattern: '^a$'\n    when: { field: a }\n",
		},
		{
			name: "multi-document YAML stream rejected",
			yaml: "pipeline: doc_one\nschema:\n  a: { type: string }\n---\npipeline: doc_two\nschema:\n  b: { type: string }\n",
		},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.yaml)); err == nil {
				t.Fatalf("expected strict Parse error for %s, got nil", tc.name)
			}
		})
	}
}
