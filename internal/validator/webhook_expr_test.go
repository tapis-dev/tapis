package validator

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
)

func TestExprAndWebhookValidators(t *testing.T) {
	t.Setenv("TAPIS_SECRET_COMPLIANCE_TEST", "top-secret-compliance-key")

	var gotSig string
	var gotBody []byte
	var shouldFailHTTP bool
	var validResponse bool

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Tapis-Signature")
		gotBody, _ = io.ReadAll(r.Body)
		if shouldFailHTTP {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if validResponse {
			_ = json.NewEncoder(w).Encode(map[string]any{"valid": true})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"valid":   false,
				"field":   "supplier_vat_id",
				"message": "VIES registry reports VAT ID inactive",
			})
		}
	}))
	defer ts.Close()

	cfgYAML := []byte(`
pipeline: eu_invoice_advanced
version: 1
schema:
  supplier_vat_id: { type: string, required: true }
  iban: { type: string }
  currency: { type: string, enum: ["EUR", "MYR", "USD"] }
  tax: { type: number }
  total: { type: number, required: true }
  line_items:
    type: array
    items:
      amount: { type: number }
      tax_rate: { type: number }
validators:
  - name: mixed_tax_rate_reconcile
    type: expr
    field: tax
    expr: 'abs(sum_product(doc.line_items, "amount", "tax_rate") - get_num(doc, "tax")) <= 0.02'
    message: "Per-line mixed tax sum does not match header tax"
  - name: iban_mod97
    type: expr
    field: iban
    expr: '!has_field(doc, "iban") || iban_valid(get_str(doc, "iban"))'
    message: "Invalid IBAN check digit"
  - name: vies_vat_check
    type: webhook
    url: "` + ts.URL + `"
    secret_env: "TAPIS_SECRET_COMPLIANCE_TEST"
    field: supplier_vat_id
    timeout_ms: 2000
routing:
  min_confidence: 0.90
  require_review_if:
    - field: total
      expr: 'get_str(doc, "currency") == "EUR" && get_num(doc, "total") >= 20000.0'
      message: "High-value EUR invoice requires CFO review"
sink:
  type: jsonl
  path: ./data/test.jsonl
`)

	cfg, err := pipeline.Parse(cfgYAML)
	if err != nil {
		t.Fatalf("pipeline.Parse failed: %v", err)
	}

	validDoc := map[string]any{
		"supplier_vat_id": "DE123456789",
		"iban":            "DE89 3704 0044 0532 0130 00",
		"currency":        "EUR",
		"tax":             140.0,
		"total":           2640.0,
		"line_items": []any{
			map[string]any{"amount": 500.0, "tax_rate": 0.0},
			map[string]any{"amount": 1000.0, "tax_rate": 0.06},
			map[string]any{"amount": 1000.0, "tax_rate": 0.08},
		},
	}

	// 1. All pass including HMAC-signed webhook.
	validResponse = true
	shouldFailHTTP = false
	errs := EvaluateWithOptions(context.Background(), cfg, validDoc, Options{HTTPClient: ts.Client()})
	if len(errs) != 0 {
		t.Fatalf("expected 0 errors, got %+v", errs)
	}
	mac := hmac.New(sha256.New, []byte("top-secret-compliance-key"))
	mac.Write(gotBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("HMAC signature mismatch: got %q want %q", gotSig, wantSig)
	}
	if trigs := EvaluateReviewTriggers(cfg, validDoc); len(trigs) != 0 {
		t.Fatalf("expected 0 review triggers for total=2640, got %+v", trigs)
	}

	// 2. Webhook rejects inactive VAT ID + bad IBAN + CEL review trigger fires.
	validResponse = false
	badDoc := map[string]any{
		"supplier_vat_id": "DE999999999",
		"iban":            "DE89 3704 0044 0532 0130 01",
		"currency":        "EUR",
		"tax":             100.0,
		"total":           25000.0,
		"line_items": []any{
			map[string]any{"amount": 1000.0, "tax_rate": 0.19},
		},
	}
	errs = EvaluateWithOptions(context.Background(), cfg, badDoc, Options{HTTPClient: ts.Client()})
	if len(errs) != 3 {
		t.Fatalf("expected 3 validation errors (expr tax + expr iban + webhook), got %d: %+v", len(errs), errs)
	}
	trigs := EvaluateReviewTriggers(cfg, badDoc)
	if len(trigs) != 1 || trigs[0].Rule != "require_review_if" {
		t.Fatalf("expected CEL require_review_if trigger to fire, got %+v", trigs)
	}

	// 3. External webhook 503 fails closed by default (intercepts to NEEDS_REVIEW).
	shouldFailHTTP = true
	errs = EvaluateWithOptions(context.Background(), cfg, validDoc, Options{HTTPClient: ts.Client()})
	if len(errs) != 1 || errs[0].Rule != "vies_vat_check" {
		t.Fatalf("expected fail-closed webhook error on HTTP 503, got %+v", errs)
	}
}
