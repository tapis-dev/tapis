package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func build2PageRotatedInvoicePDF() []byte {
	return []byte(`%PDF-1.4
1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj
2 0 obj << /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >> endobj
3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 5 0 R >> endobj
4 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Rotate 90 /Contents 6 0 R >> endobj
5 0 obj << /Length 44 >> stream
BT (TAX INVOICE INV-1001 ACME CORP) Tj ET
endstream endobj
6 0 obj << /Length 46 >> stream
BT (TAX INVOICE INV-1002 ROTATED 90) Tj ET
endstream endobj
xref
0 7
0000000000 65535 f 
0000000009 00000 n 
0000000058 00000 n 
0000000123 00000 n 
0000000209 00000 n 
0000000306 00000 n 
0000000400 00000 n 
trailer << /Size 7 /Root 1 0 R >>
startxref
496
%%EOF
`)
}

func TestMessyMultiPageRotatedPDFAndLocalOllamaComplianceEndToEnd(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "tapis.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Simulated loopback Ollama/vLLM OpenAI-compatible vision endpoint
	var callNum atomic.Int32
	mockOllama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := callNum.Add(1)
		invNo := "INV-1001"
		if n > 1 {
			invNo = "INV-1002"
		}
		payload := map[string]any{
			"data": map[string]any{
				"vendor_name":  "  Acme Industrial Sdn Bhd  ",
				"invoice_no":   invNo,
				"invoice_date": "07 Dis 2026",
				"currency":     "RM",
				"subtotal":     "RM 1,000.00",
				"tax":          "RM 80.00",
				"total":        "RM 1,080.00",
				"line_items": []map[string]any{
					{"description": "Bearing Kit", "qty": 2, "unit_price": 500, "amount": 1000},
				},
			},
			"confidences": map[string]float64{
				"vendor_name":  0.98,
				"invoice_no":   0.99,
				"invoice_date": 0.97,
				"currency":     0.99,
				"subtotal":     0.98,
				"tax":          0.97,
				"total":        0.99,
			},
		}
		content, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": string(content)}},
			},
			"usage": map[string]any{"prompt_tokens": 500, "completion_tokens": 200},
		})
	}))
	defer mockOllama.Close()

	csvOut := filepath.Join(tmpDir, "flat_invoices.csv")
	yamlSpec := `
pipeline: local_invoices
version: 1
description: "Air-gapped local Ollama invoice processor"
source:
  type: upload
  split_pdf_pages: true
extractor:
  provider: openai_compat
  model: qwen2.5vl:7b
compliance:
  local_only: true
schema:
  vendor_name:  { type: string, required: true, normalize: [trim] }
  invoice_no:   { type: string, required: true, normalize: [trim, uppercase] }
  invoice_date: { type: date,   required: true, normalize: [date_dmy_to_iso] }
  currency:     { type: string, required: true, normalize: [currency_code] }
  subtotal:     { type: number, required: true, normalize: [number_clean, round2] }
  tax:          { type: number, required: true, normalize: [number_clean, round2] }
  total:        { type: number, required: true, normalize: [number_clean, round2] }
  line_items:
    type: array
    items:
      description: { type: string }
      qty:         { type: number }
      unit_price:  { type: number }
      amount:      { type: number }
validators:
  - name: cel_math
    type: expr
    field: total
    expr: 'abs((get_num(doc, "subtotal") + get_num(doc, "tax")) - get_num(doc, "total")) <= 0.01'
    message: "Subtotal + tax must equal total"
routing:
  min_confidence: 0.90
  match_keywords: ["TAX INVOICE", "ACME"]
sink:
  type: csv_flat
  path: "` + filepath.ToSlash(csvOut) + `"
  child_array_field: line_items
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
`
	cfg, err := pipeline.Parse([]byte(yamlSpec))
	if err != nil {
		t.Fatalf("parse pipeline: %v", err)
	}

	eng := New(st, Options{
		DataDir:  tmpDir,
		APIBase:  mockOllama.URL,
		APIKey:   "ollama",
		APIModel: "qwen2.5vl:7b",
	})
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("register pipeline: %v", err)
	}

	res, err := eng.RouteAndIngest(ctx, "copier_batch.pdf", "application/pdf", build2PageRotatedInvoicePDF(), map[string]string{"origin": "test"}, true)
	if err != nil {
		t.Fatalf("RouteAndIngest failed: %v", err)
	}
	if res.RoutedPipeline != "local_invoices" {
		t.Fatalf("expected routed pipeline local_invoices, got %q", res.RoutedPipeline)
	}
	if res.SplitCount != 2 || len(res.Documents) != 2 {
		t.Fatalf("expected 2 split documents, got split_count=%d len=%d", res.SplitCount, len(res.Documents))
	}
	for i, d := range res.Documents {
		if d.Document.Status != "DELIVERED" {
			t.Fatalf("page %d expected DELIVERED, got %s (extraction=%+v)", i+1, d.Document.Status, d.Extraction)
		}
		if d.Document.FinalData["invoice_date"] != "2026-12-07" {
			t.Fatalf("page %d expected normalized Malay date 2026-12-07, got %v", i+1, d.Document.FinalData["invoice_date"])
		}
		if d.Document.FinalData["currency"] != "MYR" {
			t.Fatalf("page %d expected normalized currency MYR, got %v", i+1, d.Document.FinalData["currency"])
		}
		if d.Extraction.TokenCostUSD != 0 {
			t.Fatalf("page %d expected $0 cost for loopback Ollama, got %v", i+1, d.Extraction.TokenCostUSD)
		}
	}

	csvRaw, err := os.ReadFile(csvOut)
	if err != nil {
		t.Fatalf("read csv_flat output: %v", err)
	}
	csvStr := string(csvRaw)
	if !strings.Contains(csvStr, "INV-1001") || !strings.Contains(csvStr, "INV-1002") || !strings.Contains(csvStr, "Bearing Kit") {
		t.Fatalf("unexpected csv_flat output:\n%s", csvStr)
	}
}

