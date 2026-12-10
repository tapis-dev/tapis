package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/store"
)

// DraftPipelineRequest carries an optional sample document and/or plain-language requirements
// used to synthesize a compiler-verified Tapis v1 pipeline YAML draft.
type DraftPipelineRequest struct {
	Description     string
	Filename        string
	ContentType     string
	RawBytes        []byte
	Provider        string
	Model           string
	ReasoningEffort string
	LocalOnly       bool
}

// DraftPipelineResult returns the compiler-verified YAML draft plus generation telemetry.
type DraftPipelineResult struct {
	Pipeline     string   `json:"pipeline"`
	YAML         string   `json:"yaml"`
	Summary      string   `json:"summary"`
	Model        string   `json:"model"`
	Attempts     int      `json:"attempts"`
	TokenCostUSD float64  `json:"token_cost_usd"`
	LatencyMS    int64    `json:"latency_ms"`
	Warnings     []string `json:"warnings,omitempty"`
}

var draftSlugRe = regexp.MustCompile(`[^a-z0-9_]+`)

// DraftPipeline inspects an optional sample document and/or plain-language requirements with the
// user's configured extractor, verifies the generated YAML strictly through Tapis's deterministic
// pipeline compiler (including KnownFields, normalizer allowlists, static CEL compilation, and
// safe sink checks), and performs up to 1 automatic compiler-feedback repair pass on syntax errors.
func (e *Engine) DraftPipeline(ctx context.Context, req DraftPipelineRequest) (*DraftPipelineResult, error) {
	desc := strings.TrimSpace(req.Description)
	if desc == "" && len(req.RawBytes) == 0 {
		return nil, fmt.Errorf("provide a sample document or a plain-language workflow description")
	}

	if ForceLocalOnly() {
		req.LocalOnly = true
	}
	stubCfg := &pipeline.Config{
		Pipeline:  "draft_pipeline",
		Extractor: pipeline.ExtractorConfig{Provider: "auto"},
		Compliance: pipeline.ComplianceConfig{
			LocalOnly: req.LocalOnly,
		},
	}
	extPlugin, resolvedModel, err := e.SelectExtractorCheckedWithOptions(ctx, stubCfg, ExtractorSelectOptions{
		Provider:        req.Provider,
		Model:           req.Model,
		ReasoningEffort: req.ReasoningEffort,
	})
	if err != nil {
		return nil, err
	}
	if err := e.CheckMonthlyCap(ctx, extPlugin); err != nil {
		return nil, err
	}

	start := time.Now()
	var warnings []string

	// Scan any uploaded sample document for indirect prompt-injection payloads and warn the admin.
	if len(req.RawBytes) > 0 {
		fn := firstNonEmpty(strings.TrimSpace(req.Filename), "sample.bin")
		ct := firstNonEmpty(strings.TrimSpace(req.ContentType), extractor.DetectContentType(fn, req.RawBytes))
		if secFlags := extractor.ScanPromptInjection(fn, ct, req.RawBytes, ""); len(secFlags) > 0 {
			for _, sf := range secFlags {
				warnings = append(warnings, fmt.Sprintf("Sample security warning (%s): %s", sf.Code, sf.Message))
			}
		}
	}

	// Zero-key Demo mode returns a clean compiler-verified starter YAML derived from the request
	// so first-time local users can try the flow immediately before adding an API key.
	if extPlugin.Name() == "demo" {
		yamlDoc, pipeName := buildDemoDraftYAML(req.Filename, desc, req.LocalOnly)
		if _, verifyErr := verifyDraftYAML(yamlDoc, req.LocalOnly); verifyErr != nil {
			return nil, fmt.Errorf("demo draft failed compiler verification: %w", verifyErr)
		}
		warnings = append(warnings, "Generated in built-in Demo mode. Configure an AI provider in Settings to inspect real sample PDFs and images.")
		return &DraftPipelineResult{
			Pipeline:  pipeName,
			YAML:      yamlDoc,
			Summary:   "Generated a compiler-verified starter YAML draft in Demo mode.",
			Model:     "tapis-demo-v1",
			Attempts:  1,
			LatencyMS: time.Since(start).Milliseconds(),
			Warnings:  warnings,
		}, nil
	}

	// Acquire extraction concurrency slot.
	if e.ingestSem != nil {
		select {
		case e.ingestSem <- struct{}{}:
			defer func() { <-e.ingestSem }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	rawDoc := plugin.RawDocument{
		ID:       "draft_sample",
		Pipeline: "draft_pipeline",
	}
	if len(req.RawBytes) > 0 {
		rawDoc.Filename = firstNonEmpty(strings.TrimSpace(req.Filename), "sample.bin")
		rawDoc.ContentType = firstNonEmpty(strings.TrimSpace(req.ContentType), extractor.DetectContentType(rawDoc.Filename, req.RawBytes))
		rawDoc.Bytes = req.RawBytes
	} else {
		rawDoc.Filename = "workflow_requirements.txt"
		rawDoc.ContentType = "text/plain"
		rawDoc.Bytes = []byte(desc)
	}

	draftSchema := buildDraftGeneratorSchema(desc, len(req.RawBytes) > 0)

	var hints []plugin.CorrectionHint
	var lastErr error
	var totalCost float64
	finalModel := resolvedModel
	recordedSpend := false
	defer func() {
		if !recordedSpend && totalCost > 0 {
			persistCtx, cancelPersist := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancelPersist()
			_ = e.store.RecordUsage(persistCtx, store.UsageRecord{
				Source:       "draft",
				PipelineName: "draft_pipeline",
				Model:        finalModel,
				TokenCostUSD: totalCost,
			})
		}
	}()

	for attempt := 1; attempt <= 2; attempt++ {
		res, err := extPlugin.Extract(ctx, rawDoc, draftSchema, hints)
		if err != nil {
			return nil, fmt.Errorf("draft generation attempt %d: %w", attempt, err)
		}
		totalCost += res.TokenCostUSD
		if strings.TrimSpace(res.Model) != "" {
			finalModel = res.Model
		}

		rawYAML := cleanGeneratedYAML(fmt.Sprint(res.Data["yaml"]))
		summary := strings.TrimSpace(fmt.Sprint(res.Data["summary"]))
		if summary == "" || summary == "<nil>" {
			summary = "Generated compiler-verified Tapis workflow draft."
		}

		cfg, verifyErr := verifyDraftYAML(rawYAML, req.LocalOnly)
		if verifyErr == nil {
			if totalCost > 0 {
				recordedSpend = true
				_ = e.store.RecordUsage(ctx, store.UsageRecord{
					Source:       "draft",
					PipelineName: cfg.Pipeline,
					Model:        finalModel,
					TokenCostUSD: totalCost,
				})
			}
			return &DraftPipelineResult{
				Pipeline:     cfg.Pipeline,
				YAML:         rawYAML,
				Summary:      summary,
				Model:        finalModel,
				Attempts:     attempt,
				TokenCostUSD: totalCost,
				LatencyMS:    time.Since(start).Milliseconds(),
				Warnings:     warnings,
			}, nil
		}
		lastErr = verifyErr
		snippet := rawYAML
		if len(snippet) > 2000 {
			snippet = snippet[:2000]
		}
		hints = []plugin.CorrectionHint{
			{
				VendorKey:   "__self_correction__",
				Field:       "yaml",
				BeforeValue: snippet,
				Note:        fmt.Sprintf("Tapis deterministic YAML compiler rejected attempt 1 with error: %s. Return a corrected, strictly valid Tapis v1 YAML document in data.yaml.", verifyErr.Error()),
			},
		}
	}

	if totalCost > 0 {
		_ = e.store.RecordUsage(ctx, store.UsageRecord{
			Source:       "draft",
			PipelineName: "draft_pipeline",
			Model:        finalModel,
			TokenCostUSD: totalCost,
		})
	}
	return nil, fmt.Errorf("generated draft failed deterministic YAML validation after 2 attempts: %w", lastErr)
}

func buildDraftGeneratorSchema(adminRequirements string, hasSampleFile bool) map[string]any {
	var inst strings.Builder
	inst.WriteString(`TASK: Author a production-ready, strictly valid Tapis v1 pipeline YAML configuration for this document type.
Return JSON with top-level "data": { "yaml": "<raw YAML text without markdown code fences>", "summary": "<1-sentence summary>" } and "confidences": { "yaml": 0.95, "summary": 0.95 }.

STRICT TAPIS V1 YAML GRAMMAR (unknown keys are rejected by the compiler):
Top-level keys allowed ONLY: pipeline, version, description, meta, source, extractor, compliance, schema, validators, routing, sink.
- pipeline: lowercase snake_case identifier matching ^[a-z][a-z0-9_-]{1,63}$
- version: 1
- description: short human description
- meta: { title, region (e.g. GLOBAL/MY/SG/US/EU/CN/JP), industry (e.g. finance/logistics/manufacturing/healthcare/retail/education/hr/realestate), tags: [...], languages: [...] }
- source: { type: upload, accept: [".pdf", ".png", ".jpg", ".jpeg", ".xlsx", ".docx"] }
- extractor: MUST be { provider: auto, use_vendor_memory: true } (optional memory_key_field matching a schema field, optional instructions). DO NOT hardcode model or fallback_model.
- schema: map of field_name -> { type, required, default, description, enum, normalize, items }
  - Allowed scalar types: string, number, date, boolean.
  - Allowed array type: type: array with items: { sub_field: { type: string|number|date|boolean, normalize: [...] } }.
  - Allowed normalize ops ONLY: trim, uppercase, lowercase, nfkc, strip_spaces, strip_non_alnum, digits_only, currency_code, date_to_iso, date_dmy_to_iso, date_mdy_to_iso, number_clean, number_clean_eu, round2, round_5sen.
- validators: list of deterministic rules with { name, type, ... }:
  - sum_match: { name, type: sum_match, array_field, item_field, target_field, tolerance, message }
  - add_match: { name, type: add_match, left_fields: [...], subtract_fields: [...], target_field, tolerance, message }
  - ratio_in: { name, type: ratio_in, field, denominator_field, allowed_ratios: [...], tolerance, when: { field, gt: 0 }, message }
  - regex: { name, type: regex, field, pattern, message }
  - gt / gte / lt / lte: { name, type, field, value, message }
  - date_compare: { name, type: date_compare, field, compare_field, op (lt|lte|gt|gte|eq), message }
  - expr (CEL): { name, type: expr, field, expr, message } using helpers get_num(doc, "f"), get_str(doc, "f"), abs(x), sum_field(doc, "arr", "col")
  - DO NOT generate type: webhook validators in drafts.
- routing: { min_confidence: 0.90, on_duplicate: review_queue, match_keywords: [...], require_review_if: [{ field, op (gt|gte|lt|lte|eq), value, message }] }
- sink: MUST use safe local file sink: { type: jsonl, path: "./data/<pipeline>.jsonl", idempotency_key: "{{field1}}::{{field2}}" } (DO NOT output external DB DSNs or webhooks).
`)
	if hasSampleFile && adminRequirements != "" {
		inst.WriteString("\nAdditional admin requirements:\n")
		inst.WriteString(adminRequirements)
		inst.WriteString("\n")
	} else if !hasSampleFile && adminRequirements != "" {
		inst.WriteString("\nDesign the workflow strictly around the requirements provided in the input text.\n")
	}
	return map[string]any{
		"_instructions": inst.String(),
		"yaml": map[string]any{
			"type":        "string",
			"required":    true,
			"description": "Complete raw Tapis v1 pipeline YAML string (no markdown fences).",
		},
		"summary": map[string]any{
			"type":        "string",
			"required":    true,
			"description": "Concise one-sentence summary of the generated schema and validators.",
		},
	}
}

func cleanGeneratedYAML(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "<nil>" {
		return ""
	}
	// Strip accidental ```yaml ... ``` fences if returned inside the JSON string.
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s) + "\n"
}

func verifyDraftYAML(rawYAML string, requireLocalOnly bool) (*pipeline.Config, error) {
	if strings.TrimSpace(rawYAML) == "" {
		return nil, fmt.Errorf("empty YAML output")
	}
	cfg, err := pipeline.Parse([]byte(rawYAML))
	if err != nil {
		return nil, err
	}
	// Safety invariants on AI-generated drafts: no unreviewed external sinks, webhooks,
	// custom extractor endpoints/keys, non-upload sources, or path escapes.
	if cfg.Source.Type != "upload" {
		return nil, fmt.Errorf("draft source.type %q is not allowed; drafts must use source.type: upload", cfg.Source.Type)
	}
	if strings.TrimSpace(cfg.Extractor.BaseURL) != "" {
		return nil, fmt.Errorf("draft extractor.base_url must be empty; configure endpoints in Studio Settings")
	}
	if strings.TrimSpace(cfg.Extractor.APIKeyEnv) != "" {
		return nil, fmt.Errorf("draft extractor.api_key_env must be empty; configure credentials in Studio Settings")
	}
	if requireLocalOnly && !cfg.Compliance.LocalOnly {
		return nil, fmt.Errorf("draft must declare compliance.local_only: true when local-only mode is active")
	}
	if inst := strings.TrimSpace(cfg.Extractor.Instructions); inst != "" {
		if flags := extractor.ScanPromptInjection("draft_instructions.txt", "text/plain", nil, inst); len(flags) > 0 {
			return nil, fmt.Errorf("draft extractor.instructions rejected by prompt-injection guard (%s)", flags[0].Code)
		}
	}
	switch cfg.Sink.Type {
	case "jsonl", "csv", "csv_flat":
		cleanPath := filepath.ToSlash(filepath.Clean(strings.TrimSpace(cfg.Sink.Path)))
		if strings.HasPrefix(cleanPath, "/") || strings.HasPrefix(cleanPath, "..") || !strings.HasPrefix(cleanPath, "data/") {
			return nil, fmt.Errorf("draft sink.path %q must stay inside ./data/", cfg.Sink.Path)
		}
	default:
		return nil, fmt.Errorf("draft sink.type %q is not allowed; use safe local jsonl, csv, or csv_flat under ./data/", cfg.Sink.Type)
	}
	for _, v := range cfg.Validators {
		if v.Type == "webhook" {
			return nil, fmt.Errorf("draft validator %q must not declare external type: webhook automatically", v.Name)
		}
	}
	return cfg, nil
}

func buildDemoDraftYAML(filename, desc string, requireLocalOnly bool) (string, string) {
	base := strings.TrimSuffix(filepath.Base(strings.TrimSpace(filename)), filepath.Ext(strings.TrimSpace(filename)))
	seed := strings.ToLower(firstNonEmpty(base, desc, "custom_workflow"))
	slug := strings.Trim(draftSlugRe.ReplaceAllString(seed, "_"), "_")
	if len(slug) > 32 {
		slug = strings.TrimRight(slug[:32], "_")
	}
	if len(slug) < 2 || slug[0] < 'a' || slug[0] > 'z' {
		slug = "custom_workflow"
	}
	title := strings.ReplaceAll(slug, "_", " ")
	complianceBlock := ""
	if requireLocalOnly {
		complianceBlock = "\ncompliance:\n  local_only: true\n"
	}
	doc := fmt.Sprintf(`# yaml-language-server: $schema=./schemas/pipeline.schema.json
pipeline: %s
version: 1
description: "Draft workflow for %s"

meta:
  title: "%s"
  region: "GLOBAL"
  industry: "general"
  tags: ["draft", "custom"]
  languages: ["en"]
%s
source:
  type: upload
  accept: [".pdf", ".png", ".jpg", ".jpeg", ".xlsx", ".docx"]

extractor:
  provider: auto
  use_vendor_memory: true

schema:
  issuer_name: { type: string, required: true, normalize: [trim] }
  document_number: { type: string, required: true, normalize: [trim] }
  document_date: { type: date, required: true, normalize: [date_to_iso] }
  currency: { type: string, required: true, default: "USD", normalize: [currency_code] }
  subtotal: { type: number, required: true, normalize: [number_clean, round2] }
  tax: { type: number, default: 0, normalize: [number_clean, round2] }
  total: { type: number, required: true, normalize: [number_clean, round2] }

validators:
  - name: total_reconciliation
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.02
    message: "Subtotal + tax must equal grand total"

  - name: positive_total
    type: gt
    field: total
    value: 0

routing:
  min_confidence: 0.90
  on_duplicate: review_queue

sink:
  type: jsonl
  path: "./data/%s.jsonl"
  idempotency_key: "{{issuer_name}}::{{document_number}}"
`, slug, title, title, complianceBlock, slug)
	return doc, slug
}
