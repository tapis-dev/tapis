package extractor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tapis-dev/tapis/internal/plugin"
)

func TestDemoExtractorLearnsFromVendorHint(t *testing.T) {
	ext := NewDemo()
	doc := plugin.RawDocument{
		ID:       "doc_1",
		Filename: "sample_messy_0891.svg",
		SHA256:   "aaaa1111",
	}

	res1, err := ext.Extract(context.Background(), doc, nil, nil)
	if err != nil {
		t.Fatalf("Extract 1: %v", err)
	}
	if res1.Data["tax"].(float64) != 0 {
		t.Fatalf("expected messy tax=0 before hint, got %v", res1.Data["tax"])
	}

	hints := []plugin.CorrectionHint{{
		VendorKey:  "abc_trading_sdn_bhd",
		Field:      "tax",
		AfterValue: 74.40,
	}}
	res2, err := ext.Extract(context.Background(), doc, nil, hints)
	if err != nil {
		t.Fatalf("Extract 2: %v", err)
	}
	if res2.Data["tax"].(float64) != 74.40 {
		t.Fatalf("expected flywheel to apply tax=74.40 after hint, got %v", res2.Data["tax"])
	}
}

func TestOpenAICompatExtractor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"data":{"vendor_name":"Acme","total":100},"confidences":{"vendor_name":0.99,"total":0.95}}`,
				},
			}},
			"usage": map[string]int{"prompt_tokens": 200, "completion_tokens": 50},
		})
	}))
	defer srv.Close()

	ext := NewOpenAICompat(srv.URL, "test-key", "gpt-4o-mini")
	res, err := ext.Extract(context.Background(), plugin.RawDocument{
		Filename:    "inv.txt",
		ContentType: "text/plain",
		Bytes:       []byte("Acme Invoice Total 100"),
	}, map[string]any{"vendor_name": map[string]any{"type": "string"}}, nil)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if res.Data["vendor_name"] != "Acme" || res.MinConfidence != 0.95 {
		t.Fatalf("unexpected extraction: %+v", res)
	}
}

func TestGeminiExtractorWithPDFAndBBoxArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content": map[string]any{
					"parts": []map[string]any{{
						"text": `{"data":{"vendor_name":"Mega Supply","total":500},"confidences":{"vendor_name":0.97,"total":0.96},"bounding_boxes":{"total":[800,600,870,920]}}`,
					}},
				},
			}},
			"usageMetadata": map[string]int{"promptTokenCount": 500, "candidatesTokenCount": 80},
		})
	}))
	defer srv.Close()

	g := NewGemini(srv.URL, "gm-key", "gemini-2.5-flash")
	res, err := g.Extract(context.Background(), plugin.RawDocument{
		Filename:    "invoice.pdf",
		ContentType: "application/pdf",
		Bytes:       []byte("%PDF-1.4 sample"),
	}, map[string]any{"total": map[string]any{"type": "number"}}, nil)
	if err != nil {
		t.Fatalf("Gemini Extract: %v", err)
	}
	box, ok := res.BoundingBoxes["total"]
	if !ok || box.X != 0.6 || box.Y != 0.8 {
		t.Fatalf("expected normalized gemini bbox (0.6,0.8), got %+v", res.BoundingBoxes)
	}
}

func TestAnthropicExtractorWithCodeFences(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ant-key" {
			t.Errorf("missing x-api-key header")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{{
				"type": "text",
				"text": "```json\n{\"data\":{\"vendor_name\":\"KL Hardware\",\"total\":212},\"confidences\":{\"vendor_name\":0.99,\"total\":0.94}}\n```",
			}},
			"usage": map[string]int{"input_tokens": 300, "output_tokens": 60},
		})
	}))
	defer srv.Close()

	a := NewAnthropic(srv.URL, "ant-key", "claude-sonnet-4-5")
	res, err := a.Extract(context.Background(), plugin.RawDocument{
		Filename:    "receipt.png",
		ContentType: "image/png",
		Bytes:       []byte{0x89, 0x50, 0x4E, 0x47},
	}, map[string]any{"total": map[string]any{"type": "number"}}, nil)
	if err != nil {
		t.Fatalf("Anthropic Extract: %v", err)
	}
	if res.Data["vendor_name"] != "KL Hardware" || res.MinConfidence != 0.94 {
		t.Fatalf("unexpected anthropic result: %+v", res)
	}
}
