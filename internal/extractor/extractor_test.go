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
