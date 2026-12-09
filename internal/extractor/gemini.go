package extractor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/plugin"
)

// GeminiExtractor calls Google's Generative Language REST API with native multimodal
// support for PDFs, PNG/JPEG/WebP images, and text documents.
type GeminiExtractor struct {
	BaseURL         string
	APIKey          string
	Model           string
	ReasoningEffort string
	Client          *http.Client
}

func NewGemini(baseURL, apiKey, model string) *GeminiExtractor {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	if strings.TrimSpace(model) == "" {
		model = "gemini-3.5-flash-lite"
	}
	return &GeminiExtractor{
		BaseURL: base,
		APIKey:  strings.TrimSpace(apiKey),
		Model:   strings.TrimSpace(model),
		Client:  netguard.SafeHTTPClient(60 * time.Second),
	}
}

func (g *GeminiExtractor) WithReasoningEffort(effort string) *GeminiExtractor {
	if norm, err := NormalizeReasoningEffort(effort); err == nil {
		g.ReasoningEffort = norm
	}
	return g
}

func (g *GeminiExtractor) Name() string { return "gemini" }

func (g *GeminiExtractor) Extract(ctx context.Context, doc plugin.RawDocument, schema map[string]any, hints []plugin.CorrectionHint) (plugin.ExtractionResult, error) {
	start := time.Now()
	sysPrompt := buildSystemPrompt(schema, hints)

	prepared, err := PrepareDocumentForModel(ctx, doc)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	parts := []map[string]any{
		{"text": fmt.Sprintf("Extract all schema fields from document %q (%s).", doc.Filename, prepared.FormatLabel)},
	}
	if prepared.Kind == "pdf" || prepared.Kind == "image" {
		parts = append(parts, map[string]any{
			"inline_data": map[string]string{
				"mime_type": prepared.ContentType,
				"data":      base64.StdEncoding.EncodeToString(prepared.Bytes),
			},
		})
	} else {
		parts = append(parts, map[string]any{"text": WrapUntrustedDocument(doc.Filename, prepared.FormatLabel, prepared.Text)})
	}

	genCfg := map[string]any{
		"temperature":      0,
		"responseMimeType": "application/json",
	}
	if respSchema := CompileGeminiResponseSchema(schema); respSchema != nil {
		genCfg["responseSchema"] = respSchema
	}
	if effort := strings.ToLower(strings.TrimSpace(g.ReasoningEffort)); effort != "" {
		if effort == "none" {
			genCfg["thinkingConfig"] = map[string]any{"thinkingBudget": 0}
		} else {
			genCfg["thinkingConfig"] = map[string]any{"thinkingLevel": effort}
		}
	}
	payload := map[string]any{
		"system_instruction": map[string]any{
			"parts": []map[string]any{{"text": sysPrompt}},
		},
		"contents": []map[string]any{
			{"role": "user", "parts": parts},
		},
		"generationConfig": genCfg,
	}

	endpoint := fmt.Sprintf("%s/models/%s:generateContent", g.BaseURL, url.PathEscape(g.Model))
	postGemini := func(p map[string]any) ([]byte, error) {
		body, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		return doJSONWithRetry(ctx, g.Client, "gemini", g.APIKey, func(rCtx context.Context) (*http.Request, error) {
			req, err := http.NewRequestWithContext(rCtx, http.MethodPost, endpoint, bytes.NewReader(body))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Content-Type", "application/json")
			if g.APIKey != "" {
				req.Header.Set("x-goog-api-key", g.APIKey)
			}
			return req, nil
		})
	}
	respBytes, err := postGemini(payload)
	for retry := 0; err != nil && retry < 2; retry++ {
		changed := false
		if genCfg["thinkingConfig"] != nil && isUnsupportedReasoningErr(err) {
			delete(genCfg, "thinkingConfig")
			changed = true
		}
		if genCfg["responseSchema"] != nil && isUnsupportedResponseSchemaErr(err) {
			delete(genCfg, "responseSchema")
			changed = true
		}
		if !changed {
			break
		}
		respBytes, err = postGemini(payload)
	}
	if err != nil {
		return plugin.ExtractionResult{}, err
	}

	var decoded struct {
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(respBytes, &decoded); err != nil {
		return plugin.ExtractionResult{}, fmt.Errorf("decode gemini response: %w", err)
	}
	if len(decoded.Candidates) == 0 {
		return plugin.ExtractionResult{}, fmt.Errorf("gemini returned empty candidates")
	}
	var textBuilder strings.Builder
	for _, p := range decoded.Candidates[0].Content.Parts {
		if p.Thought {
			continue
		}
		textBuilder.WriteString(p.Text)
	}
	rawText := strings.TrimSpace(textBuilder.String())
	if rawText == "" {
		return plugin.ExtractionResult{}, fmt.Errorf("gemini returned empty text (finishReason=%s)", decoded.Candidates[0].FinishReason)
	}

	data, confs, bboxes, minConf, err := parseStructuredJSON(rawText)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	outputTokens := decoded.UsageMetadata.CandidatesTokenCount + decoded.UsageMetadata.ThoughtsTokenCount
	estCost := estimateTokenCost("gemini", g.BaseURL, g.Model, decoded.UsageMetadata.PromptTokenCount, outputTokens)

	return plugin.ExtractionResult{
		Model:         g.Model,
		Data:          data,
		Confidences:   confs,
		BoundingBoxes: bboxes,
		MinConfidence: minConf,
		TokenCostUSD:  estCost,
		LatencyMS:     time.Since(start).Milliseconds(),
	}, nil
}
