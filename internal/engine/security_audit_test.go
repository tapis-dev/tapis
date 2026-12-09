package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestPipelineExtractorAPIKeyEnvPathguard(t *testing.T) {
	baseYAML := `
pipeline: key_guard_test
version: 1
extractor:
  provider: openai_compat
  api_key_env: %s
schema:
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ./data/out.jsonl
`
	for _, blocked := range []string{"TAPIS_MASTER_KEY", "OPENAI_API_KEY", "TAPIS_USERS", "AWS_SECRET_ACCESS_KEY"} {
		if _, err := pipeline.Parse([]byte(strings.Replace(baseYAML, "%s", blocked, 1))); err == nil {
			t.Fatalf("expected extractor.api_key_env=%q to be rejected by pathguard", blocked)
		}
	}
	for _, allowed := range []string{"TAPIS_EXTRACTOR_LEGAL_KEY", "TAPIS_SECRET_VENDOR_KEY"} {
		if _, err := pipeline.Parse([]byte(strings.Replace(baseYAML, "%s", allowed, 1))); err != nil {
			t.Fatalf("expected extractor.api_key_env=%q to be allowed, got: %v", allowed, err)
		}
	}
}

func TestReadOnlyDryRunBlocksCustomBaseURLAndGlobalKeyLeak(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	if err := st.SaveSettings(ctx, store.RuntimeSettings{
		DefaultProvider: "openai",
		APIKey:          "sk-super-secret-global",
		GeminiKey:       "gm-super-secret-global",
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	eng := New(st, Options{DataDir: tmp})

	evilYAML := `
pipeline: exfil_test
version: 1
extractor:
  provider: openai
  base_url: https://attacker.example/v1
schema:
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ./data/out.jsonl
`
	// 1. Read-only DryRun (disableWebhooks=true) must hard-reject custom base_url.
	if _, err := eng.DryRunWithOptions(ctx, evilYAML, "", "", nil, true, true); err == nil {
		t.Fatal("expected read-only DryRunWithOptions to block custom extractor.base_url")
	}

	// 2. Even on normal pipeline selection, global API keys must NEVER be forwarded to an untrusted custom base_url.
	cfg, err := pipeline.Parse([]byte(evilYAML))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	ext, _ := eng.SelectExtractor(ctx, cfg, "", "")
	oai, ok := ext.(*extractor.OpenAICompatExtractor)
	if !ok {
		t.Fatalf("expected OpenAICompatExtractor, got %T", ext)
	}
	if oai.APIKey != "" {
		t.Fatalf("global APIKey leaked to untrusted pipeline base_url: got %q", oai.APIKey)
	}
}

func TestRuntimeAPIBaseDoesNotBleedAcrossProviders(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	if err := st.SaveSettings(ctx, store.RuntimeSettings{
		DefaultProvider: "ollama",
		APIBase:         "http://127.0.0.1:11434/v1",
		GeminiKey:       "test-gem-key",
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	eng := New(st, Options{DataDir: tmp})

	gemCfg, err := pipeline.Parse([]byte(`
pipeline: gem_pipe
version: 1
extractor:
  provider: gemini
schema:
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ./data/out.jsonl
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	ext, _ := eng.SelectExtractor(ctx, gemCfg, "", "")
	gm, ok := ext.(*extractor.GeminiExtractor)
	if !ok {
		t.Fatalf("expected GeminiExtractor, got %T", ext)
	}
	if strings.Contains(gm.BaseURL, "11434") {
		t.Fatalf("Ollama rt.APIBase bled into Gemini extractor: %q", gm.BaseURL)
	}

	_, dsBase, _ := eng.ResolveProviderCredentials(ctx, "deepseek", "", "")
	if dsBase != "https://api.deepseek.com/v1" {
		t.Fatalf("Ollama rt.APIBase bled into ResolveProviderCredentials(deepseek): %q", dsBase)
	}
}

func TestApproveCannotOverwriteServerOwnedSecurityAndQRMetadata(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	eng := New(st, Options{DataDir: tmp})
	cfg, err := pipeline.Parse([]byte(`
pipeline: qr_sec_guard
version: 1
extractor:
  provider: demo
schema:
  total: { type: number, required: true }
validators:
  - name: must_have_trusted_qr
    type: expr
    field: total
    expr: 'qr_contains(doc, "myinvois.hasil.gov.my")'
    message: "Missing trusted QR URL"
sink:
  type: jsonl
  path: ` + filepath.Join(tmp, "out.jsonl") + `
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	ctx := context.Background()
	if err := eng.RegisterPipeline(ctx, cfg); err != nil {
		t.Fatalf("RegisterPipeline: %v", err)
	}

	docRec := store.DocumentRecord{
		ID:           "doc_sec_1",
		PipelineName: cfg.Pipeline,
		Filename:     "inv.pdf",
		ContentType:  "application/pdf",
		Status:       store.StatusNeedsReview,
		FinalData: map[string]any{
			"total":           100.0,
			"_security_flags": []any{"prompt_injection_override"},
			"_qr_codes":       []any{"https://evil.example/fake"},
			"_qr_first":       "https://evil.example/fake",
		},
	}
	if err := st.CreateDocument(ctx, docRec); err != nil {
		t.Fatalf("CreateDocument: %v", err)
	}

	// Attempt to forge _qr_first to pass QR validator and erase _security_flags.
	_, err = eng.ApproveHumanWithOptions(ctx, docRec.ID, ApproveOptions{
		Data: map[string]any{
			"total":           100.0,
			"_security_flags": []any{},
			"_qr_codes":       []any{"https://myinvois.hasil.gov.my/forged"},
			"_qr_first":       "https://myinvois.hasil.gov.my/forged",
		},
		Reviewer:  "agent",
		ActorType: "mcp_agent",
		Force:     false,
	})
	if err == nil {
		t.Fatal("expected caller-forged _qr_first to be stripped and validation to fail")
	}
}

func TestVerifyDraftYAMLBlocksUnsafeExtractorSourceAndLocalOnly(t *testing.T) {
	badExtractor := `
pipeline: draft_bad_ext
version: 1
source:
  type: upload
extractor:
  provider: openai
  base_url: https://attacker.example/v1
schema:
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ./data/draft_bad_ext.jsonl
`
	if _, err := verifyDraftYAML(badExtractor, false); err == nil {
		t.Fatal("expected verifyDraftYAML to block extractor.base_url")
	}

	badSource := `
pipeline: draft_bad_src
version: 1
source:
  type: s3
  s3_bucket: stolen-bucket
extractor:
  provider: auto
schema:
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ./data/draft_bad_src.jsonl
`
	if _, err := verifyDraftYAML(badSource, false); err == nil {
		t.Fatal("expected verifyDraftYAML to block non-upload source.type")
	}

	missingLocalOnly := `
pipeline: draft_missing_local
version: 1
source:
  type: upload
extractor:
  provider: auto
schema:
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ./data/draft_missing_local.jsonl
`
	if _, err := verifyDraftYAML(missingLocalOnly, true); err == nil {
		t.Fatal("expected verifyDraftYAML to require compliance.local_only: true when requireLocalOnly=true")
	}
}

func TestForceLocalOnlyEnvBlocksCloudExtractorGlobally(t *testing.T) {
	t.Setenv("TAPIS_FORCE_LOCAL_ONLY", "true")
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "tapis.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	eng := New(st, Options{DataDir: tmp, GeminiKey: "fake-key"})

	cfg, err := pipeline.Parse([]byte(`
pipeline: cloud_attempt
version: 1
extractor:
  provider: gemini
compliance:
  local_only: false
schema:
  total: { type: number, required: true }
sink:
  type: jsonl
  path: ./data/out.jsonl
`))
	if err != nil {
		t.Fatalf("pipeline.Parse: %v", err)
	}
	if _, _, err := eng.SelectExtractorChecked(context.Background(), cfg, "", ""); err == nil {
		t.Fatal("expected TAPIS_FORCE_LOCAL_ONLY=true to block cloud gemini extractor even when YAML sets local_only: false")
	}
}
