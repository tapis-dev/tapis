package engine

import (
	"context"
	"path/filepath"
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
