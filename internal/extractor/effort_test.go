package extractor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/tapis-dev/tapis/internal/plugin"
)

func TestNormalizeReasoningEffortAndFallbackOff(t *testing.T) {
	cases := map[string]string{
		"":        "",
		"auto":    "",
		"AUTO":    "",
		"off":     "none",
		"none":    "none",
		"minimal": "minimal",
		"low":     "low",
		"MEDIUM":  "medium",
		"high":    "high",
		"xhigh":   "xhigh",
	}
	for in, want := range cases {
		got, err := NormalizeReasoningEffort(in)
		if err != nil {
			t.Fatalf("NormalizeReasoningEffort(%q) unexpected err: %v", in, err)
		}
		if got != want {
			t.Fatalf("NormalizeReasoningEffort(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := NormalizeReasoningEffort("ultra"); err == nil {
		t.Fatal("expected error for invalid reasoning_effort")
	}
	for _, off := range []string{"none", "NONE", "off", "false", "disabled"} {
		if !IsFallbackDisabled(off) {
			t.Fatalf("expected IsFallbackDisabled(%q) = true", off)
		}
	}
	if IsFallbackDisabled("") || IsFallbackDisabled("gemini-3.8-flash") {
		t.Fatal("unexpected IsFallbackDisabled = true")
	}
}

func TestOpenAICompatReasoningEffortAndAutoRecovery(t *testing.T) {
	var calls atomic.Int32
	var firstHadEffort, secondHadEffort bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, hasEffort := body["reasoning_effort"]
		if n == 1 {
			firstHadEffort = hasEffort
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unsupported parameter: 'reasoning_effort' is not supported with this model."}}`))
			return
		}
		secondHadEffort = hasEffort
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"data\":{\"total\":42},\"confidences\":{\"total\":0.99}}"}}],"usage":{"prompt_tokens":10,"completion_tokens":10}}`))
	}))
	defer srv.Close()

	ext := NewOpenAICompat(srv.URL, "sk-test", "custom-legacy-model").WithReasoningEffort("low")
	ext.Client = srv.Client()

	res, err := ext.Extract(context.Background(), plugin.RawDocument{
		Filename:    "doc.txt",
		ContentType: "text/plain",
		Bytes:       []byte("Total: 42"),
	}, map[string]any{"total": map[string]any{"type": "number"}}, nil)
	if err != nil {
		t.Fatalf("Extract failed after auto-recovery: %v", err)
	}
	if calls.Load() != 2 || !firstHadEffort || secondHadEffort {
		t.Fatalf("expected 2 calls with reasoning_effort stripped on retry (calls=%d first=%v second=%v)", calls.Load(), firstHadEffort, secondHadEffort)
	}
	if res.Model != "custom-legacy-model" {
		t.Fatalf("expected verbatim custom model, got %q", res.Model)
	}
}

func TestGeminiThinkingConfigAndAutoRecovery(t *testing.T) {
	var calls atomic.Int32
	var seenLevel string
	var secondHasThinking bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		genCfg, _ := body["generationConfig"].(map[string]any)
		tc, hasTC := genCfg["thinkingConfig"].(map[string]any)
		if n == 1 {
			if hasTC {
				seenLevel, _ = tc["thinkingLevel"].(string)
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":400,"message":"Invalid JSON payload: Unknown name thinkingConfig"}}`))
			return
		}
		secondHasThinking = hasTC
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"{\"data\":{\"total\":10},\"confidences\":{\"total\":0.95}}"}]}}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":10}}`))
	}))
	defer srv.Close()

	ext := NewGemini(srv.URL, "gem-key", "gemma-4-27b-it").WithReasoningEffort("medium")
	ext.Client = srv.Client()

	res, err := ext.Extract(context.Background(), plugin.RawDocument{
		Filename:    "doc.txt",
		ContentType: "text/plain",
		Bytes:       []byte("Total: 10"),
	}, map[string]any{"total": map[string]any{"type": "number"}}, nil)
	if err != nil {
		t.Fatalf("Gemini Extract failed: %v", err)
	}
	if calls.Load() != 2 || seenLevel != "medium" || secondHasThinking {
		t.Fatalf("unexpected gemini thinking recovery: calls=%d seenLevel=%q secondHasThinking=%v", calls.Load(), seenLevel, secondHasThinking)
	}
	if res.Model != "gemma-4-27b-it" {
		t.Fatalf("expected verbatim model gemma-4-27b-it, got %q", res.Model)
	}
}

func TestAnthropicAdaptiveEffortForClaude5AndLegacyBudgetForClaude4(t *testing.T) {
	// 1. Claude 5.5 must use output_config.effort + thinking.type=adaptive (never budget_tokens or temperature=0).
	var seenEffort, seenThinkingType string
	var hasBudget, hasTemp bool

	srv5 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, hasTemp = body["temperature"]
		if th, ok := body["thinking"].(map[string]any); ok {
			seenThinkingType, _ = th["type"].(string)
			_, hasBudget = th["budget_tokens"]
		}
		if oc, ok := body["output_config"].(map[string]any); ok {
			seenEffort, _ = oc["effort"].(string)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"{\"data\":{\"total\":99},\"confidences\":{\"total\":0.98}}"}],"usage":{"input_tokens":10,"output_tokens":10}}`))
	}))
	defer srv5.Close()

	ext5 := NewAnthropic(srv5.URL, "ant-key", "claude-sonnet-5-5").WithReasoningEffort("high")
	ext5.Client = srv5.Client()
	if _, err := ext5.Extract(context.Background(), plugin.RawDocument{
		Filename:    "doc.txt",
		ContentType: "text/plain",
		Bytes:       []byte("Total: 99"),
	}, map[string]any{"total": map[string]any{"type": "number"}}, nil); err != nil {
		t.Fatalf("Anthropic Claude 5.5 Extract failed: %v", err)
	}
	if seenThinkingType != "adaptive" || seenEffort != "high" || hasBudget || hasTemp {
		t.Fatalf("Claude 5.5 expected adaptive + effort=high without budget/temperature, got type=%q effort=%q hasBudget=%v hasTemp=%v",
			seenThinkingType, seenEffort, hasBudget, hasTemp)
	}

	// 2. Legacy Claude 4.5 still uses thinking.type=enabled + budget_tokens.
	var legacyBudget float64
	var legacyHasTemp bool
	srv4 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, legacyHasTemp = body["temperature"]
		if th, ok := body["thinking"].(map[string]any); ok {
			legacyBudget, _ = th["budget_tokens"].(float64)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"{\"data\":{\"total\":50},\"confidences\":{\"total\":0.98}}"}],"usage":{"input_tokens":10,"output_tokens":10}}`))
	}))
	defer srv4.Close()

	ext4 := NewAnthropic(srv4.URL, "ant-key", "claude-sonnet-4-5").WithReasoningEffort("high")
	ext4.Client = srv4.Client()
	if _, err := ext4.Extract(context.Background(), plugin.RawDocument{
		Filename:    "doc.txt",
		ContentType: "text/plain",
		Bytes:       []byte("Total: 50"),
	}, map[string]any{"total": map[string]any{"type": "number"}}, nil); err != nil {
		t.Fatalf("Anthropic Claude 4.5 Extract failed: %v", err)
	}
	if legacyBudget != 8192 || legacyHasTemp {
		t.Fatalf("Claude 4.5 expected budget_tokens=8192 and omitted temperature, got budget=%v hasTemp=%v", legacyBudget, legacyHasTemp)
	}
}
