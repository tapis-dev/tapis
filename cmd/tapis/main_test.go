package main

import (
	"context"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFlagsHelpReturnsCleanly(t *testing.T) {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.SetOutput(os.NewFile(0, os.DevNull))
	fs.String("addr", ":8080", "listen addr")

	help, err := parseFlags(fs, []string{"--help"})
	if err != nil {
		t.Fatalf("expected nil error on --help, got %v", err)
	}
	if !help {
		t.Fatalf("expected help=true on --help")
	}
}

func TestSummarizeIngestResponseFormats(t *testing.T) {
	// 1. Flat DocumentDetail
	id, note := summarizeIngestResponse([]byte(`{"document":{"id":"doc_1","status":"NEEDS_REVIEW"},"deduplicated":true}`))
	if id != "doc_1" || !strings.Contains(note, "NEEDS_REVIEW") || !strings.Contains(note, "dedup") {
		t.Fatalf("unexpected flat summary: id=%q note=%q", id, note)
	}

	// 2. Nested RouteResult from /api/v1/route/ingest
	id, note = summarizeIngestResponse([]byte(`{
		"routed_pipeline": "my_sst_einvoice",
		"split_count": 3,
		"document": {
			"document": {"id": "doc_99", "status": "DELIVERED"},
			"deduplicated": false
		}
	}`))
	if id != "doc_99" {
		t.Fatalf("expected nested id doc_99, got %q", id)
	}
	if !strings.Contains(note, "pipeline=my_sst_einvoice") || !strings.Contains(note, "DELIVERED") || !strings.Contains(note, "3 split pages") {
		t.Fatalf("unexpected routed summary: %q", note)
	}
}

func TestUploadSingleFileEscapesPipelineAuthAndHandles207(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	var gotPath, gotUser, gotTok string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		gotUser = r.Header.Get("X-Tapis-User")
		gotTok = r.Header.Get("X-Tapis-Token")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`{"error":"page 2 failed"}`))
	}))
	defer srv.Close()

	_, err := uploadSingleFile(context.Background(), srv.Client(), srv.URL, "a/b pipe", tmpFile, "alice", "secret", false, false)
	if err == nil || !strings.Contains(err.Error(), "HTTP 207") {
		t.Fatalf("expected HTTP 207 error on partial split failure, got %v", err)
	}
	if gotPath != "/api/v1/pipelines/a%2Fb%20pipe/ingest" {
		t.Fatalf("expected escaped pipeline path, got %q", gotPath)
	}
	if gotUser != "alice" || gotTok != "secret" {
		t.Fatalf("expected multi-user headers, got user=%q token=%q", gotUser, gotTok)
	}
}

func TestRunContextExportImportCLI(t *testing.T) {
	tmp := t.TempDir()
	db1 := filepath.Join(tmp, "src.db")
	db2 := filepath.Join(tmp, "dst.db")
	outDir := filepath.Join(tmp, "bundle")
	pipePath := filepath.Join("..", "..", "examples", "pipelines", "supplier_invoices.yaml")

	if err := runContext([]string{"--help"}); err != nil {
		t.Fatalf("context --help failed: %v", err)
	}
	if err := runContext([]string{"export", "--db", db1, "--data-dir", tmp, "--pipeline-file", pipePath, "--out", outDir}); err != nil {
		t.Fatalf("context export failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "CONTEXT.md")); err != nil {
		t.Fatalf("expected CONTEXT.md in exported bundle: %v", err)
	}
	if err := runContext([]string{"import", "--db", db2, "--dir", outDir, "--dry-run"}); err != nil {
		t.Fatalf("context import --dry-run failed: %v", err)
	}
	if err := runContext([]string{"import", "--db", db2, "--dir", outDir}); err != nil {
		t.Fatalf("context import failed: %v", err)
	}
}
