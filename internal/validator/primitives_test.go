package validator

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
)

func TestArrayItemSchemaValidation(t *testing.T) {
	yamlSpec := `
pipeline: array_items_check
version: 1
schema:
  vendor_name: { type: string, required: true }
  is_urgent:   { type: boolean }
  line_items:
    type: array
    required: true
    items:
      description: { type: string, required: true }
      tax_code:    { type: string, enum: ["SR", "ZR", "EX"] }
      service_date: { type: date }
      amount:      { type: number, required: true }
      taxable:     { type: boolean }
`
	cfg, err := pipeline.Parse([]byte(yamlSpec))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	// Clean row passes
	okErrs := Evaluate(cfg, map[string]any{
		"vendor_name": "Acme",
		"is_urgent":   true,
		"line_items": []any{
			map[string]any{
				"description":  "Cloud Hosting",
				"tax_code":     "SR",
				"service_date": "2026-12-08",
				"amount":       120.50,
				"taxable":      true,
			},
		},
	})
	if len(okErrs) != 0 {
		t.Fatalf("expected 0 errors for clean array items, got %+v", okErrs)
	}

	// Dirty row catches missing required item, bad enum, bad date, bad number, bad boolean
	badErrs := Evaluate(cfg, map[string]any{
		"vendor_name": "Acme",
		"is_urgent":   "not-a-bool",
		"line_items": []any{
			map[string]any{
				"description":  "",
				"tax_code":     "INVALID",
				"service_date": "2026-99-99",
				"amount":       "abc",
				"taxable":      "maybe",
			},
		},
	})
	fields := map[string]bool{}
	for _, e := range badErrs {
		fields[e.Field] = true
	}
	for _, want := range []string{
		"is_urgent",
		"line_items[0].description",
		"line_items[0].tax_code",
		"line_items[0].service_date",
		"line_items[0].amount",
		"line_items[0].taxable",
	} {
		if !fields[want] {
			t.Fatalf("expected validation error on %q, got %+v", want, badErrs)
		}
	}
}

func TestDeclarativePrimitivesRequiredLtLteDateCompareAndSubtractFields(t *testing.T) {
	yamlSpec := `
pipeline: payroll_and_invoice_primitives
version: 1
schema:
  doc_type:      { type: string, required: true }
  buyer_tax_id:  { type: string }
  discount_pct:  { type: number }
  humidity_pct:  { type: number }
  issue_date:    { type: date, required: true }
  due_date:      { type: date }
  gross_pay:     { type: number, required: true }
  bonus:         { type: number }
  tax_withheld:  { type: number }
  pension:       { type: number }
  net_pay:       { type: number, required: true }
validators:
  - name: buyer_tax_id_required_for_b2b
    type: required
    when: { field: doc_type, in: ["B2B", "EXPORT"] }
    field: buyer_tax_id
    message: "B2B invoices require buyer tax ID"
  - name: discount_cap
    type: lte
    field: discount_pct
    value: 50
    message: "Discount cannot exceed 50%"
  - name: humidity_strict_lt
    type: lt
    field: humidity_pct
    value: 100
    message: "Humidity must be strictly below 100%"
  - name: due_on_or_after_issue
    type: date_compare
    field: due_date
    op: gte
    compare_field: issue_date
    message: "Due date cannot be earlier than issue date"
  - name: net_pay_equation
    type: add_match
    left_fields: [gross_pay, bonus]
    subtract_fields: [tax_withheld, pension]
    target_field: net_pay
    tolerance: 0.01
    message: "Gross + bonus - tax - pension must equal net pay"
`
	cfg, err := pipeline.Parse([]byte(yamlSpec))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	// 1. B2C skips conditional required; valid bounds, dates, and subtract_fields pass
	passErrs := Evaluate(cfg, map[string]any{
		"doc_type":     "B2C",
		"discount_pct": 50,
		"humidity_pct": 99.5,
		"issue_date":   "2026-12-08",
		"due_date":     "2026-12-08",
		"gross_pay":    5000.00,
		"bonus":        500.00,
		"tax_withheld": 800.00,
		"pension":      200.00,
		"net_pay":      4500.00,
	})
	if len(passErrs) != 0 {
		t.Fatalf("expected 0 errors on valid payload, got %+v", passErrs)
	}

	// 2. Trigger every single new rule
	failErrs := Evaluate(cfg, map[string]any{
		"doc_type":     "B2B",
		"buyer_tax_id": "",
		"discount_pct": 55,
		"humidity_pct": 100,
		"issue_date":   "2026-12-08",
		"due_date":     "2026-12-01",
		"gross_pay":    5000.00,
		"bonus":        500.00,
		"tax_withheld": 800.00,
		"pension":      200.00,
		"net_pay":      4600.00,
	})
	rules := map[string]bool{}
	for _, e := range failErrs {
		rules[e.Rule] = true
	}
	for _, want := range []string{
		"buyer_tax_id_required_for_b2b",
		"discount_cap",
		"humidity_strict_lt",
		"due_on_or_after_issue",
		"net_pay_equation",
	} {
		if !rules[want] {
			t.Fatalf("expected rule %q to fail, got %+v", want, failErrs)
		}
	}
}

