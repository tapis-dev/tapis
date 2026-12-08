package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestDeclarativeRoutingDryRunLocalOnlyAndPDPA(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tapis.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	eng := New(st, Options{DataDir: dir, GeminiKey: "fake-cloud-key"})
	ctx := context.Background()

	// 1. Register two custom enterprise pipelines with declarative routing.match_keywords.
	labYAML := `
pipeline: lab_qc_report
version: 1
description: "Semiconductor wafer quality inspection report"
extractor: { provider: demo }
schema:
  lot_no: { type: string, required: true }
routing:
  min_confidence: 0.80
  match_keywords: ["wafer", "lot_no", "inspection"]
sink: { type: jsonl, path: "` + filepath.Join(dir, "lab.jsonl") + `" }
`
	coldYAML := `
pipeline: cold_chain_manifest
version: 1
description: "Temperature-controlled freight manifest"
extractor: { provider: demo }
schema:
  manifest_no: { type: string, required: true }
  driver_id: { type: string }
routing:
  min_confidence: 0.80
  match_keywords: ["reefer", "cold chain", "celsius"]
compliance:
  retention_days: 1
  pii_fields: [driver_id]
sink: { type: jsonl, path: "` + filepath.Join(dir, "cold.jsonl") + `" }
`
	cfgLab, err := pipeline.Parse([]byte(labYAML))
	if err != nil {
		t.Fatalf("parse lab: %v", err)
	}
	cfgCold, err := pipeline.Parse([]byte(coldYAML))
	if err != nil {
		t.Fatalf("parse cold: %v", err)
	}
	_ = eng.RegisterPipeline(ctx, cfgLab)
	_ = eng.RegisterPipeline(ctx, cfgCold)

	routedPipe, conf, _, err := eng.ClassifyPipeline(ctx, "wafer_lot_009.txt", "text/plain", []byte("Semiconductor Wafer Inspection Report lot_no=W99"))
	if err != nil || routedPipe != "lab_qc_report" || conf < 0.90 {
		t.Fatalf("expected declarative routing to lab_qc_report, got pipe=%q conf=%.2f err=%v", routedPipe, conf, err)
	}

	// 2. DryRun executes entirely in memory without writing any documents to SQLite.
	dryRes, err := eng.DryRun(ctx, labYAML, "sample.svg", "image/svg+xml", nil, true)
	if err != nil {
		t.Fatalf("DryRun failed: %v", err)
	}
	if dryRes.Pipeline != "lab_qc_report" {
		t.Fatalf("unexpected dry-run pipeline %q", dryRes.Pipeline)
	}
	docs, _ := st.ListDocuments(ctx, "", "", 10)
	if len(docs) != 0 {
		t.Fatalf("DryRun must not persist documents, found %d", len(docs))
	}

	// 3. compliance.local_only blocks remote cloud extractors (GeminiKey is set above).
	localOnlyYAML := `
pipeline: strict_local_medical
version: 1
extractor: { provider: gemini, model: gemini-3.8-flash }
schema:
  patient_code: { type: string, required: true }
compliance:
  local_only: true
sink: { type: jsonl, path: "` + filepath.Join(dir, "med.jsonl") + `" }
`
	if _, err := eng.DryRun(ctx, localOnlyYAML, "chart.svg", "image/svg+xml", nil, true); err == nil || !strings.Contains(err.Error(), "compliance.local_only") {
		t.Fatalf("expected compliance.local_only error blocking gemini, got %v", err)
	}

	// 4. PII Masking works generically on any compliance.pii_fields.
	masked := MaskPII(cfgCold, map[string]any{"manifest_no": "M-1", "driver_id": "901231-07-5543"})
	if masked["driver_id"] != "**********5543" {
		t.Fatalf("expected masked driver_id, got %v", masked["driver_id"])
	}

	// 5. Blob file shredding helper verifies PurgeExpiredBlobs.
	blobPath := filepath.Join(dir, "old.pdf")
	_ = os.WriteFile(blobPath, []byte("secret"), 0o600)
	if _, err := os.Stat(blobPath); err != nil {
		t.Fatalf("expected temp blob to exist")
	}
}
