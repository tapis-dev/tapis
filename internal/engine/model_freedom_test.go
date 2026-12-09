package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestUserExplicitModelNeverHijacked(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	if err := st.SaveSettings(ctx, store.RuntimeSettings{
		DefaultProvider: "gemini",
		APIModel:        "gemma-4-custom-finetune",
		GeminiKey:       "test-gem-key",
		ReasoningEffort: "low",
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	eng := New(st, Options{DataDir: tmp})
	cfg, err := pipeline.Parse([]byte(`
pipeline: model_freedom
version: 1
extractor:
  provider: auto
schema:
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ` + filepath.Join(tmp, "out.jsonl") + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}

	_, resolved := eng.SelectExtractor(ctx, cfg, "", "")
	if resolved != "gemma-4-custom-finetune" {
		t.Fatalf("expected explicit user model gemma-4-custom-finetune verbatim, got %q", resolved)
	}
}

func TestFallbackModelNoneDisablesSecondPass(t *testing.T) {
	var calls atomic.Int32
	mockVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		// Intentionally wrong math so Attempt 1 fails validation.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{
					"content": `{"data":{"subtotal":100,"tax":8,"total":999},"confidences":{"subtotal":0.99,"tax":0.99,"total":0.99}}`,
				}},
			},
			"usage": map[string]any{"prompt_tokens": 50, "completion_tokens": 20},
		})
	}))
	defer mockVLM.Close()

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	eng := New(st, Options{
		DataDir:       tmp,
		APIBase:       mockVLM.URL,
		APIKey:        "test-key",
		APIModel:      "my-budget-model",
		FallbackModel: "none",
	})
	cfg, err := pipeline.Parse([]byte(`
pipeline: single_pass_budget
version: 1
extractor:
  provider: openai_compat
schema:
  subtotal: { type: number, required: true }
  tax: { type: number, default: 0 }
  total: { type: number, required: true }
validators:
  - name: math_check
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.01
sink:
  type: jsonl
  path: ` + filepath.Join(tmp, "out.jsonl") + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	if err := eng.RegisterPipeline(context.Background(), cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	detail, err := eng.Ingest(context.Background(), "single_pass_budget", "inv.txt", "text/plain", []byte("Subtotal 100 Tax 8 Total 999"), nil)
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected strictly 1 VLM call when fallback_model=none, got %d", calls.Load())
	}
	if detail.Document.Status != store.StatusNeedsReview {
		t.Fatalf("expected NEEDS_REVIEW, got %s", detail.Document.Status)
	}
}

func TestFallbackModelAndEffortRoutingInMoat2(t *testing.T) {
	var seenModels []string
	var seenEfforts []string
	mockVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		m, _ := req["model"].(string)
		ef, _ := req["reasoning_effort"].(string)
		seenModels = append(seenModels, m)
		seenEfforts = append(seenEfforts, ef)

		w.Header().Set("Content-Type", "application/json")
		if len(seenModels) == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{
					"content": `{"data":{"subtotal":100,"tax":8,"total":199},"confidences":{"subtotal":0.99,"tax":0.99,"total":0.99}}`,
				}}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{
				"content": `{"data":{"subtotal":100,"tax":8,"total":108},"confidences":{"subtotal":0.99,"tax":0.99,"total":0.99}}`,
			}}},
		})
	}))
	defer mockVLM.Close()

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	eng := New(st, Options{
		DataDir:                 tmp,
		APIBase:                 mockVLM.URL,
		APIKey:                  "test-key",
		APIModel:                "fast-cheap-v1",
		FallbackModel:           "deep-thinker-v2",
		ReasoningEffort:         "low",
		FallbackReasoningEffort: "high",
	})
	cfg, err := pipeline.Parse([]byte(`
pipeline: effort_escalation
version: 1
extractor:
  provider: auto
schema:
  subtotal: { type: number, required: true }
  tax: { type: number, default: 0 }
  total: { type: number, required: true }
validators:
  - name: math_check
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.01
sink:
  type: jsonl
  path: ` + filepath.Join(tmp, "out.jsonl") + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	if err := eng.RegisterPipeline(context.Background(), cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	detail, err := eng.Ingest(context.Background(), "effort_escalation", "inv.txt", "text/plain", []byte("Subtotal 100 Tax 8 Total 108"), nil)
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if detail.Document.Status != store.StatusDelivered {
		t.Fatalf("expected DELIVERED after fallback repair, got %s", detail.Document.Status)
	}
	if len(seenModels) != 2 || seenModels[0] != "fast-cheap-v1" || seenModels[1] != "deep-thinker-v2" {
		t.Fatalf("unexpected model sequence: %v", seenModels)
	}
	if len(seenEfforts) != 2 || seenEfforts[0] != "low" || seenEfforts[1] != "high" {
		t.Fatalf("unexpected effort sequence: %v", seenEfforts)
	}
}
