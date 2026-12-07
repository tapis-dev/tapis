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
	systemPrompt := buildSystemPrompt(schema, hints)

	userContent := buildUserContent(ctx, doc)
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

	data, confs, bboxes, minConf, err := parseStructuredJSON(completion.Choices[0].Message.Content)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}

	estCost := float64(completion.Usage.PromptTokens)*0.0000003 + float64(completion.Usage.CompletionTokens)*0.0000012

	return plugin.ExtractionResult{
		Model:         e.Model,
		Data:          data,
		Confidences:   confs,
		BoundingBoxes: bboxes,
		MinConfidence: minConf,
		TokenCostUSD:  estCost,
		LatencyMS:     time.Since(start).Milliseconds(),
	}, nil
}

func buildUserContent(ctx context.Context, doc plugin.RawDocument) any {
	ct := strings.ToLower(doc.ContentType)
	if strings.HasPrefix(ct, "image/") && ct != "image/svg+xml" {
		dataURL := fmt.Sprintf("data:%s;base64,%s", ct, base64.StdEncoding.EncodeToString(doc.Bytes))
		return []map[string]any{
			{"type": "text", "text": fmt.Sprintf("Extract all schema fields from image %q.", doc.Filename)},
			{"type": "image_url", "image_url": map[string]string{"url": dataURL}},
		}
	}
	if ct == "application/pdf" || strings.HasSuffix(strings.ToLower(doc.Filename), ".pdf") {
		if pageURLs, err := rasterizePDFWithPoppler(ctx, doc.Bytes); err == nil && len(pageURLs) > 0 {
			parts := make([]map[string]any, 0, len(pageURLs)+1)
			parts = append(parts, map[string]any{
				"type": "text",
				"text": fmt.Sprintf("Extract all schema fields from the %d rasterized PDF page(s) of %q.", len(pageURLs), doc.Filename),
			})
			for _, u := range pageURLs {
				parts = append(parts, map[string]any{
					"type":      "image_url",
					"image_url": map[string]string{"url": u},
				})
			}
			return parts
		}
		if text := extractPDFText(doc.Bytes); text != "" {
			return fmt.Sprintf("Extract all schema fields from PDF document %q (text extracted from PDF content streams):\n\n%s", doc.Filename, text)
		}
		return fmt.Sprintf("PDF document %q contains no selectable text streams and pdftoppm is unavailable to rasterize scanned pages. Install poppler-utils (pdftoppm) or switch provider to Gemini/Anthropic for native PDF vision.", doc.Filename)
	}
	// Fallback for text/JSON/CSV/SVG/raw bytes preview.
	snippet := string(doc.Bytes)
	if len(snippet) > 32000 {
		snippet = snippet[:32000]
	}
	return fmt.Sprintf("Extract all schema fields from document %q (%s):\n\n%s", doc.Filename, doc.ContentType, snippet)
}
