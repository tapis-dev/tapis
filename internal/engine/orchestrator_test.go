package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestFullEndToEndFlywheel(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	st, err := store.Open(filepath.Join(tmpDir, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfg, err := pipeline.LoadFile("../../examples/pipelines/supplier_invoices.yaml")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	cfg.Sink.Path = filepath.Join(tmpDir, "delivered.jsonl")

	eng := New(st, Options{DataDir: tmpDir})
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	// 1. Ingest first messy sample invoice -> MUST stop in NEEDS_REVIEW due to tax mismatch.
	d1, err := eng.LoadSampleInvoice(ctx, cfg.Pipeline)
	if err != nil {
		t.Fatalf("LoadSampleInvoice 1: %v", err)
	}
	if d1.Document.Status != store.StatusNeedsReview {
		t.Fatalf("expected NEEDS_REVIEW, got %s", d1.Document.Status)
	}
	if len(d1.Extraction.ValidationErrors) == 0 {
		t.Fatal("expected deterministic validation error on first messy sample")
	}

	// 2. Human fixes tax to 74.40 -> saves Vendor Correction Flywheel + delivers idempotently.
	edited := map[string]any{}
	for k, v := range d1.Extraction.Data {
		edited[k] = v
	}
	edited["tax"] = 74.40

	approved, err := eng.ApproveHuman(ctx, d1.Document.ID, edited, "SST 6% is stamped near bottom right", "tester", false)
	if err != nil {
		t.Fatalf("ApproveHuman: %v", err)
	}
	if approved.Document.Status != store.StatusDelivered {
		t.Fatalf("expected DELIVERED, got %s", approved.Document.Status)
	}

	// 3. Second invoice from the same vendor -> flywheel injects learned hint -> auto-approved & DELIVERED!
	d2, err := eng.LoadSampleInvoice(ctx, cfg.Pipeline)
	if err != nil {
		t.Fatalf("LoadSampleInvoice 2: %v", err)
	}
	if d2.Document.Status != store.StatusDelivered {
		t.Fatalf("expected 2nd invoice to auto-deliver via flywheel, got %s (errs=%+v)", d2.Document.Status, d2.Extraction.ValidationErrors)
	}

	m, err := st.GetMetrics(ctx, cfg.Pipeline)
	if err != nil {
		t.Fatalf("GetMetrics: %v", err)
	}
	if m.TotalDocuments != 2 || m.Delivered != 2 || m.TotalCorrections != 1 || m.STPRate != 0.5 {
		t.Fatalf("unexpected metrics: %+v", m)
	}
}

func TestApproveHumanOptionsSaveMemoryAndConflictGuard(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	st, err := store.Open(filepath.Join(tmpDir, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfg, err := pipeline.LoadFile("../../examples/pipelines/supplier_invoices.yaml")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	cfg.Sink.Path = filepath.Join(tmpDir, "delivered.jsonl")

	eng := New(st, Options{DataDir: tmpDir})
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	d1, err := eng.LoadSampleInvoice(ctx, cfg.Pipeline)
	if err != nil {
		t.Fatalf("LoadSampleInvoice: %v", err)
	}
	edited := map[string]any{}
	for k, v := range d1.Extraction.Data {
		edited[k] = v
	}
	edited["tax"] = 74.40

	// 1. Approve with SaveMemory=false -> delivers cleanly without adding a vendor learning rule.
	approved, err := eng.ApproveHumanWithOptions(ctx, d1.Document.ID, ApproveOptions{
		Data:       edited,
		Note:       "One-off manual fix",
		Reviewer:   "tester",
		SaveMemory: false,
	})
	if err != nil {
		t.Fatalf("ApproveHumanWithOptions(SaveMemory=false): %v", err)
	}
	if approved.Document.Status != store.StatusDelivered {
		t.Fatalf("expected DELIVERED, got %s", approved.Document.Status)
	}
	if len(approved.LearnedFields) != 0 {
		t.Fatalf("expected no learned fields when SaveMemory=false, got %v", approved.LearnedFields)
	}
	m, _ := st.GetMetrics(ctx, cfg.Pipeline)
	if m.TotalCorrections != 0 {
		t.Fatalf("expected 0 corrections when SaveMemory=false, got %d", m.TotalCorrections)
	}

	// 2. Re-approving an already DELIVERED document must be blocked with ErrAlreadyDelivered.
	_, err = eng.ApproveHumanWithOptions(ctx, d1.Document.ID, ApproveOptions{
		Data:       edited,
		Reviewer:   "tester",
		SaveMemory: true,
	})
	if err == nil || err != ErrAlreadyDelivered {
		t.Fatalf("expected ErrAlreadyDelivered, got %v", err)
	}
}

func TestRoutingOnDuplicateSkip(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	st, err := store.Open(filepath.Join(tmpDir, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfg, err := pipeline.LoadFile("../../examples/pipelines/supplier_invoices.yaml")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	cfg.Sink.Path = filepath.Join(tmpDir, "delivered.jsonl")
	cfg.Routing.OnDuplicate = "skip"

	eng := New(st, Options{DataDir: tmpDir})
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	// 1. Ingest and approve first sample so its idempotency_key is recorded as DELIVERED.
	d1, err := eng.LoadSampleInvoice(ctx, cfg.Pipeline)
	if err != nil {
		t.Fatalf("LoadSampleInvoice: %v", err)
	}
	edited := map[string]any{}
	for k, v := range d1.Extraction.Data {
		edited[k] = v
	}
	edited["tax"] = 74.40
	approved, err := eng.ApproveHuman(ctx, d1.Document.ID, edited, "fix tax", "tester", false)
	if err != nil || approved.Document.Status != store.StatusDelivered {
		t.Fatalf("approve first doc failed: status=%v err=%v", approved, err)
	}

	// 2. Re-submit a different file whose demo extraction produces the same invoice_no/vendor_name idempotency key.
	// Note: LoadSampleInvoice increments invoice number on subsequent calls, so we ingest with the exact same sample #1 bytes (with trailing comment to avoid identical SHA) OR simulate same invoice via IngestBytes.
	sampleBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><!-- duplicate-skip-check --></svg>`)
	d2, err := eng.Ingest(ctx, cfg.Pipeline, "sample_messy_0891_dup.svg", "image/svg+xml", sampleBytes, nil)
	if err != nil {
		t.Fatalf("IngestBytes duplicate: %v", err)
	}
	if d2.Document.Status != store.StatusRejected {
		t.Fatalf("expected duplicate document with on_duplicate=skip to be REJECTED, got %s (reason=%s)", d2.Document.Status, d2.Document.RejectReason)
	}
	if !strings.Contains(strings.ToLower(d2.Document.RejectReason), "skipped duplicate") {
		t.Fatalf("expected skipped duplicate audit message, got %q", d2.Document.RejectReason)
	}
}
