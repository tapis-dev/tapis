package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func setupTestMCP(t *testing.T, opts Options) (*Server, *store.Store, *engine.Engine, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tapis.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	eng := engine.New(st, engine.Options{DataDir: dir})
	yamlSpec := `
pipeline: mcp_invoices
version: 1
description: "MCP test invoice workflow"
source: { type: upload }
extractor: { provider: demo, model: tapis-demo-v1 }
compliance:
  pii_fields: [tax_id]
schema:
  vendor_name:  { type: string, required: true }
  tax_id:       { type: string }
  invoice_no:   { type: string, required: true }
  invoice_date: { type: date, required: true }
  currency:     { type: string, default: "MYR" }
  subtotal:     { type: number, required: true }
  tax:          { type: number, default: 0 }
  total:        { type: number, required: true }
validators:
  - name: grand_total_math
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.01
    message: "Subtotal + tax must equal total"
routing:
  min_confidence: 0.90
  require_review_if:
    - field: total
      op: gte
      value: 10000
      message: "High value >= 10000 requires human manager sign-off"
sink:
  type: jsonl
  path: "` + filepath.ToSlash(filepath.Join(dir, "out.jsonl")) + `"
  headers:
    Authorization: "Bearer super-secret-sink-token"
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
`
	cfg, err := pipeline.Parse([]byte(yamlSpec))
	if err != nil {
		t.Fatalf("parse pipeline: %v", err)
	}
	if err := eng.RegisterPipeline(context.Background(), cfg); err != nil {
		t.Fatalf("register pipeline: %v", err)
	}
	return NewServer(st, eng, opts), st, eng, dir
}

func runRPC(t *testing.T, srv *Server, lines ...string) []rpcResponse {
	t.Helper()
	in := strings.NewReader(strings.Join(lines, "\n") + "\n")
	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), in, &out); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}
	rawLines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if strings.TrimSpace(out.String()) == "" {
		return nil
	}
	res := make([]rpcResponse, 0, len(rawLines))
	for _, l := range rawLines {
		var r rpcResponse
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("invalid json-rpc output line %q: %v", l, err)
		}
		res = append(res, r)
	}
	return res
}

