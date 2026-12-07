package extractor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
)

// OpenAICompatExtractor calls any OpenAI-compatible multimodal Chat Completions
// endpoint (OpenAI, Gemini OpenAI-compat, OpenRouter, Ollama, vLLM).
type OpenAICompatExtractor struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

func NewOpenAICompat(baseURL, apiKey, model string) *OpenAICompatExtractor {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}
	return &OpenAICompatExtractor{
		BaseURL: base,
		APIKey:  strings.TrimSpace(apiKey),
		Model:   model,
		Client:  &http.Client{Timeout: 60 * time.Second},
	}
}

func (e *OpenAICompatExtractor) Name() string { return "openai_compat" }

func (e *OpenAICompatExtractor) Extract(ctx context.Context, doc plugin.RawDocument, schema map[string]any, hints []plugin.CorrectionHint) (plugin.ExtractionResult, error) {
	start := time.Now()
	schemaJSON, _ := json.MarshalIndent(schema, "", "  ")

	var hintBuilder strings.Builder
	if len(hints) > 0 {
		hintBuilder.WriteString("\nHistorical human corrections for this vendor (follow these rules strictly):\n")
		for i, h := range hints {
			fmt.Fprintf(&hintBuilder, "%d. Vendor=%q Field=%q: previously extracted %v, corrected to %v.", i+1, h.VendorKey, h.Field, h.BeforeValue, h.AfterValue)
			if strings.TrimSpace(h.Note) != "" {
				fmt.Fprintf(&hintBuilder, " Reviewer note: %s", h.Note)
			}
			hintBuilder.WriteString("\n")
		}
	}

	systemPrompt := fmt.Sprintf(`You are Tapis, a strict structured document extractor.
Extract fields matching the exact schema below. Return ONLY valid JSON with two top-level keys:
- "data": object matching the schema
- "confidences": object mapping each top-level schema field name to a float between 0.0 and 1.0

Schema:
%s
%s`, string(schemaJSON), hintBuilder.String())

	userContent := buildUserContent(doc)
	payload := map[string]any{
		"model": e.Model,
		"messages": []map[string]any{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userContent},
		},
		"response_format": map[string]string{"type": "json_object"},
		"temperature":     0,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.APIKey)
	}

	resp, err := e.Client.Do(req)
	if err != nil {
		return plugin.ExtractionResult{}, fmt.Errorf("vlm request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	if resp.StatusCode >= 300 {
		return plugin.ExtractionResult{}, fmt.Errorf("vlm endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &completion); err != nil {
		return plugin.ExtractionResult{}, fmt.Errorf("decode completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return plugin.ExtractionResult{}, fmt.Errorf("empty completion choices")
	}

	var parsed struct {
		Data        map[string]any     `json:"data"`
		Confidences map[string]float64 `json:"confidences"`
	}
	content := strings.TrimSpace(completion.Choices[0].Message.Content)
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return plugin.ExtractionResult{}, fmt.Errorf("decode extractor json: %w", err)
	}
	if parsed.Data == nil {
		parsed.Data = map[string]any{}
	}
	if parsed.Confidences == nil {
		parsed.Confidences = map[string]float64{}
	}
	minConf := 1.0
	if len(parsed.Confidences) == 0 {
		minConf = 0.85
	} else {
		for _, c := range parsed.Confidences {
			if c < minConf {
				minConf = c
			}
		}
	}

	// Conservative rough token cost estimate for visibility (per 1M tokens).
	estCost := float64(completion.Usage.PromptTokens)*0.0000003 + float64(completion.Usage.CompletionTokens)*0.0000012

	return plugin.ExtractionResult{
		Model:         e.Model,
		Data:          parsed.Data,
		Confidences:   parsed.Confidences,
		MinConfidence: minConf,
		TokenCostUSD:  estCost,
		LatencyMS:     time.Since(start).Milliseconds(),
	}, nil
}

func buildUserContent(doc plugin.RawDocument) any {
	ct := strings.ToLower(doc.ContentType)
	if strings.HasPrefix(ct, "image/") && ct != "image/svg+xml" {
		dataURL := fmt.Sprintf("data:%s;base64,%s", ct, base64.StdEncoding.EncodeToString(doc.Bytes))
		return []map[string]any{
			{"type": "text", "text": fmt.Sprintf("Extract all schema fields from image %q.", doc.Filename)},
			{"type": "image_url", "image_url": map[string]string{"url": dataURL}},
		}
	}
	// Fallback for text/JSON/CSV/SVG/raw bytes preview.
	snippet := string(doc.Bytes)
	if len(snippet) > 32000 {
		snippet = snippet[:32000]
	}
	return fmt.Sprintf("Extract all schema fields from document %q (%s):\n\n%s", doc.Filename, doc.ContentType, snippet)
}
