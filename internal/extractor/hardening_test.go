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

	g := NewGemini(srv.URL, "secret-gemini-key", "gemini-2.5-flash")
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
