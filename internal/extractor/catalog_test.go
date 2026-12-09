package extractor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogCompletenessAndPricingLookup(t *testing.T) {
	cat := Catalog()
	if len(cat) < 28 {
		t.Fatalf("expected comprehensive OSS provider catalog (>=28), got %d", len(cat))
	}

	seen := map[string]bool{}
	for _, p := range cat {
		if p.ID == "" || p.Name == "" || p.DefaultModel == "" {
			t.Fatalf("invalid catalog entry: %+v", p)
		}
		if seen[p.ID] {
			t.Fatalf("duplicate provider id %q", p.ID)
		}
		seen[p.ID] = true
		if len(p.Models) == 0 {
			t.Fatalf("provider %q must declare at least 1 curated model", p.ID)
		}
		for _, m := range p.Models {
			if strings.Contains(strings.ToLower(m.ID), "gemini-2.5") {
				t.Fatalf("deprecated gemini-2.5 model %q must not be in active catalog", m.ID)
			}
		}
	}

	// Verify aliases resolve cleanly
	for alias, want := range map[string]string{
		"qwen":         "dashscope",
		"claude":       "anthropic",
		"google":       "gemini",
		"azure-openai": "azure",
		"glm":          "zhipu",
		"kimi":         "moonshot",
		"doubao":       "volcengine",
		"nim":          "nvidia",
		"lm-studio":    "lmstudio",
		"llama-server": "llamacpp",
		"grok":         "xai",
		"muse":         "meta",
		"meta-ai":      "meta",
		"hf":           "huggingface",
	} {
		spec, ok := LookupProvider(alias)
		if !ok || spec.ID != want {
			t.Fatalf("LookupProvider(%q) = (%q, %v), want %q", alias, spec.ID, ok, want)
		}
	}

	// Verify pricing lookup for current Gemini 3.8 Flash and Flash-Lite
	if in, out, ok := LookupModelPricing("gemini-3.8-flash"); !ok || in != 0.75 || out != 3.75 {
		t.Fatalf("unexpected gemini-3.8-flash pricing: in=%v out=%v ok=%v", in, out, ok)
	}
	if in, out, ok := LookupModelPricing("gemini-3.5-flash-lite"); !ok || in != 0.30 || out != 2.50 {
		t.Fatalf("unexpected gemini-3.5-flash-lite pricing: in=%v out=%v ok=%v", in, out, ok)
	}
	if in, out, ok := LookupModelPricing("muse-ember-1.1"); !ok || in != 0.07 || out != 0.35 {
		t.Fatalf("unexpected muse-ember-1.1 pricing: in=%v out=%v ok=%v", in, out, ok)
	}
}

func TestFetchLiveModelsAcrossProtocols(t *testing.T) {
	ctx := context.Background()

	// 1. Gemini /models filtering to generateContent
	gmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("x-goog-api-key") != "gm-live-key" {
			t.Errorf("unexpected gemini request: path=%s key=%s", r.URL.Path, r.Header.Get("x-goog-api-key"))
		}
		_, _ = w.Write([]byte(`{"models":[
			{"name":"models/gemini-3.8-flash","displayName":"Gemini 3.8 Flash","supportedGenerationMethods":["generateContent"]},
			{"name":"models/gemini-embedding-2","displayName":"Embedding","supportedGenerationMethods":["embedContent"]}
		]}`))
	}))
	defer gmSrv.Close()

	gmModels, err := FetchLiveModels(ctx, "gemini", gmSrv.URL, "gm-live-key", gmSrv.Client())
	if err != nil {
		t.Fatalf("FetchLiveModels(gemini): %v", err)
	}
	if len(gmModels) != 1 || gmModels[0].ID != "gemini-3.8-flash" {
		t.Fatalf("unexpected gemini live models: %+v", gmModels)
	}

	// 2. Anthropic /v1/models
	antSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "ant-live-key" {
			t.Errorf("unexpected anthropic request: path=%s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-5-5","display_name":"Claude Sonnet 5.5"}]}`))
	}))
	defer antSrv.Close()

	antModels, err := FetchLiveModels(ctx, "anthropic", antSrv.URL, "ant-live-key", antSrv.Client())
	if err != nil {
		t.Fatalf("FetchLiveModels(anthropic): %v", err)
	}
	if len(antModels) != 1 || antModels[0].ID != "claude-sonnet-5-5" {
		t.Fatalf("unexpected anthropic live models: %+v", antModels)
	}

	// 3. OpenAI-compatible (e.g. Ollama / OpenAI / OpenRouter / Mistral / DashScope)
	oaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer oai-live-key" {
			t.Errorf("unexpected openai_compat request: path=%s auth=%s", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-6.2-sol"},{"id":"gpt-6.1-terra"}]}`))
	}))
	defer oaiSrv.Close()

	oaiModels, err := FetchLiveModels(ctx, "openai", oaiSrv.URL, "oai-live-key", oaiSrv.Client())
	if err != nil {
		t.Fatalf("FetchLiveModels(openai): %v", err)
	}
	if len(oaiModels) != 2 || oaiModels[0].ID != "gpt-6.1-terra" || oaiModels[1].ID != "gpt-6.2-sol" {
		t.Fatalf("unexpected openai live models: %+v", oaiModels)
	}
}
