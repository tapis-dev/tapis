package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestVerifiedSelfCorrectionAutoLearningAndNextDocInjection(t *testing.T) {
	var calls int32
	var seenSelfCorrectionFeedback int32
	var seenLearnedMemoryOnDoc2 int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		bodyStr := string(bodyBytes)
		n := atomic.AddInt32(&calls, 1)

		var payload map[string]any
		switch {
		case strings.Contains(bodyStr, "SELF-CORRECTION FEEDBACK"):
			atomic.StoreInt32(&seenSelfCorrectionFeedback, 1)
			payload = map[string]any{
				"data": map[string]any{
					"vendor_name":  "Acme Logistics Sdn Bhd",
					"invoice_no":   "INV-SC-1001",
					"subtotal":     100.0,
					"tax":          8.0,
					"total":        108.0,
					"bank_account": "1234-5678-9012",
				},
				"confidences": map[string]float64{
					"vendor_name": 0.99, "invoice_no": 0.99, "subtotal": 0.99, "tax": 0.99, "total": 0.99, "bank_account": 0.99,
				},
			}
		case n == 1:
			// Attempt 1 intentionally has wrong total (110 vs 108) to trigger deterministic self-correction.
			payload = map[string]any{
				"data": map[string]any{
					"vendor_name":  "Acme Logistics Sdn Bhd",
					"invoice_no":   "INV-SC-1001",
					"subtotal":     100.0,
					"tax":          8.0,
					"total":        110.0,
					"bank_account": "1234-5678-9012",
				},
				"confidences": map[string]float64{
					"vendor_name": 0.99, "invoice_no": 0.99, "subtotal": 0.99, "tax": 0.99, "total": 0.99, "bank_account": 0.99,
				},
			}
		case strings.Contains(bodyStr, "Auto-learned after deterministic self-correction"):
			// Doc #2 vendor-memory retry receives the auto-learned rule from Doc #1 and fixes total.
			atomic.StoreInt32(&seenLearnedMemoryOnDoc2, 1)
			payload = map[string]any{
				"data": map[string]any{
					"vendor_name":  "Acme Logistics Sdn Bhd",
					"invoice_no":   "INV-SC-1002",
					"subtotal":     200.0,
					"tax":          16.0,
					"total":        216.0,
					"bank_account": "1234-5678-9012",
				},
				"confidences": map[string]float64{
					"vendor_name": 0.99, "invoice_no": 0.99, "subtotal": 0.99, "tax": 0.99, "total": 0.99, "bank_account": 0.99,
				},
			}
		default:
			// Doc #2 Attempt 1 makes the same total mistake before vendor memory is attached.
			payload = map[string]any{
				"data": map[string]any{
					"vendor_name":  "Acme Logistics Sdn Bhd",
					"invoice_no":   "INV-SC-1002",
					"subtotal":     200.0,
					"tax":          16.0,
					"total":        220.0,
					"bank_account": "1234-5678-9012",
				},
				"confidences": map[string]float64{
					"vendor_name": 0.99, "invoice_no": 0.99, "subtotal": 0.99, "tax": 0.99, "total": 0.99, "bank_account": 0.99,
				},
			}
		}

		contentJSON, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": string(contentJSON)}},
			},
			"usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 50},
		})
	}))
	defer srv.Close()

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	eng := New(st, Options{
		DataDir:  tmp,
		APIBase:  srv.URL,
		APIKey:   "test-key",
		APIModel: "mock-vlm-1",
	})

	outPath := filepath.Join(tmp, "out.jsonl")
	cfg, err := pipeline.Parse([]byte(`
pipeline: sc_invoices
version: 1
extractor:
  provider: openai_compat
  use_vendor_memory: true
compliance:
  pii_fields: [bank_account]
schema:
  vendor_name: { type: string, required: true }
  invoice_no: { type: string, required: true }
  subtotal: { type: number, required: true }
  tax: { type: number, required: true }
  total: { type: number, required: true }
  bank_account: { type: string }
validators:
  - name: total_add_check
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.01
routing:
  min_confidence: 0.85
sink:
  type: jsonl
  path: ` + outPath + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	ctx := context.Background()
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	// Doc 1: Attempt 1 fails total_add_check -> Attempt 2 repairs and delivers -> auto-learns rule.
	d1, err := eng.Ingest(ctx, "sc_invoices", "doc1.txt", "text/plain", []byte("Invoice 1001"), nil)
	if err != nil {
		t.Fatalf("Ingest doc1: %v", err)
	}
	if d1.Document.Status != store.StatusDelivered {
		t.Fatalf("expected doc1 DELIVERED after self-correction, got %s", d1.Document.Status)
	}
	if atomic.LoadInt32(&seenSelfCorrectionFeedback) != 1 {
		t.Fatal("expected Attempt 2 to include SELF-CORRECTION FEEDBACK prompt")
	}

	cors, err := st.ListCorrectionsFiltered(ctx, "sc_invoices", "acme_logistics_sdn_bhd", 10)
	if err != nil {
		t.Fatalf("ListCorrectionsFiltered: %v", err)
	}
	if len(cors) != 1 {
		t.Fatalf("expected 1 auto-learned correction rule, got %d", len(cors))
	}
	if cors[0].Reviewer != AutoSelfCorrectionReviewer {
		t.Fatalf("expected reviewer %q, got %q", AutoSelfCorrectionReviewer, cors[0].Reviewer)
	}
	if gotBank, _ := cors[0].AfterData["bank_account"].(string); gotBank == "1234-5678-9012" {
		t.Fatalf("expected pii_fields bank_account to be masked in auto-learned rule, got %q", gotBank)
	}
	if len(cors[0].DiffFields) != 1 || cors[0].DiffFields[0] != "total" {
		t.Fatalf("expected diff_fields=[total], got %v", cors[0].DiffFields)
	}

	// Verify audit trail recorded self_correction_rule_learned.
	events, err := st.ListAuditEvents(ctx, "sc_invoices", d1.Document.ID, 50)
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	foundAudit := false
	for _, ev := range events {
		if ev.Action == "self_correction_rule_learned" {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected self_correction_rule_learned audit event, got %+v", events)
	}

	// Verify deduplication: calling maybeRecordSelfCorrectionMemory again for same vendor + field is a no-op.
	eng.maybeRecordSelfCorrectionMemory(ctx, cfg, d1.Document.ID, "acme_logistics_sdn_bhd",
		map[string]any{"total": 110.0},
		map[string]any{"total": 108.0},
		nil,
	)
	corsAfter, _ := st.ListCorrectionsFiltered(ctx, "sc_invoices", "acme_logistics_sdn_bhd", 10)
	if len(corsAfter) != 1 {
		t.Fatalf("expected deduplicated auto-learning rules count=1, got %d", len(corsAfter))
	}

	// Doc 2 for same vendor automatically picks up the auto-learned vendor memory rule without self-correction escalation.
	d2, err := eng.Ingest(ctx, "sc_invoices", "doc2.txt", "text/plain", []byte("Invoice 1002"), nil)
	if err != nil {
		t.Fatalf("Ingest doc2: %v", err)
	}
	if d2.Document.Status != store.StatusDelivered {
		t.Fatalf("expected doc2 DELIVERED via auto-learned vendor memory, got %s", d2.Document.Status)
	}
	if atomic.LoadInt32(&seenLearnedMemoryOnDoc2) != 1 {
		t.Fatal("expected doc2 vendor-memory pass to contain auto-learned vendor memory rule")
	}
	if atomic.LoadInt32(&calls) != 4 {
		t.Fatalf("expected 4 total VLM calls (2 for doc1, 2 for doc2 with memory pass), got %d", atomic.LoadInt32(&calls))
	}
}

func TestDisableAutoLearningEnvOptOut(t *testing.T) {
	t.Setenv("TAPIS_DISABLE_AUTO_LEARNING", "true")

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	eng := New(st, Options{DataDir: tmp})
	cfg, err := pipeline.Parse([]byte(`
pipeline: optout_inv
version: 1
extractor:
  provider: demo
  use_vendor_memory: true
schema:
  vendor_name: { type: string, required: true }
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ` + filepath.Join(tmp, "out.jsonl") + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	ctx := context.Background()
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	eng.maybeRecordSelfCorrectionMemory(ctx, cfg, "doc_1", "acme",
		map[string]any{"total": 100.0},
		map[string]any{"total": 108.0},
		nil,
	)
	cors, _ := st.ListCorrectionsFiltered(ctx, "optout_inv", "", 10)
	if len(cors) != 0 {
		t.Fatalf("expected 0 corrections when TAPIS_DISABLE_AUTO_LEARNING=true, got %d", len(cors))
	}
}

func TestCrossVendorInsightsAndOptimizeInstructions(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	eng := New(st, Options{DataDir: tmp})
	cfg, err := pipeline.Parse([]byte(`
pipeline: ap_invoices
version: 1
extractor:
  provider: demo
  instructions: "Extract invoice fields accurately."
schema:
  vendor_name: { type: string, required: true }
  tax_amount: { type: number, required: true }
  invoice_date: { type: date, required: true }
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ` + filepath.Join(tmp, "out.jsonl") + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	// Clean pipeline with no eval mismatches or corrections reports AlreadyOptimal=true.
	optClean, err := eng.OptimizeInstructions(ctx, "ap_invoices", OptimizeInstructionsRequest{Provider: "demo"})
	if err != nil {
		t.Fatalf("OptimizeInstructions (clean): %v", err)
	}
	if !optClean.AlreadyOptimal {
		t.Fatalf("expected AlreadyOptimal=true on clean pipeline, got %+v", optClean)
	}

	// Seed 3 distinct vendors with corrections on tax_amount (systemic) + 1 single-vendor correction on invoice_date.
	for idx, v := range []string{"vendor alpha", "vendor beta", "vendor gamma"} {
		docID := "doc_" + v
		if err := st.CreateDocument(ctx, store.DocumentRecord{
			ID:           docID,
			PipelineName: "ap_invoices",
			SHA256:       "sha_" + v,
			Filename:     v + ".pdf",
			ContentType:  "application/pdf",
			Status:       store.StatusDelivered,
			VendorKey:    v,
			FinalData:    map[string]any{"vendor_name": v, "tax_amount": 8.0, "total": 108.0},
		}); err != nil {
			t.Fatalf("CreateDocument %d: %v", idx, err)
		}
		if err := st.SaveCorrection(ctx, store.CorrectionRecord{
			ID:           "cor_" + v,
			PipelineName: "ap_invoices",
			VendorKey:    v,
			DocumentID:   docID,
			BeforeData:   map[string]any{"tax_amount": 0.0},
			AfterData:    map[string]any{"tax_amount": 8.0},
			DiffFields:   []string{"tax_amount"},
			Note:         "Tax was printed in footer summary, not line items",
			Reviewer:     "alice",
		}); err != nil {
			t.Fatalf("SaveCorrection %d: %v", idx, err)
		}
	}
	if err := st.SaveCorrection(ctx, store.CorrectionRecord{
		ID:           "cor_date_1",
		PipelineName: "ap_invoices",
		VendorKey:    "vendor alpha",
		DocumentID:   "doc_vendor alpha",
		BeforeData:   map[string]any{"invoice_date": "2026-01-02"},
		AfterData:    map[string]any{"invoice_date": "2026-02-01"},
		DiffFields:   []string{"invoice_date"},
		Note:         "DD/MM/YYYY format",
		Reviewer:     "alice",
	}); err != nil {
		t.Fatalf("SaveCorrection date: %v", err)
	}

	// Also seed a golden Eval run with a mismatch on total.
	if err := st.SaveEvalRun(ctx, store.EvalRunRecord{
		ID:            "eval_001",
		PipelineName:  "ap_invoices",
		Provider:      "demo",
		Model:         "demo-v1",
		SampleCount:   3,
		FieldAccuracy: 0.75,
		ValidatorPass: 1.0,
		Results: []map[string]any{
			{
				"document_id": "doc_vendor alpha",
				"filename":    "vendor alpha.pdf",
				"mismatches": []map[string]any{
					{"field": "total", "expected": 108.0, "got": 100.0},
				},
			},
		},
	}); err != nil {
		t.Fatalf("SaveEvalRun: %v", err)
	}

	// 1. Check cross-vendor insights ranking & systemic detection.
	insights, err := eng.GetPipelineFieldInsights(ctx, "ap_invoices")
	if err != nil {
		t.Fatalf("GetPipelineFieldInsights: %v", err)
	}
	if len(insights) < 2 {
		t.Fatalf("expected at least 2 field insights, got %+v", insights)
	}
	if insights[0].Field != "tax_amount" || !insights[0].Recurring || insights[0].DistinctVendors != 3 {
		t.Fatalf("expected tax_amount ranked #1 with Recurring=true & 3 vendors, got %+v", insights[0])
	}
	if insights[1].Field != "invoice_date" || insights[1].Recurring {
		t.Fatalf("expected invoice_date ranked #2 with Recurring=false, got %+v", insights[1])
	}

	// 2. Check OptimizeInstructions returns compiler-verified YAML without mutating live pipeline.
	opt, err := eng.OptimizeInstructions(ctx, "ap_invoices", OptimizeInstructionsRequest{Provider: "demo"})
	if err != nil {
		t.Fatalf("OptimizeInstructions: %v", err)
	}
	if opt.AlreadyOptimal {
		t.Fatalf("expected optimization proposal, got AlreadyOptimal=true")
	}
	if opt.EvalRunID != "eval_001" {
		t.Fatalf("expected EvalRunID=eval_001, got %q", opt.EvalRunID)
	}
	if !strings.Contains(opt.ProposedInstructions, "tax_amount") || !strings.Contains(opt.ProposedInstructions, "total") {
		t.Fatalf("expected proposed instructions to address tax_amount and total, got:\n%s", opt.ProposedInstructions)
	}
	parsed, err := pipeline.Parse([]byte(opt.ProposedYAML))
	if err != nil {
		t.Fatalf("ProposedYAML must compile cleanly via pipeline.Parse: %v\nYAML:\n%s", err, opt.ProposedYAML)
	}
	if strings.TrimSpace(parsed.Extractor.Instructions) != strings.TrimSpace(opt.ProposedInstructions) {
		t.Fatalf("parsed extractor.instructions mismatch:\ngot:  %q\nwant: %q", parsed.Extractor.Instructions, opt.ProposedInstructions)
	}

	// Verify active registered pipeline was NOT auto-mutated (human-in-the-loop safety).
	liveCfg, _ := eng.GetPipeline("ap_invoices")
	if liveCfg.Extractor.Instructions != "Extract invoice fields accurately." {
		t.Fatalf("OptimizeInstructions must never auto-save pipeline; live instructions mutated to %q", liveCfg.Extractor.Instructions)
	}
}
