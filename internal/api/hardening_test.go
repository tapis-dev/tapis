package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func newHardeningTestServer(t *testing.T) (*Server, *engine.Engine) {
	t.Helper()
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	eng := engine.New(st, engine.Options{DataDir: tmp})
	cfg, err := pipeline.Parse([]byte(`
pipeline: secure_invoices
version: 1
extractor:
  provider: demo
  model: demo
  use_vendor_memory: true
schema:
  vendor_name: { type: string, required: true }
  invoice_no: { type: string, required: true }
  subtotal: { type: number, required: true }
  tax: { type: number, default: 0 }
  total: { type: number, required: true }
validators:
  - name: grand_total_math
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.02
routing:
  min_confidence: 0.85
  require_review_if:
    - field: total
      op: gte
      value: 10000
      message: High-value invoice requires manager approval
compliance:
  pii_fields: [vendor_name]
sink:
  type: jsonl
  path: ` + filepath.Join(tmp, "out.jsonl") + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	if err := eng.RegisterPipeline(context.Background(), cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}
	srv := NewServer(st, eng, "test")
	srv.SetUsers("alice:admin-secret:admin,bob:mgr-secret:manager,claire:clerk-secret:clerk")
	return srv, eng
}

func TestRBACAdminAndClerkGuards(t *testing.T) {
	srv, eng := newHardeningTestServer(t)

	// 1. Clerk must be forbidden from GET /api/v1/settings, dry-run, and eval/run.
	for _, tc := range []struct {
		method, path, body string
	}{
		{"GET", "/api/v1/settings", ""},
		{"POST", "/api/v1/pipelines/dry-run", `{"yaml":"pipeline: x"}`},
		{"POST", "/api/v1/eval/run", `{"pipeline":"secure_invoices"}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer clerk-secret")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s as clerk: expected 403, got %d (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// 2. Clerk cannot bypass require_review_if by editing total >= 10000 on approve.
	doc, err := eng.LoadSampleInvoice(context.Background(), "secure_invoices")
	if err != nil {
		t.Fatalf("LoadSampleInvoice: %v", err)
	}
	highValPayload, _ := json.Marshal(map[string]any{
		"data": map[string]any{
			"vendor_name": "ABC Trading Sdn Bhd",
			"invoice_no":  "INV-HIGH-1",
			"subtotal":    12000.0,
			"tax":         0.0,
			"total":       12000.0,
		},
	})
	req := httptest.NewRequest("POST", "/api/v1/documents/"+doc.Document.ID+"/approve", bytes.NewReader(highValPayload))
	req.Header.Set("Authorization", "Bearer clerk-secret")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected clerk high-value edit approve to be 403, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Clerk gets redacted pipeline config (no raw_yaml) and masked PII in GET /api/v1/documents/{id}.
	getReq := httptest.NewRequest("GET", "/api/v1/documents/"+doc.Document.ID, nil)
	getReq.Header.Set("Authorization", "Bearer clerk-secret")
	getRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET doc as clerk failed: %d", getRec.Code)
	}
	if strings.Contains(getRec.Body.String(), "ABC Trading Sdn Bhd") {
		t.Fatalf("expected vendor_name PII to be masked for non-admin, got %s", getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), "raw_yaml") {
		t.Fatalf("expected raw_yaml redacted for non-admin, got %s", getRec.Body.String())
	}
}

func TestHTMLUploadServedAsSandboxedAttachment(t *testing.T) {
	srv, eng := newHardeningTestServer(t)
	d, err := eng.Ingest(context.Background(), "secure_invoices", "evil.html", "text/html", []byte("<html><script>alert(1)</script></html>"), nil)
	if err != nil {
		t.Fatalf("Ingest html: %v", err)
	}
	req := httptest.NewRequest("GET", "/api/v1/documents/"+d.Document.ID+"/file", nil)
	req.Header.Set("Authorization", "Bearer admin-secret")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET file failed: %d", rec.Code)
	}
	if rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("expected application/octet-stream for html upload, got %q", rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("expected attachment disposition, got %q", rec.Header().Get("Content-Disposition"))
	}
	if rec.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("expected CSP sandbox header, got %q", rec.Header().Get("Content-Security-Policy"))
	}
}

func TestInboundTelegramSecretTokenWorksUnderAuthEnabled(t *testing.T) {
	srv, _ := newHardeningTestServer(t)
	t.Setenv("TELEGRAM_WEBHOOK_SECRET", "tg-secret-xyz")

	// Missing secret header must fail closed with 401 when auth is enabled.
	reqNoSecret := httptest.NewRequest("POST", "/api/v1/route/inbound-telegram", strings.NewReader(`{"message":{}}`))
	recNoSecret := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recNoSecret, reqNoSecret)
	if recNoSecret.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without telegram secret header, got %d", recNoSecret.Code)
	}

	// Valid Telegram secret header passes webhook auth without needing Tapis Bearer token!
	reqValid := httptest.NewRequest("POST", "/api/v1/route/inbound-telegram", strings.NewReader(`{"message":{}}`))
	reqValid.Header.Set("X-Telegram-Bot-Api-Secret-Token", "tg-secret-xyz")
	recValid := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid telegram secret header, got %d (%s)", recValid.Code, recValid.Body.String())
	}
}

func TestInboundWebhookSecretsEnforcedWithoutTapisAuth(t *testing.T) {
	// Even when Tapis API auth (TAPIS_API_TOKEN / TAPIS_USERS) is NOT enabled,
	// explicitly configured inbound webhook secrets must still reject forged requests with 401.
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	eng := engine.New(st, engine.Options{DataDir: tmp})
	cfg, err := pipeline.Parse([]byte(`
pipeline: webhook_sec
version: 1
extractor:
  provider: demo
  model: demo
schema:
  vendor_name: { type: string }
sink:
  type: jsonl
  path: ` + filepath.Join(tmp, "out.jsonl") + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	if err := eng.RegisterPipeline(context.Background(), cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}
	srv := NewServer(st, eng, "test") // authEnabled() == false

	t.Setenv("INBOUND_EMAIL_SECRET", "email-sec-123")
	t.Setenv("TELEGRAM_WEBHOOK_SECRET", "tg-sec-456")
	t.Setenv("WHATSAPP_APP_SECRET", "wa-sec-789")

	// 1. Forged inbound email secret -> 401
	reqEmail := httptest.NewRequest("POST", "/api/v1/pipelines/webhook_sec/inbound-email", strings.NewReader(`{}`))
	reqEmail.Header.Set("X-Tapis-Webhook-Secret", "wrong")
	recEmail := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recEmail, reqEmail)
	if recEmail.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forged inbound-email secret without Tapis auth, got %d", recEmail.Code)
	}

	// 2. Forged Telegram secret -> 401; valid -> 200
	reqTG := httptest.NewRequest("POST", "/api/v1/route/inbound-telegram", strings.NewReader(`{"message":{}}`))
	reqTG.Header.Set("X-Telegram-Bot-Api-Secret-Token", "wrong")
	recTG := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recTG, reqTG)
	if recTG.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forged telegram secret without Tapis auth, got %d", recTG.Code)
	}
	reqTGValid := httptest.NewRequest("POST", "/api/v1/route/inbound-telegram", strings.NewReader(`{"message":{}}`))
	reqTGValid.Header.Set("X-Telegram-Bot-Api-Secret-Token", "tg-sec-456")
	recTGValid := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recTGValid, reqTGValid)
	if recTGValid.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid telegram secret, got %d", recTGValid.Code)
	}

	// 3. Forged WhatsApp HMAC -> 401; valid HMAC -> 201
	waBody := []byte(`{"entry":[]}`)
	reqWA := httptest.NewRequest("POST", "/api/v1/route/inbound-whatsapp", bytes.NewReader(waBody))
	reqWA.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	recWA := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recWA, reqWA)
	if recWA.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forged whatsapp signature without Tapis auth, got %d", recWA.Code)
	}
	mac := hmac.New(sha256.New, []byte("wa-sec-789"))
	mac.Write(waBody)
	reqWAValid := httptest.NewRequest("POST", "/api/v1/route/inbound-whatsapp", bytes.NewReader(waBody))
	reqWAValid.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	recWAValid := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recWAValid, reqWAValid)
	if recWAValid.Code != http.StatusCreated && recWAValid.Code != http.StatusOK {
		t.Fatalf("expected 200/201 for valid whatsapp signature, got %d (%s)", recWAValid.Code, recWAValid.Body.String())
	}
}

func TestDocumentPreviewEndpointAndAttachmentlessInboundEmail(t *testing.T) {
	srv, eng := newHardeningTestServer(t)

	// 1. HTML document preview strips scripts and returns structured text, while /file stays sandboxed attachment.
	d, err := eng.Ingest(context.Background(), "secure_invoices", "receipt.html", "text/html",
		[]byte("<html><script>alert(1)</script><body><table><tr><td>Vendor</td><td>Straits Trading</td></tr></table></body></html>"), nil)
	if err != nil {
		t.Fatalf("Ingest html: %v", err)
	}
	prevReq := httptest.NewRequest("GET", "/api/v1/documents/"+d.Document.ID+"/preview", nil)
	prevReq.Header.Set("Authorization", "Bearer admin-secret")
	prevRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(prevRec, prevReq)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("GET preview failed: %d (%s)", prevRec.Code, prevRec.Body.String())
	}
	var prev struct {
		Kind        string `json:"kind"`
		FormatLabel string `json:"format_label"`
		PreviewText string `json:"preview_text"`
	}
	if err := json.Unmarshal(prevRec.Body.Bytes(), &prev); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if prev.Kind != "text" || strings.Contains(prev.PreviewText, "alert(1)") || !strings.Contains(prev.PreviewText, "Straits Trading") {
		t.Fatalf("unexpected preview payload: %+v", prev)
	}

	// 2. Attachment-less HTML inbound email webhook ingests cleanly as email_body.html.
	t.Setenv("INBOUND_EMAIL_SECRET", "mail-sec-1")
	emailBody := `{"from":"billing@vendor.example","subject":"Invoice 881","html":"<table><tr><td>Total</td><td>RM 120.00</td></tr></table>"}`
	emailReq := httptest.NewRequest("POST", "/api/v1/pipelines/secure_invoices/inbound-email", strings.NewReader(emailBody))
	emailReq.Header.Set("X-Tapis-Webhook-Secret", "mail-sec-1")
	emailRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(emailRec, emailReq)
	if emailRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for attachment-less HTML inbound email, got %d (%s)", emailRec.Code, emailRec.Body.String())
	}
}