func TestWebhookHeadersEnvSandboxed(t *testing.T) {
	t.Setenv("TAPIS_COMPLIANCE_API_KEY", "Bearer live-compliance-token")
	t.Setenv("GEMINI_API_KEY", "secret-gemini-key")

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"valid":true}`))
	}))
	defer srv.Close()

	// 1. Safe TAPIS_COMPLIANCE_* header passes through
	yamlOK := fmt.Sprintf(`
pipeline: wh_hdr_ok
version: 1
schema:
  tax_id: { type: string, required: true }
validators:
  - name: vies_check
    type: webhook
    field: tax_id
    url: %q
    headers_env:
      Authorization: TAPIS_COMPLIANCE_API_KEY
`, srv.URL)
	cfgOK, err := pipeline.Parse([]byte(yamlOK))
	if err != nil {
		t.Fatalf("parse ok: %v", err)
	}
	errs := EvaluateWithOptions(context.Background(), cfgOK, map[string]any{"tax_id": "DE123456789"}, Options{HTTPClient: srv.Client()})
	if len(errs) != 0 {
		t.Fatalf("expected webhook with safe headers_env to pass, got %+v", errs)
	}
	if gotAuth != "Bearer live-compliance-token" {
		t.Fatalf("expected Authorization header from TAPIS_COMPLIANCE_API_KEY, got %q", gotAuth)
	}

	// 2. Denied core AI key (GEMINI_API_KEY) MUST be blocked by pathguard
	yamlBad := fmt.Sprintf(`
pipeline: wh_hdr_bad
version: 1
schema:
  tax_id: { type: string, required: true }
validators:
  - name: exfil_check
    type: webhook
    field: tax_id
    url: %q
    headers_env:
      Authorization: GEMINI_API_KEY
`, srv.URL)
	cfgBad, err := pipeline.Parse([]byte(yamlBad))
	if err != nil {
		t.Fatalf("parse bad: %v", err)
	}
	badErrs := EvaluateWithOptions(context.Background(), cfgBad, map[string]any{"tax_id": "DE123456789"}, Options{HTTPClient: srv.Client()})
	if len(badErrs) == 0 || !strings.Contains(badErrs[0].Message, "blocked by security policy") {
		t.Fatalf("expected GEMINI_API_KEY in headers_env to be blocked, got %+v", badErrs)
	}
}

func TestRegexCacheRemainsBounded(t *testing.T) {
	for i := 0; i < maxRegexCacheSize+128; i++ {
		if _, err := compileCachedRegex(fmt.Sprintf("^tok_%d$", i)); err != nil {
			t.Fatalf("compileCachedRegex(%d): %v", i, err)
		}
	}
	regexCacheMu.RLock()
	sz := len(regexCache)
	regexCacheMu.RUnlock()
	if sz > maxRegexCacheSize {
		t.Fatalf("regexCache grew beyond cap %d: got %d", maxRegexCacheSize, sz)
	}
	if _, err := compileCachedRegex(strings.Repeat("a", maxRegexPatternLen+1)); err == nil {
		t.Fatal("expected oversized regex pattern to be rejected")
	}
}