func TestMCPLifecycleRedactionAndGuardrails(t *testing.T) {
	srv, _, _, dir := setupTestMCP(t, Options{Version: "test-1.0"})

	// 1. initialize + notification (no response) + ping + tools/list + list_pipelines + list_templates
	resps := runRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_pipelines","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_templates","arguments":{"category":"eu"}}}`,
	)
	if len(resps) != 5 {
		t.Fatalf("expected 5 responses (notification must be silent), got %d", len(resps))
	}
	// Check secret redaction in list_pipelines
	rawPipes, _ := json.Marshal(resps[3].Result)
	if strings.Contains(string(rawPipes), "super-secret-sink-token") {
		t.Fatalf("list_pipelines leaked sink Authorization header: %s", string(rawPipes))
	}
	// Check eu template filter
	rawTmpls, _ := json.Marshal(resps[4].Result)
	if !strings.Contains(string(rawTmpls), "eu/eu-vat-invoice") {
		t.Fatalf("expected eu/eu-vat-invoice in filtered list_templates, got %s", string(rawTmpls))
	}

	// 2. Symlink rejection on ingest_file
	realFile := filepath.Join(dir, "sample.svg")
	if err := os.WriteFile(realFile, []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	linkFile := filepath.Join(dir, "link.svg")
	if err := os.Symlink(realFile, linkFile); err != nil {
		t.Fatal(err)
	}
	symReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 10, "method": "tools/call",
		"params": map[string]any{"name": "ingest_file", "arguments": map[string]any{"file_path": linkFile, "pipeline": "mcp_invoices"}},
	})
	symResps := runRPC(t, srv, string(symReq))
	symText, _ := json.Marshal(symResps[0].Result)
	if !strings.Contains(string(symText), `"isError":true`) || !strings.Contains(string(symText), "regular file") {
		t.Fatalf("expected symlink ingest to fail, got %s", string(symText))
	}

	// 3. Regular file ingest -> policy approval guardrail -> clean approval -> PII-masked export
	ingReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 11, "method": "tools/call",
		"params": map[string]any{"name": "ingest_file", "arguments": map[string]any{"file_path": realFile, "pipeline": "mcp_invoices"}},
	})
	ingResps := runRPC(t, srv, string(ingReq))
	var ingCall toolCallResult
	b, _ := json.Marshal(ingResps[0].Result)
	_ = json.Unmarshal(b, &ingCall)
	if ingCall.IsError {
		t.Fatalf("ingest_file failed: %s", ingCall.Content[0].Text)
	}
	var detail struct {
		Document struct {
			ID string `json:"id"`
		} `json:"document"`
	}
	_ = json.Unmarshal([]byte(ingCall.Content[0].Text), &detail)
	docID := detail.Document.ID
	if docID == "" {
		t.Fatalf("expected document id from ingest_file, got %s", ingCall.Content[0].Text)
	}

	// Attempt approving high-value >= 10000 payload -> must be blocked by policy guardrail
	highValReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 12, "method": "tools/call",
		"params": map[string]any{
			"name": "approve_document",
			"arguments": map[string]any{
				"document_id": docID,
				"data": map[string]any{
					"vendor_name": "Acme", "tax_id": "C1234567890", "invoice_no": "INV-BIG",
					"invoice_date": "2026-12-07", "currency": "MYR",
					"subtotal": 12000, "tax": 960, "total": 12960,
				},
			},
		},
	})
	highResps := runRPC(t, srv, string(highValReq))
	highRaw, _ := json.Marshal(highResps[0].Result)
	if !strings.Contains(string(highRaw), `"isError":true`) || !strings.Contains(string(highRaw), "policy approval guardrail") {
		t.Fatalf("expected policy guardrail rejection, got %s", string(highRaw))
	}

	// Clean approval below policy threshold succeeds & masks PII on export
	cleanReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 13, "method": "tools/call",
		"params": map[string]any{
			"name": "approve_document",
			"arguments": map[string]any{
				"document_id": docID,
				"data": map[string]any{
					"vendor_name": "Acme", "tax_id": "C1234567890", "invoice_no": "INV-CLEAN",
					"invoice_date": "2026-12-07", "currency": "MYR",
					"subtotal": 100, "tax": 8, "total": 108,
				},
			},
		},
	})
	expReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 14, "method": "tools/call",
		"params": map[string]any{"name": "export_pipeline", "arguments": map[string]any{"pipeline": "mcp_invoices", "format": "csv_flat"}},
	})
	cleanResps := runRPC(t, srv, string(cleanReq), string(expReq))
	cleanRaw, _ := json.Marshal(cleanResps[0].Result)
	if strings.Contains(string(cleanRaw), `"isError":true`) || !strings.Contains(string(cleanRaw), "DELIVERED") {
		t.Fatalf("expected clean approval DELIVERED, got %s", string(cleanRaw))
	}
	expRaw, _ := json.Marshal(cleanResps[1].Result)
	if !strings.Contains(string(expRaw), "INV-CLEAN") {
		t.Fatalf("expected INV-CLEAN in exported CSV, got %s", string(expRaw))
	}
	if strings.Contains(string(expRaw), "C1234567890") {
		t.Fatalf("expected tax_id PII to be masked in export_pipeline, got %s", string(expRaw))
	}
}

func TestMCPReadOnlyModeBlocksMutations(t *testing.T) {
	srv, _, _, _ := setupTestMCP(t, Options{Version: "test-ro", ReadOnly: true})
	resps := runRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ingest_file","arguments":{"file_path":"/tmp/x.pdf"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"approve_document","arguments":{"document_id":"doc_1","data":{}}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"reject_document","arguments":{"document_id":"doc_1","reason":"spam"}}}`,
	)
	listRaw, _ := json.Marshal(resps[0].Result)
	for _, forbidden := range []string{"ingest_file", "approve_document", "reject_document"} {
		if strings.Contains(string(listRaw), forbidden) {
			t.Fatalf("read-only tools/list must not advertise %s", forbidden)
		}
	}
	for i := 1; i <= 3; i++ {
		raw, _ := json.Marshal(resps[i].Result)
		if !strings.Contains(string(raw), `"isError":true`) || !strings.Contains(string(raw), "--read-only") {
			t.Fatalf("call %d expected --read-only error, got %s", i, string(raw))
		}
	}
}
