package extractor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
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
		model = "claude-haiku-5-5"
	}
	return &AnthropicExtractor{
		BaseURL: base,
		APIKey:  strings.TrimSpace(apiKey),
		Model:   strings.TrimSpace(model),
		Client:  netguard.SafeHTTPClient(60 * time.Second),
	}
}

func (a *AnthropicExtractor) Name() string { return "anthropic" }

func (a *AnthropicExtractor) Extract(ctx context.Context, doc plugin.RawDocument, schema map[string]any, hints []plugin.CorrectionHint) (plugin.ExtractionResult, error) {
	start := time.Now()
	sysPrompt := buildSystemPrompt(schema, hints)

	prepared, err := PrepareDocumentForModel(ctx, doc)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	content := make([]map[string]any, 0, 2)
	switch prepared.Kind {
	case "pdf":
		content = append(content, map[string]any{
			"type": "document",
			"source": map[string]string{
				"type":       "base64",
				"media_type": "application/pdf",
				"data":       base64.StdEncoding.EncodeToString(prepared.Bytes),
			},
		})
	case "image":
		content = append(content, map[string]any{
			"type": "image",
			"source": map[string]string{
				"type":       "base64",
				"media_type": prepared.ContentType,
				"data":       base64.StdEncoding.EncodeToString(prepared.Bytes),
			},
		})
	default:
		content = append(content, map[string]any{
			"type": "text",
			"text": WrapUntrustedDocument(doc.Filename, prepared.FormatLabel, prepared.Text),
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

	endpoint := a.BaseURL + "/v1/messages"
	respBytes, err := doJSONWithRetry(ctx, a.Client, "anthropic", a.APIKey, func(rCtx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(rCtx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", a.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		return req, nil
	})
	if err != nil {
		return plugin.ExtractionResult{}, err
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
	var text strings.Builder
	for _, block := range decoded.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	if strings.TrimSpace(text.String()) == "" {
		return plugin.ExtractionResult{}, fmt.Errorf("anthropic returned empty content")
	}

	data, confs, bboxes, minConf, err := parseStructuredJSON(text.String())
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	estCost := estimateTokenCost("anthropic", a.BaseURL, a.Model, decoded.Usage.InputTokens, decoded.Usage.OutputTokens)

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
