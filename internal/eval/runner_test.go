package eval

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestRunGoldenEval(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg, err := pipeline.LoadFile("../../examples/pipelines/supplier_invoices.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Sink.Path = filepath.Join(tmp, "out.jsonl")

	eng := engine.New(st, engine.Options{DataDir: tmp})
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	d1, err := eng.LoadSampleInvoice(ctx, cfg.Pipeline)
	if err != nil {
		t.Fatal(err)
	}
	edited := map[string]any{}
	for k, v := range d1.Extraction.Data {
		edited[k] = v
	}
	edited["tax"] = 74.40
	if _, err := eng.ApproveHuman(ctx, d1.Document.ID, edited, "verified SST 6%", "alice", false); err != nil {
		t.Fatal(err)
	}

	run, err := RunGolden(ctx, st, cfg, extractor.NewDemo(), "tapis-demo-v1", 20)
	if err != nil {
		t.Fatalf("RunGolden: %v", err)
	}
	if run.SampleCount != 1 || run.FieldAccuracy < 0.99 || run.ValidatorPass != 1.0 {
		t.Fatalf("expected 100%% golden eval pass after vendor correction, got %+v", run)
	}
}
