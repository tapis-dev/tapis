package store

import (
	"context"
	"testing"
)

func TestSQLiteLifecycle(t *testing.T) {
	ctx := context.Background()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	if err := st.UpsertPipeline(ctx, PipelineRecord{
		Name:       "supplier_invoices",
		Version:    1,
		ConfigYAML: "pipeline: supplier_invoices",
		Enabled:    true,
	}); err != nil {
		t.Fatalf("UpsertPipeline: %v", err)
	}

	if err := st.CreateDocument(ctx, DocumentRecord{
		ID:           "doc_1",
		PipelineName: "supplier_invoices",
		SHA256:       "abc123",
		Filename:     "inv.pdf",
		ContentType:  "application/pdf",
		BlobPath:     "/tmp/inv.pdf",
		Status:       StatusNeedsReview,
		VendorKey:    "acme_corp",
	}); err != nil {
		t.Fatalf("CreateDocument: %v", err)
	}

	if err := st.SaveCorrection(ctx, CorrectionRecord{
		ID:           "cor_1",
		PipelineName: "supplier_invoices",
		VendorKey:    "acme_corp",
		DocumentID:   "doc_1",
		BeforeData:   map[string]any{"tax": 0.0},
		AfterData:    map[string]any{"tax": 10.0},
		DiffFields:   []string{"tax"},
		Note:         "Tax is printed below subtotal",
		Reviewer:     "alice",
	}); err != nil {
		t.Fatalf("SaveCorrection: %v", err)
	}

	hints, err := st.ListVendorHints(ctx, "supplier_invoices", "acme_corp", 5)
	if err != nil {
		t.Fatalf("ListVendorHints: %v", err)
	}
	if len(hints) != 1 || hints[0].Field != "tax" {
		t.Fatalf("unexpected hints: %+v", hints)
	}

	m, err := st.GetMetrics(ctx, "supplier_invoices")
	if err != nil {
		t.Fatalf("GetMetrics: %v", err)
	}
	if m.TotalDocuments != 1 || m.NeedsReview != 1 || m.TotalCorrections != 1 {
		t.Fatalf("unexpected metrics: %+v", m)
	}
}

func TestVendorHintsIsolationAndMultiFieldExpansion(t *testing.T) {
	ctx := context.Background()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	_ = st.UpsertPipeline(ctx, PipelineRecord{Name: "supplier_invoices", Version: 1, ConfigYAML: "pipeline: supplier_invoices", Enabled: true})
	_ = st.CreateDocument(ctx, DocumentRecord{
		ID: "doc_multi", PipelineName: "supplier_invoices", SHA256: "hash_multi",
		Filename: "inv.pdf", ContentType: "application/pdf", BlobPath: "/tmp/inv.pdf",
		Status: StatusNeedsReview, VendorKey: "vendor_alpha",
	})
	if err := st.SaveCorrection(ctx, CorrectionRecord{
		ID: "cor_multi", PipelineName: "supplier_invoices", VendorKey: "vendor_alpha", DocumentID: "doc_multi",
		BeforeData: map[string]any{"tax": 0.0, "invoice_date": "2026-01-01"},
		AfterData:  map[string]any{"tax": 80.0, "invoice_date": "2026-02-01"},
		DiffFields: []string{"tax", "invoice_date"},
		Note:       "Multi-field edit", Reviewer: "alice",
	}); err != nil {
		t.Fatalf("SaveCorrection: %v", err)
	}

	// Empty vendor key must never return other vendors' hints.
	emptyHints, err := st.ListVendorHints(ctx, "supplier_invoices", "", 5)
	if err != nil {
		t.Fatalf("ListVendorHints empty: %v", err)
	}
	if len(emptyHints) != 0 {
		t.Fatalf("expected 0 hints for empty vendor_key, got %d", len(emptyHints))
	}

	// Unrelated vendor must never inherit vendor_alpha hints.
	otherHints, err := st.ListVendorHints(ctx, "supplier_invoices", "vendor_beta", 5)
	if err != nil {
		t.Fatalf("ListVendorHints other: %v", err)
	}
	if len(otherHints) != 0 {
		t.Fatalf("expected 0 hints for unrelated vendor, got %d", len(otherHints))
	}

	// Matching vendor must receive ALL edited fields, not only DiffFields[0].
	alphaHints, err := st.ListVendorHints(ctx, "supplier_invoices", "vendor_alpha", 5)
	if err != nil {
		t.Fatalf("ListVendorHints alpha: %v", err)
	}
	if len(alphaHints) != 2 || alphaHints[0].Field != "tax" || alphaHints[1].Field != "invoice_date" {
		t.Fatalf("expected both tax and invoice_date hints, got %+v", alphaHints)
	}
}
