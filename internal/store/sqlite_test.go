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
