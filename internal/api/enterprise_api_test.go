package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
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

func TestEnterpriseAPIRBACDryRunMessagingExportAndAlerts(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tapis.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	eng := engine.New(st, engine.Options{DataDir: dir})
	cfg, err := pipeline.LoadFile("../../examples/pipelines/supplier_invoices.yaml")
	if err != nil {
		t.Fatalf("load pipeline: %v", err)
	}
	cfg.Sink.Path = filepath.Join(dir, "out.jsonl")
	cfg.Routing.MatchKeywords = []string{"invoice", "subtotal"}
	cfg.Routing.RequireReviewIf = []pipeline.ReviewTrigger{{
		Field:   "total",
		Op:      "gte",
		Value:   1000,
		Message: "Invoices >= 1000 require manager sign-off",
	}}
	if err := eng.RegisterPipeline(context.Background(), cfg); err != nil {
		t.Fatalf("register pipeline: %v", err)
	}

	srv := NewServer(st, eng, "test")
	srv.SetUsers("alice:adminpass:admin,bob:mgrpass:manager,claire:clerkpass:clerk")

	// 1. RBAC: clerk cannot save settings (403)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(`{"monthly_cap_usd":50}`))
	req.SetBasicAuth("claire", "clerkpass")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for clerk on PUT /settings, got %d", rec.Code)
	}

	// 2. Load sample invoice as clerk (total 1314.40 triggers require_review_if >= 1000)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/pipelines/supplier_invoices/sample", nil)
	req.SetBasicAuth("claire", "clerkpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on sample load, got %d (%s)", rec.Code, rec.Body.String())
	}
	var sampleDetail engine.DocumentDetail
	_ = json.Unmarshal(rec.Body.Bytes(), &sampleDetail)
	docID := sampleDetail.Document.ID

	// Clerk cannot approve a policy-flagged document (403)
	edited := sampleDetail.Extraction.Data
	edited["tax"] = 74.40
	approveBody, _ := json.Marshal(map[string]any{"data": edited, "note": "fixed tax"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID+"/approve", bytes.NewReader(approveBody))
	req.SetBasicAuth("claire", "clerkpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for clerk approving policy-flagged doc, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Manager CAN approve, and real username "bob" is recorded in corrections
	req = httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID+"/approve", bytes.NewReader(approveBody))
	req.SetBasicAuth("bob", "mgrpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for manager approval, got %d (%s)", rec.Code, rec.Body.String())
	}
	cors, _ := st.ListCorrections(context.Background(), "supplier_invoices", 10)
	if len(cors) == 0 || cors[0].Reviewer != "bob" {
		t.Fatalf("expected real reviewer 'bob' in audit correction, got %+v", cors)
	}

	// 3. Flat CSV export returns header + expanded line items
	req = httptest.NewRequest(http.MethodGet, "/api/v1/pipelines/supplier_invoices/export?format=csv_flat&status=DELIVERED", nil)
	req.SetBasicAuth("bob", "mgrpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "item_description") {
		t.Fatalf("expected flat CSV export with item_description column, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Dry-Run executes in memory with zero DB mutation
	beforeDocs, _ := st.ListDocuments(context.Background(), "", "", 50)
	dryBody, _ := json.Marshal(map[string]any{"yaml": cfg.RawYAML, "use_sample": true})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/pipelines/dry-run", bytes.NewReader(dryBody))
	req.SetBasicAuth("alice", "adminpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on dry-run, got %d (%s)", rec.Code, rec.Body.String())
	}
	afterDocs, _ := st.ListDocuments(context.Background(), "", "", 50)
	if len(afterDocs) != len(beforeDocs) {
		t.Fatalf("dry-run mutated documents count (%d -> %d)", len(beforeDocs), len(afterDocs))
	}

	// 5. Telegram & WhatsApp inbound webhooks (auto-routed)
	b64 := base64.StdEncoding.EncodeToString([]byte("Invoice #INV-TG-1 Subtotal 100"))
	tgPayload := `{"message":{"from":{"username":"ops_driver"},"document":{"file_id":"f1","file_name":"tg_invoice.txt","mime_type":"text/plain","file_base64":"` + b64 + `"}}}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/route/inbound-telegram", strings.NewReader(tgPayload))
	req.SetBasicAuth("alice", "adminpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on telegram webhook, got %d (%s)", rec.Code, rec.Body.String())
	}

	t.Setenv("WHATSAPP_APP_SECRET", "wa-secret-123")
	waPayload := `{"entry":[{"changes":[{"value":{"messages":[{"from":"60123456789","type":"document","document":{"id":"m1","filename":"wa_invoice.txt","mime_type":"text/plain","file_base64":"` + b64 + `"}}]}}]}]}`
	mac := hmac.New(sha256.New, []byte("wa-secret-123"))
	mac.Write([]byte(waPayload))
	req = httptest.NewRequest(http.MethodPost, "/api/v1/route/inbound-whatsapp", strings.NewReader(waPayload))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.SetBasicAuth("alice", "adminpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on signed whatsapp webhook, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 6. Test Alert webhook endpoint
	alertHit := false
	alertSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		alertHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer alertSrv.Close()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/settings/test-alert", bytes.NewBufferString(`{"url":"`+alertSrv.URL+`"}`))
	req.SetBasicAuth("alice", "adminpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !alertHit {
		t.Fatalf("expected alert webhook delivery ok, got code=%d hit=%v", rec.Code, alertHit)
	}

	// 7. Compliance purge endpoint (admin)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/purge-expired", nil)
	req.SetBasicAuth("alice", "adminpass")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on compliance purge, got %d", rec.Code)
	}
}