func TestMessyQRReceiptDecodesAndPassesCELRuleEndToEnd(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "tapis.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Generate a real QR PNG containing a verification URL
	qrURL := "https://myinvois.hasil.gov.my/57S4N23B9K10X/share/998877"
	img, err := qrcode.NewQRCodeWriter().Encode(qrURL, gozxing.BarcodeFormat_QR_CODE, 256, 256, nil)
	if err != nil {
		t.Fatalf("encode qr: %v", err)
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	mockVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload := map[string]any{
			"data": map[string]any{
				"merchant": "Kopi Craft",
				"receipt":  "RCP-77",
				"total":    18.50,
			},
			"confidences": map[string]float64{"merchant": 0.99, "receipt": 0.99, "total": 0.99},
		}
		content, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(content)}}},
		})
	}))
	defer mockVLM.Close()

	jsonlOut := filepath.Join(tmpDir, "qr_receipts.jsonl")
	yamlSpec := `
pipeline: qr_receipts
version: 1
source: { type: upload }
extractor: { provider: openai_compat, model: qwen2.5vl:7b }
compliance: { local_only: true }
schema:
  merchant: { type: string, required: true }
  receipt:  { type: string, required: true }
  total:    { type: number, required: true }
validators:
  - name: qr_domain_guard
    type: expr
    field: receipt
    expr: 'qr_contains(doc, "myinvois.hasil.gov.my")'
    message: "Missing verified QR domain"
routing:
  min_confidence: 0.90
sink:
  type: jsonl
  path: "` + filepath.ToSlash(jsonlOut) + `"
  idempotency_key: "{{merchant}}:{{receipt}}"
`
	cfg, err := pipeline.Parse([]byte(yamlSpec))
	if err != nil {
		t.Fatalf("parse pipeline: %v", err)
	}
	eng := New(st, Options{DataDir: tmpDir, APIBase: mockVLM.URL, APIKey: "ollama", APIModel: "qwen2.5vl:7b"})
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("register pipeline: %v", err)
	}

	detail, err := eng.Ingest(ctx, "qr_receipts", "qr_receipt.png", "image/png", pngBuf.Bytes(), map[string]string{"origin": "test"})
	if err != nil {
		t.Fatalf("IngestFile failed: %v", err)
	}
	if detail.Document.Status != "DELIVERED" {
		t.Fatalf("expected DELIVERED when QR matches CEL rule, got %s (extraction=%+v)", detail.Document.Status, detail.Extraction)
	}
}
