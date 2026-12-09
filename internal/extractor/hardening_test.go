package extractor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tapis-dev/tapis/internal/plugin"
)

func TestExtractSplitPageIndexNumericOrder(t *testing.T) {
	paths := []string{
		"/tmp/out/batch_10.pdf",
		"/tmp/out/batch_2.pdf",
		"/tmp/out/batch_1.pdf",
		"/tmp/out/batch_9.pdf",
		"/tmp/out/batch_11.pdf",
	}
	sort.Slice(paths, func(i, j int) bool {
		return extractSplitPageIndex(paths[i]) < extractSplitPageIndex(paths[j])
	})
	want := []string{
		"/tmp/out/batch_1.pdf",
		"/tmp/out/batch_2.pdf",
		"/tmp/out/batch_9.pdf",
		"/tmp/out/batch_10.pdf",
		"/tmp/out/batch_11.pdf",
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("mismatch at %d: got %v, want %v", i, paths, want)
		}
	}
}

func TestGeminiHeaderAuthRetryAndThinkingParts(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "" {
			t.Errorf("API key must NOT be sent in query string: %s", r.URL.RawQuery)
		}
		if r.Header.Get("x-goog-api-key") != "secret-gemini-key" {
			t.Errorf("expected x-goog-api-key header, got %q", r.Header.Get("x-goog-api-key"))
		}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limited"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fenced := "Here is the JSON:\n```json\n{\"data\":{\"vendor\":\"Acme\",\"total\":100},\"confidences\":{\"vendor\":1.5,\"total\":0.95},\"bounding_boxes\":{\"total\":{\"page\":1,\"x\":0.8,\"y\":0.8,\"width\":0.5,\"height\":0.5}}}\n```"
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content": map[string]any{
					"parts": []map[string]any{
						{"thought": true, "text": "Let me analyze this invoice carefully..."},
						{"text": fenced},
					},
				},
			}},
			"usageMetadata": map[string]any{
				"promptTokenCount":     100,
				"candidatesTokenCount": 50,
				"thoughtsTokenCount":   25,
			},
		})
	}))
	defer srv.Close()

	g := NewGemini(srv.URL, "secret-gemini-key", "gemini-3.8-flash")
	res, err := g.Extract(context.Background(), plugin.RawDocument{
		Filename:    "inv.txt",
		ContentType: "text/plain; charset=utf-8",
		Bytes:       []byte("Vendor: Acme Total: 100"),
	}, map[string]any{"vendor": map[string]any{"type": "string"}}, nil)
	if err != nil {
		t.Fatalf("Gemini Extract with 429 retry + thinking failed: %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts (1 retry), got %d", attempts.Load())
	}
	if res.Data["vendor"] != "Acme" {
		t.Fatalf("unexpected data: %+v", res.Data)
	}
	if res.Confidences["vendor"] != 1.0 {
		t.Fatalf("expected clamped confidence 1.0, got %v", res.Confidences["vendor"])
	}
	box := res.BoundingBoxes["total"]
	if box.X+box.Width > 1.0001 || box.Y+box.Height > 1.0001 {
		t.Fatalf("bbox must be clamped within [0,1] bounds: %+v", box)
	}
}

func TestLocalOllamaReportsZeroCost(t *testing.T) {
	if cost := estimateTokenCost("openai_compat", "http://127.0.0.1:11434/v1", "llama3.2-vision", 5000, 1000); cost != 0 {
		t.Fatalf("expected $0 cost for local loopback endpoint, got %v", cost)
	}
	if err := sanitizeSecretError(http.ErrHandlerTimeout, "abc"); err == nil {
		t.Fatal("expected non-nil error")
	}
	redacted := sanitizeSecretError(
		&http.ProtocolError{ErrorString: "dial failed key=supersecret123"},
		"supersecret123",
	)
	if strings.Contains(redacted.Error(), "supersecret123") {
		t.Fatalf("secret leaked in error: %s", redacted.Error())
	}
}

