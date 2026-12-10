package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/validator"
)

func TestIndexedLookupExceeds500DocumentsAndUsageLedger(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.UpsertPipeline(ctx, store.PipelineRecord{Name: "purchase_orders", Version: 1, ConfigYAML: "pipeline: purchase_orders\n", Enabled: true}); err != nil {
		t.Fatalf("UpsertPipeline: %v", err)
	}

	// Insert 520 approved POs (exceeding the legacy 500-row scan limit).
	for i := 1; i <= 520; i++ {
		poNo := fmt.Sprintf("PO-2026-%04d", i)
		if err := st.CreateDocument(ctx, store.DocumentRecord{
			ID:           fmt.Sprintf("doc_po_%04d", i),
			PipelineName: "purchase_orders",
			SHA256:       fmt.Sprintf("sha_%04d", i),
			Filename:     poNo + ".pdf",
			ContentType:  "application/pdf",
			Status:       store.StatusDelivered,
			FinalData: map[string]any{
				"po_number": poNo,
				"total":     float64(i * 10),
			},
		}); err != nil {
			t.Fatalf("CreateDocument %d: %v", i, err)
		}
	}

	// Verify the oldest PO (#1) is still found via O(log N) document_lookup_index.
	row, found, err := st.LookupApprovedField(ctx, "purchase_orders", "po_number", "po-2026-0001")
	if err != nil || !found {
		t.Fatalf("expected PO-2026-0001 to be found beyond 500 docs: found=%v err=%v", found, err)
	}
	if row["total"] != float64(10) {
		t.Fatalf("unexpected lookup row: %+v", row)
	}

	// Verify usage_ledger feeds MonthlySpendUSD accurately.
	if err := st.RecordUsage(ctx, store.UsageRecord{
		Source:       "draft",
		PipelineName: "purchase_orders",
		Model:        "muse-ember-1.1",
		TokenCostUSD: 0.0425,
	}); err != nil {
		t.Fatalf("RecordUsage: %v", err)
	}
	spent, err := st.MonthlySpendUSD(ctx)
	if err != nil {
		t.Fatalf("MonthlySpendUSD: %v", err)
	}
	if spent < 0.0424 || spent > 0.0426 {
		t.Fatalf("expected MonthlySpendUSD=0.0425, got %v", spent)
	}
}

