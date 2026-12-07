package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestAPIWorkflow(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfg, err := pipeline.LoadFile("../../examples/pipelines/supplier_invoices.yaml")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	cfg.Sink.Path = filepath.Join(tmp, "delivered.jsonl")

	eng := engine.New(st, engine.Options{DataDir: tmp})
	if err := eng.RegisterPipeline(context.Background(), cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	srv := NewServer(st, eng, "test")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Health check
	resp, err := http.Get(ts.URL + "/api/v1/health")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("health failed: err=%v resp=%v", err, resp)
	}
	resp.Body.Close()

	// 2. Load sample messy invoice
	resp, err = http.Post(ts.URL+"/api/v1/pipelines/supplier_invoices/sample", "application/json", nil)
	if err != nil || resp.StatusCode != 201 {
		t.Fatalf("sample failed: err=%v status=%d", err, resp.StatusCode)
	}
	var detail engine.DocumentDetail
	_ = json.NewDecoder(resp.Body).Decode(&detail)
	resp.Body.Close()
	if detail.Document.Status != store.StatusNeedsReview {
		t.Fatalf("expected NEEDS_REVIEW, got %s", detail.Document.Status)
	}

	// 3. Approve with uncorrected data -> must return 422
	badBody, _ := json.Marshal(map[string]any{"data": detail.Extraction.Data})
	resp, err = http.Post(ts.URL+"/api/v1/documents/"+detail.Document.ID+"/approve", "application/json", bytes.NewReader(badBody))
	if err != nil || resp.StatusCode != 422 {
		t.Fatalf("expected 422 on uncorrected approve, got err=%v status=%d", err, resp.StatusCode)
	}
	resp.Body.Close()

	// 4. Approve with fixed tax -> 200 DELIVERED
	detail.Extraction.Data["tax"] = 74.40
	goodBody, _ := json.Marshal(map[string]any{"data": detail.Extraction.Data, "note": "Verified SST 6%"})
	resp, err = http.Post(ts.URL+"/api/v1/documents/"+detail.Document.ID+"/approve", "application/json", bytes.NewReader(goodBody))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 on fixed approve, got err=%v status=%d", err, resp.StatusCode)
	}
	resp.Body.Close()
}