func TestOpenAICompatTemperatureHandlingForGPT6AndFutureReasoningModels(t *testing.T) {
	// 1. Known GPT-5+/6+/o3, Qwen3/Qwen4, Kimi K2/K3, and GLM-5 models omit temperature=0 proactively.
	for _, model := range []string{
		"gpt-6-luna",
		"openai/gpt-6.2-sol",
		"gpt-5-mini",
		"o3",
		"qwen3-vl:8b",
		"qwen3-vl:4b",
		"qwen/qwen3.8-27b",
		"qwen4-max",
		"kimi-k2.5",
		"kimi-k3",
		"kimi-k3.1-pro",
		"accounts/fireworks/models/kimi-k2p5",
		"moonshotai/Kimi-K3",
		"glm-5",
		"MiniMax-M3.1-Flash",
		"MiniMax-M4",
		"minimax/minimax-m4",
	} {
		if supportsZeroTemperature(model) {
			t.Fatalf("expected %q to omit explicit temperature=0", model)
		}
	}
	if !supportsZeroTemperature("gpt-4.1-mini") || !supportsZeroTemperature("qwen2.5vl:7b") || !supportsZeroTemperature("glm-4.6v-flash") {
		t.Fatal("expected standard non-thinking vision models to keep temperature=0")
	}

	// 2. Unknown future model that rejects temperature=0 with HTTP 400 auto-retries without temperature.
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if _, hasTemp := payload["temperature"]; hasTemp && n == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"invalid temperature: only 1 is allowed for this model"}}`))
			return
		}
		if _, hasTemp := payload["temperature"]; hasTemp {
			t.Errorf("retry request must omit temperature field, got %+v", payload)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"data\":{\"vendor\":\"Acme\"},\"confidences\":{\"vendor\":0.99}}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer srv.Close()

	ext := NewOpenAICompat(srv.URL, "test-key", "future-reasoner-x1")
	ext.Client = srv.Client()
	res, err := ext.Extract(context.Background(), plugin.RawDocument{
		Filename: "inv.txt", ContentType: "text/plain", Bytes: []byte("Vendor: Acme"),
	}, map[string]any{"vendor": map[string]any{"type": "string"}}, nil)
	if err != nil {
		t.Fatalf("expected auto-retry without temperature to succeed, got %v", err)
	}
	if calls.Load() != 2 || res.Data["vendor"] != "Acme" {
		t.Fatalf("expected 2 calls and vendor=Acme, got calls=%d data=%+v", calls.Load(), res.Data)
	}
}

func TestOpenAICompatResponseFormatAutoStripRecovery(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if _, hasRF := payload["response_format"]; hasRF && n == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format json_object is not supported for this vision model"}}`))
			return
		}
		if _, hasRF := payload["response_format"]; hasRF {
			t.Errorf("retry request must omit response_format field, got %+v", payload)
		}
		_, _ = w.Write([]byte("{\"choices\":[{\"message\":{\"content\":\"```json\\n{\\\"data\\\":{\\\"vendor\\\":\\\"Northwind\\\"},\\\"confidences\\\":{\\\"vendor\\\":0.97}}\\n```\"}}],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":8}}"))
	}))
	defer srv.Close()

	ext := NewOpenAICompat(srv.URL, "test-key", "custom-vlm-no-json-mode")
	ext.Client = srv.Client()
	res, err := ext.Extract(context.Background(), plugin.RawDocument{
		Filename: "inv.txt", ContentType: "text/plain", Bytes: []byte("Vendor: Northwind"),
	}, map[string]any{"vendor": map[string]any{"type": "string"}}, nil)
	if err != nil {
		t.Fatalf("expected auto-retry without response_format to succeed, got %v", err)
	}
	if calls.Load() != 2 || res.Data["vendor"] != "Northwind" {
		t.Fatalf("expected 2 calls and vendor=Northwind, got calls=%d data=%+v", calls.Load(), res.Data)
	}
}