func TestAsyncIngestAndCrashRecoveryAndOutbox(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	eng := New(st, Options{DataDir: tmp})
	outPath := filepath.Join(tmp, "out.jsonl")
	cfg, err := pipeline.Parse([]byte(`
pipeline: async_inv
version: 1
extractor:
  provider: demo
schema:
  vendor_name: { type: string, required: true }
  invoice_no: { type: string, required: true }
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ` + outPath + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	// 1. Async ingest returns immediately and completes in background.
	res, err := eng.IngestAsync(ctx, "async_inv", "inv.txt", "text/plain", []byte("Vendor: Acme\nInvoice: INV-99\nTotal: 100.00"), nil)
	if err != nil {
		t.Fatalf("IngestAsync: %v", err)
	}
	if res.Document == nil || res.Document.ID == "" {
		t.Fatal("expected async document record immediately")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := st.GetDocument(ctx, res.Document.ID)
		if cur != nil && cur.Status != store.StatusExtracting {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	cur, _ := st.GetDocument(ctx, res.Document.ID)
	if cur == nil || cur.Status == store.StatusExtracting {
		t.Fatalf("expected async document to finish extraction, got status=%v", cur)
	}

	// 2. Crash recovery transitions stranded EXTRACTING and DELIVERING rows safely.
	_ = st.CreateDocument(ctx, store.DocumentRecord{
		ID: "doc_stuck_ext", PipelineName: "async_inv", SHA256: "s1", Filename: "a.pdf", Status: store.StatusExtracting,
	})
	_ = st.CreateDocument(ctx, store.DocumentRecord{
		ID: "doc_stuck_del", PipelineName: "async_inv", SHA256: "s2", Filename: "b.pdf", Status: store.StatusDelivering,
		IdempotencyKey: "acme:inv-2",
		FinalData:      map[string]any{"vendor_name": "Acme", "invoice_no": "INV-2", "total": 50.0},
	})
	recExt, recDel, err := eng.RecoverInterrupted(ctx)
	if err != nil || recExt != 1 || recDel != 1 {
		t.Fatalf("RecoverInterrupted = (%d, %d, %v), want (1, 1, nil)", recExt, recDel, err)
	}
	d1, _ := st.GetDocument(ctx, "doc_stuck_ext")
	if d1.Status != store.StatusNeedsReview {
		t.Fatalf("expected stranded extracting doc -> NEEDS_REVIEW, got %s", d1.Status)
	}

	// 3. Persistent delivery outbox retries the recovered DELIVERY_FAILED doc to DELIVERED.
	retried, succeeded := eng.ProcessDeliveryOutboxOnce(ctx, time.Now().UTC(), true)
	if retried != 1 || succeeded != 1 {
		t.Fatalf("ProcessDeliveryOutboxOnce = (%d, %d), want (1, 1)", retried, succeeded)
	}
	d2, _ := st.GetDocument(ctx, "doc_stuck_del")
	if d2.Status != store.StatusDelivered {
		t.Fatalf("expected outbox-retried doc -> DELIVERED, got %s", d2.Status)
	}
}

func TestFuzzyEntityFingerprintVendorMemory(t *testing.T) {
	if sim := EntitySimilarity("ACME INDUSTRIAL SDN BHD", "ACME INDUSTRIAL SDN. BHD."); sim < 0.99 {
		t.Fatalf("expected punctuation/suffix variations to match 1.0, got %.2f", sim)
	}
	if sim := EntitySimilarity("ACME INDUSTRIAL SDN BHD", "ACME (M) INDUSTRIAL SDN. BHD."); sim < 0.70 {
		t.Fatalf("expected minor letterhead variation to exceed 0.70 threshold, got %.2f", sim)
	}
	if sim := EntitySimilarity("ACME INDUSTRIAL SDN BHD", "BETA LOGISTICS PTE LTD"); sim > 0.1 {
		t.Fatalf("expected unrelated vendors to have near-zero similarity, got %.2f", sim)
	}

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.UpsertPipeline(ctx, store.PipelineRecord{Name: "invoices", Version: 1, ConfigYAML: "pipeline: invoices\n", Enabled: true}); err != nil {
		t.Fatalf("UpsertPipeline: %v", err)
	}

	if err := st.SaveCorrection(ctx, store.CorrectionRecord{
		ID:           "cor_1",
		PipelineName: "invoices",
		VendorKey:    "acme_industrial_sdn_bhd",
		DocumentID:   "doc_1",
		BeforeData:   map[string]any{"tax": 0},
		AfterData:    map[string]any{"tax": 64},
		DiffFields:   []string{"tax"},
		Note:         "Always read SST from footer line",
		Reviewer:     "alice",
	}); err != nil {
		t.Fatalf("SaveCorrection: %v", err)
	}

	eng := New(st, Options{DataDir: tmp})
	hints, matched := eng.lookupVendorHintsFuzzy(ctx, "invoices", "acme_m_industrial_sdn_bhd", 3)
	if len(hints) != 1 || matched != "acme_industrial_sdn_bhd" {
		t.Fatalf("expected fuzzy match to acme_industrial_sdn_bhd, got matched=%q hints=%d", matched, len(hints))
	}
	noHints, _ := eng.lookupVendorHintsFuzzy(ctx, "invoices", "gamma_trading_pte_ltd", 3)
	if len(noHints) != 0 {
		t.Fatalf("expected zero hints for unrelated vendor, got %d", len(noHints))
	}
}

func TestExactBigRatFinancialPrecisionAndGeminiResponseSchema(t *testing.T) {
	cfg, err := pipeline.Parse([]byte(`
pipeline: big_idr_precision
version: 1
extractor:
  provider: demo
schema:
  currency: { type: string, enum: ["IDR", "MYR"] }
  a: { type: number, required: true }
  b: { type: number, required: true }
  total: { type: number, required: true }
validators:
  - name: exact_decimal
    type: add_match
    left_fields: [a, b]
    target_field: total
    tolerance: 0.000001
sink:
  type: jsonl
  path: ./data/out.jsonl
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	// Classic float64 drift: 0.1 + 0.2 = 0.30000000000000004; big.Rat computes exact 0.3.
	errs := validator.Evaluate(cfg, map[string]any{
		"currency": "MYR",
		"a":        "0.1",
		"b":        "0.2",
		"total":    "0.3",
	})
	if len(errs) != 0 {
		t.Fatalf("expected exact 0.1+0.2==0.3 to pass with big.Rat, got: %+v", errs)
	}
	// 18-digit integer precision test where float64 loses the last digit!
	errsBig := validator.Evaluate(cfg, map[string]any{
		"currency": "IDR",
		"a":        "999999999999999900",
		"b":        "1",
		"total":    "999999999999999902",
	})
	if len(errsBig) == 0 {
		t.Fatal("expected exact big.Rat to catch 1-unit mismatch on 18-digit integer (where float64 rounds silently)")
	}

	compiled := extractor.CompileGeminiResponseSchema(cfg.SchemaAsMap())
	if compiled == nil {
		t.Fatal("expected non-nil Gemini responseSchema")
	}
	props := compiled["properties"].(map[string]any)
	dataProps := props["data"].(map[string]any)["properties"].(map[string]any)
	currSpec := dataProps["currency"].(map[string]any)
	if currSpec["type"] != "STRING" {
		t.Fatalf("expected STRING type for currency, got %+v", currSpec)
	}
}
