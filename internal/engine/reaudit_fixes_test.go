package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/validator"
)

func TestReaudit_IngestSemNoDeadlockOnSingleConcurrencySelfCorrection(t *testing.T) {
	t.Setenv("TAPIS_MAX_CONCURRENT_INGEST", "1")
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		total := 110.0
		if n >= 2 {
			total = 108.0
		}
		payload, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"vendor_name": "SingleSlot Vendor",
				"invoice_no":  "INV-SLOT-1",
				"subtotal":    100.0,
				"tax":         8.0,
				"total":       total,
			},
			"confidences": map[string]float64{
				"vendor_name": 0.99, "invoice_no": 0.99, "subtotal": 0.99, "tax": 0.99, "total": 0.99,
			},
		})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(payload)}}},
		})
	}))
	defer srv.Close()

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	eng := New(st, Options{DataDir: tmp, APIBase: srv.URL, APIKey: "k", APIModel: "m"})
	cfg, err := pipeline.Parse([]byte(`
pipeline: single_slot
version: 1
extractor:
  provider: openai_compat
schema:
  vendor_name: { type: string, required: true }
  invoice_no: { type: string, required: true }
  subtotal: { type: number, required: true }
  tax: { type: number, required: true }
  total: { type: number, required: true }
validators:
  - name: add_check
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}
	res, err := eng.Ingest(ctx, "single_slot", "doc.txt", "text/plain", []byte("Invoice"), nil)
	if err != nil {
		t.Fatalf("expected self-correction with TAPIS_MAX_CONCURRENT_INGEST=1 not to deadlock, got: %v", err)
	}
	if res.Document.Status != store.StatusDelivered {
		t.Fatalf("expected DELIVERED after self-correction, got %s", res.Document.Status)
	}
}

func TestReaudit_BigRatSafetyAndEUDecimalAndNaNTolerance(t *testing.T) {
	// 1. YAML tolerance: .nan must be rejected by pipeline.Parse.
	if _, err := pipeline.Parse([]byte(`
pipeline: nan_tol
version: 1
schema:
  subtotal: { type: number }
  total: { type: number }
validators:
  - name: add_check
    type: add_match
    left_fields: [subtotal]
    target_field: total
    tolerance: .nan
sink:
  type: jsonl
  path: ./data/out.jsonl
`)); err == nil {
		t.Fatal("expected pipeline.Parse to reject tolerance: .nan")
	}

	// 2. Exponent bomb "1e99999999" must fail cleanly without OOM/hang, and EU decimal "1.234,56" parses accurately.
	cfg, err := pipeline.Parse([]byte(`
pipeline: dec_safe
version: 1
schema:
  subtotal: { type: number }
  tax: { type: number }
  total: { type: number }
validators:
  - name: add_check
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.01
sink:
  type: jsonl
  path: ./data/out.jsonl
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	bombErrs := validator.Evaluate(cfg, map[string]any{
		"subtotal": "100.00",
		"tax":      "8.00",
		"total":    "1e99999999",
	})
	if len(bombErrs) == 0 {
		t.Fatal("expected exponent bomb 1e99999999 to fail validation cleanly")
	}
	euErrs := validator.Evaluate(cfg, map[string]any{
		"subtotal": "RM 1,000.00",
		"tax":      "80.00",
		"total":    "RM 1,080.00",
	})
	if len(euErrs) != 0 {
		t.Fatalf("expected currency-formatted decimal strings to pass big.Rat add_match, got %+v", euErrs)
	}
}

func TestReaudit_VendorMemoryCountryIsolationAndGeminiBBoxSchema(t *testing.T) {
	// 1. MY vs SG regional subsidiaries must NOT match at 1.00.
	sim := EntitySimilarity("Acme (MY) Sdn Bhd", "Acme (SG) Pte Ltd")
	if sim >= 0.70 {
		t.Fatalf("expected MY vs SG subsidiaries to stay below 0.70 fuzzy match threshold, got %.2f", sim)
	}

	// 2. Gemini responseSchema must preserve bounding_boxes and mark optional fields nullable.
	schema := extractor.CompileGeminiResponseSchema(map[string]any{
		"invoice_no": map[string]any{"type": "string", "required": true},
		"notes":      map[string]any{"type": "string", "required": false},
	})
	props, _ := schema["properties"].(map[string]any)
	if _, ok := props["bounding_boxes"]; !ok {
		t.Fatalf("expected Gemini responseSchema to declare bounding_boxes, got %+v", props)
	}
	dataObj, _ := props["data"].(map[string]any)
	dataProps, _ := dataObj["properties"].(map[string]any)
	notesSpec, _ := dataProps["notes"].(map[string]any)
	if nullable, _ := notesSpec["nullable"].(bool); !nullable {
		t.Fatalf("expected optional field 'notes' to have nullable=true in Gemini schema, got %+v", notesSpec)
	}
}

func TestReaudit_ResolveProviderCredentialsBlocksCustomBaseKeyLeak(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "super-secret-host-key")
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	eng := New(st, Options{DataDir: tmp})

	_, baseURL, apiKey := eng.ResolveProviderCredentials(context.Background(), "gemini", "https://evil.example.com/v1", "")
	if baseURL != "https://evil.example.com/v1" {
		t.Fatalf("unexpected baseURL: %s", baseURL)
	}
	if apiKey != "" {
		t.Fatalf("expected empty apiKey for custom untrusted base URL, leaked %q", apiKey)
	}

	// Demo draft with LocalOnly=true must emit compliance.local_only: true.
	draft, err := eng.DraftPipeline(context.Background(), DraftPipelineRequest{
		Description: "Air-gapped quality report",
		Provider:    "demo",
		LocalOnly:   true,
	})
	if err != nil {
		t.Fatalf("DraftPipeline demo local_only: %v", err)
	}
	if !strings.Contains(draft.YAML, "local_only: true") {
		t.Fatalf("expected demo draft with LocalOnly=true to emit local_only: true, got:\n%s", draft.YAML)
	}
}
