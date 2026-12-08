package ctxbundle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestExportImportRoundTripAndSecurityRedaction(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	st1, err := store.Open(filepath.Join(srcDir, "src.db"))
	if err != nil {
		t.Fatalf("open source store: %v", err)
	}
	defer st1.Close()

	eng1 := engine.New(st1, engine.Options{DataDir: srcDir})
	yamlSpec := `
pipeline: ctx_invoices
version: 1
description: "Context bundle test invoice workflow"
source: { type: upload }
extractor:
  provider: demo
  model: tapis-demo-v1
  use_vendor_memory: true
  instructions: "Always extract MYR SST amounts accurately."
compliance:
  pii_fields: [tax_id]
schema:
  vendor_name:  { type: string, required: true }
  tax_id:       { type: string }
  invoice_no:   { type: string, required: true }
  invoice_date: { type: date, required: true }
  total:        { type: number, required: true }
validators:
  - name: positive_total
    type: gt
    field: total
    value: 0
routing:
  min_confidence: 0.90
sink:
  type: webhook
  url: "https://erp.example.com/hook"
  headers:
    Authorization: "Bearer super-secret-webhook-key"
    X-Env-Ref: "${KEEP_ME_REF}"
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
`
	cfg, err := pipeline.Parse([]byte(yamlSpec))
	if err != nil {
		t.Fatalf("parse pipeline: %v", err)
	}
	if err := eng1.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("register pipeline: %v", err)
	}

	// Seed a vendor learning rule containing a PII field (tax_id)
	if err := st1.SaveCorrection(ctx, store.CorrectionRecord{
		ID:           "cor_portable_1",
		PipelineName: "ctx_invoices",
		VendorKey:    "acme_trading",
		DocumentID:   "doc_old_deleted",
		BeforeData:   map[string]any{"tax_id": "C9988776655", "total": 100.0},
		AfterData:    map[string]any{"tax_id": "C9988776655", "total": 108.0},
		DiffFields:   []string{"total"},
		Note:         "Acme prints 8% SST on page footer",
		Reviewer:     "alice",
	}); err != nil {
		t.Fatalf("save correction: %v", err)
	}

	// Seed a delivered document for --include-records verification
	if err := st1.CreateDocument(ctx, store.DocumentRecord{
		ID:             "doc_deliv_1",
		PipelineName:   "ctx_invoices",
		SHA256:         "abc123",
		Filename:       "acme.pdf",
		ContentType:    "application/pdf",
		Status:         store.StatusDelivered,
		VendorKey:      "acme_trading",
		IdempotencyKey: "Acme:INV-001",
		FinalData:      map[string]any{"vendor_name": "Acme", "tax_id": "C9988776655", "invoice_no": "INV-001", "total": 108.0},
	}); err != nil {
		t.Fatalf("create doc: %v", err)
	}

	bundleDir := filepath.Join(t.TempDir(), "my-context")
	expRes, err := Export(ctx, st1, eng1, ExportOptions{
		OutDir:         bundleDir,
		Version:        "test-1.0",
		IncludeRecords: true,
	})
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	if len(expRes.Pipelines) != 1 || expRes.VendorRuleCount != 1 || expRes.RecordCount != 1 {
		t.Fatalf("unexpected export summary: %+v", expRes)
	}

	// Verify inline secret was redacted while ${ENV} reference was preserved
	exportedYAML, err := os.ReadFile(filepath.Join(bundleDir, "pipelines", "ctx_invoices.yaml"))
	if err != nil {
		t.Fatalf("read exported yaml: %v", err)
	}
	if strings.Contains(string(exportedYAML), "super-secret-webhook-key") {
		t.Fatalf("exported YAML leaked literal Authorization header:\n%s", string(exportedYAML))
	}
	if !strings.Contains(string(exportedYAML), "${KEEP_ME_REF}") {
		t.Fatalf("exported YAML dropped env reference header:\n%s", string(exportedYAML))
	}

	// Verify PII masking in vendor_rules JSON/MD and records JSONL
	for _, rel := range []string{
		filepath.Join("vendor_rules", "ctx_invoices.json"),
		filepath.Join("vendor_rules", "ctx_invoices.md"),
		filepath.Join("records", "ctx_invoices.jsonl"),
	} {
		raw, err := os.ReadFile(filepath.Join(bundleDir, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if strings.Contains(string(raw), "C9988776655") {
			t.Fatalf("exported %s leaked PII tax_id:\n%s", rel, string(raw))
		}
	}

	// Verify CONTEXT.md exists and mentions pipeline + instructions
	ctxMD, err := os.ReadFile(filepath.Join(bundleDir, "CONTEXT.md"))
	if err != nil {
		t.Fatalf("read CONTEXT.md: %v", err)
	}
	if !strings.Contains(string(ctxMD), "ctx_invoices") || !strings.Contains(string(ctxMD), "MYR SST") {
		t.Fatalf("CONTEXT.md missing expected details:\n%s", string(ctxMD))
	}

	// Import into a brand-new empty SQLite database (no documents table rows exist!)
	dstDir := t.TempDir()
	st2, err := store.Open(filepath.Join(dstDir, "fresh.db"))
	if err != nil {
		t.Fatalf("open fresh store: %v", err)
	}
	defer st2.Close()

	// Dry-run must not mutate DB
	dryRes, err := Import(ctx, st2, ImportOptions{Dir: bundleDir, DryRun: true})
	if err != nil {
		t.Fatalf("Import dry-run failed: %v", err)
	}
	if len(dryRes.Pipelines) != 1 || dryRes.VendorRuleCount != 1 {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}
	if existing, _ := st2.ListPipelines(ctx); len(existing) != 0 {
		t.Fatalf("dry-run mutated fresh DB: %d pipelines", len(existing))
	}

	// Real import into fresh DB
	impRes, err := Import(ctx, st2, ImportOptions{Dir: bundleDir})
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	if len(impRes.Pipelines) != 1 || impRes.VendorRuleCount != 1 {
		t.Fatalf("unexpected import result: %+v", impRes)
	}

	// Verify imported vendor rule is immediately live for ListVendorHints
	hints, err := st2.ListVendorHints(ctx, "ctx_invoices", "acme_trading", 5)
	if err != nil {
		t.Fatalf("ListVendorHints failed: %v", err)
	}
	if len(hints) != 1 || hints[0].Field != "total" || !strings.Contains(hints[0].Note, "8% SST") {
		t.Fatalf("expected portable vendor hint after import, got %+v", hints)
	}

	// Re-importing the exact same bundle must be 100% idempotent
	if _, err := Import(ctx, st2, ImportOptions{Dir: bundleDir}); err != nil {
		t.Fatalf("second idempotent Import failed: %v", err)
	}
	allRules, err := st2.ListCorrectionsFiltered(ctx, "ctx_invoices", "", 0)
	if err != nil || len(allRules) != 1 {
		t.Fatalf("expected 1 deduplicated rule after re-import, got %d (err=%v)", len(allRules), err)
	}
}

func TestImportRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	pipesDir := filepath.Join(dir, "pipelines")
	if err := os.MkdirAll(pipesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	if err := os.WriteFile(outside, []byte("pipeline: evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(pipesDir, "evil.yaml")); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := Import(context.Background(), st, ImportOptions{Dir: dir}); err == nil || !strings.Contains(err.Error(), "symlinks") {
		t.Fatalf("expected symlink rejection error, got %v", err)
	}
}
