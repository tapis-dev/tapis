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

// GeminiExtractor calls Google's Generative Language REST API with native multimodal
// support for PDFs, PNG/JPEG/WebP images, and text documents.
type GeminiExtractor struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

func NewGemini(baseURL, apiKey, model string) *GeminiExtractor {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	if strings.TrimSpace(model) == "" {
		model = "gemini-2.5-flash"
	}
	return &GeminiExtractor{
		BaseURL: base,
		APIKey:  strings.TrimSpace(apiKey),
		Model:   model,
		Client:  &http.Client{Timeout: 60 * time.Second},
	}
}

func (g *GeminiExtractor) Name() string { return "gemini" }

func (g *GeminiExtractor) Extract(ctx context.Context, doc plugin.RawDocument, schema map[string]any, hints []plugin.CorrectionHint) (plugin.ExtractionResult, error) {
	start := time.Now()
	sysPrompt := buildSystemPrompt(schema, hints)

	parts := []map[string]any{
		{"text": fmt.Sprintf("Extract all schema fields from document %q.", doc.Filename)},
	}
	ct := strings.ToLower(doc.ContentType)
	if ct == "application/pdf" || (strings.HasPrefix(ct, "image/") && ct != "image/svg+xml") {
		parts = append(parts, map[string]any{
			"inline_data": map[string]string{
				"mime_type": ct,
				"data":      base64.StdEncoding.EncodeToString(doc.Bytes),
			},
		})
	} else {
		snippet := string(doc.Bytes)
		if len(snippet) > 32000 {
			snippet = snippet[:32000]
		}
		parts = append(parts, map[string]any{"text": snippet})
	}

	payload := map[string]any{
		"system_instruction": map[string]any{
			"parts": []map[string]any{{"text": sysPrompt}},
		},
		"contents": []map[string]any{
			{"role": "user", "parts": parts},
		},
		"generationConfig": map[string]any{
			"temperature":      0,
			"responseMimeType": "application/json",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}

	endpoint := fmt.Sprintf("%s/models/%s:generateContent?key=%s", g.BaseURL, g.Model, g.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.Client.Do(req)
	if err != nil {
		return plugin.ExtractionResult{}, fmt.Errorf("gemini request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	if resp.StatusCode >= 300 {
		return plugin.ExtractionResult{}, fmt.Errorf("gemini returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var decoded struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(respBytes, &decoded); err != nil {
		return plugin.ExtractionResult{}, fmt.Errorf("decode gemini response: %w", err)
	}
	if len(decoded.Candidates) == 0 || len(decoded.Candidates[0].Content.Parts) == 0 {
		return plugin.ExtractionResult{}, fmt.Errorf("gemini returned empty candidates")
	}

	data, confs, bboxes, minConf, err := parseStructuredJSON(decoded.Candidates[0].Content.Parts[0].Text)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	estCost := float64(decoded.UsageMetadata.PromptTokenCount)*0.00000015 + float64(decoded.UsageMetadata.CandidatesTokenCount)*0.0000006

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
