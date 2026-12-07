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

// AnthropicExtractor calls Anthropic's Messages API with native PDF and image vision support.
type AnthropicExtractor struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

func NewAnthropic(baseURL, apiKey, model string) *AnthropicExtractor {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	if strings.TrimSpace(model) == "" {
		model = "claude-sonnet-4-5"
	}
	return &AnthropicExtractor{
		BaseURL: base,
		APIKey:  strings.TrimSpace(apiKey),
		Model:   model,
		Client:  &http.Client{Timeout: 60 * time.Second},
	}
}

func (a *AnthropicExtractor) Name() string { return "anthropic" }

func (a *AnthropicExtractor) Extract(ctx context.Context, doc plugin.RawDocument, schema map[string]any, hints []plugin.CorrectionHint) (plugin.ExtractionResult, error) {
	start := time.Now()
	sysPrompt := buildSystemPrompt(schema, hints)

	content := make([]map[string]any, 0, 2)
	ct := strings.ToLower(doc.ContentType)
	if ct == "application/pdf" {
		content = append(content, map[string]any{
			"type": "document",
			"source": map[string]string{
				"type":       "base64",
				"media_type": "application/pdf",
				"data":       base64.StdEncoding.EncodeToString(doc.Bytes),
			},
		})
	} else if strings.HasPrefix(ct, "image/") && ct != "image/svg+xml" {
		content = append(content, map[string]any{
			"type": "image",
			"source": map[string]string{
				"type":       "base64",
				"media_type": ct,
				"data":       base64.StdEncoding.EncodeToString(doc.Bytes),
			},
		})
	} else {
		snippet := string(doc.Bytes)
		if len(snippet) > 32000 {
			snippet = snippet[:32000]
		}
		content = append(content, map[string]any{
			"type": "text",
			"text": fmt.Sprintf("Document %q (%s):\n\n%s", doc.Filename, doc.ContentType, snippet),
		})
	}
	content = append(content, map[string]any{
		"type": "text",
		"text": "Extract the fields and respond with valid JSON only.",
	})

	payload := map[string]any{
		"model":       a.Model,
		"max_tokens":  4096,
		"temperature": 0,
		"system":      sysPrompt,
		"messages": []map[string]any{
			{"role": "user", "content": content},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", a.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := a.Client.Do(req)
	if err != nil {
		return plugin.ExtractionResult{}, fmt.Errorf("anthropic request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	if resp.StatusCode >= 300 {
		return plugin.ExtractionResult{}, fmt.Errorf("anthropic returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var decoded struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &decoded); err != nil {
		return plugin.ExtractionResult{}, fmt.Errorf("decode anthropic response: %w", err)
	}
	var text string
	for _, block := range decoded.Content {
		if block.Type == "text" {
			text += block.Text
		}
	}
	if strings.TrimSpace(text) == "" {
		return plugin.ExtractionResult{}, fmt.Errorf("anthropic returned empty content")
	}

	data, confs, bboxes, minConf, err := parseStructuredJSON(text)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	estCost := float64(decoded.Usage.InputTokens)*0.000003 + float64(decoded.Usage.OutputTokens)*0.000015

	return plugin.ExtractionResult{
		Model:         a.Model,
		Data:          data,
		Confidences:   confs,
		BoundingBoxes: bboxes,
		MinConfidence: minConf,
		TokenCostUSD:  estCost,
		LatencyMS:     time.Since(start).Milliseconds(),
	}, nil
}
