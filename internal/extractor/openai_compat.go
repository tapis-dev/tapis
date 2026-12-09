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

// OpenAICompatExtractor calls any OpenAI-compatible multimodal Chat Completions
// endpoint (OpenAI, Gemini OpenAI-compat, OpenRouter, Ollama, vLLM).
type OpenAICompatExtractor struct {
	BaseURL         string
	APIKey          string
	Model           string
	ReasoningEffort string
	Client          *http.Client
}

func NewOpenAICompat(baseURL, apiKey, model string) *OpenAICompatExtractor {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-6-luna"
	}
	timeout := 60 * time.Second
	if netguard.IsLoopbackURL(base) {
		// Local Ollama/LM Studio/vLLM/llama.cpp vision & thinking models need extra headroom on laptop GPUs/CPUs.
		timeout = 180 * time.Second
	}
	return &OpenAICompatExtractor{
		BaseURL: base,
		APIKey:  strings.TrimSpace(apiKey),
		Model:   strings.TrimSpace(model),
		Client:  netguard.SafeHTTPClient(timeout),
	}
}

func (e *OpenAICompatExtractor) WithReasoningEffort(effort string) *OpenAICompatExtractor {
	if norm, err := NormalizeReasoningEffort(effort); err == nil {
		e.ReasoningEffort = norm
	}
	return e
}

func (e *OpenAICompatExtractor) Name() string { return "openai_compat" }

func (e *OpenAICompatExtractor) Extract(ctx context.Context, doc plugin.RawDocument, schema map[string]any, hints []plugin.CorrectionHint) (plugin.ExtractionResult, error) {
	start := time.Now()
	systemPrompt := buildSystemPrompt(schema, hints)

	userContent, err := buildUserContent(ctx, doc)
	if err != nil {
		return plugin.ExtractionResult{}, err
	}
	payload := map[string]any{
		"model": e.Model,
		"messages": []map[string]any{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userContent},
		},
		"response_format": map[string]string{"type": "json_object"},
	}
	if effort := strings.ToLower(strings.TrimSpace(e.ReasoningEffort)); effort != "" {
		payload["reasoning_effort"] = effort
	}
	if supportsZeroTemperature(e.Model) && (payload["reasoning_effort"] == nil || payload["reasoning_effort"] == "none") {
		payload["temperature"] = 0
	}

	respBytes, err := e.postChatCompletion(ctx, payload)
	for retry := 0; err != nil && retry < 3; retry++ {
		changed := false
		if payload["temperature"] != nil && isUnsupportedTemperatureErr(err) {
			delete(payload, "temperature")
			changed = true
		}
		if payload["reasoning_effort"] != nil && isUnsupportedReasoningErr(err) {
			delete(payload, "reasoning_effort")
			changed = true
		}
		if payload["response_format"] != nil && isUnsupportedResponseFormatErr(err) {
			delete(payload, "response_format")
			changed = true
		}
		if !changed {
			break
		}
		respBytes, err = e.postChatCompletion(ctx, payload)
	}
	if err != nil {
		return plugin.ExtractionResult{}, err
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

	estCost := estimateTokenCost("openai_compat", e.BaseURL, e.Model, completion.Usage.PromptTokens, completion.Usage.CompletionTokens)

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

func buildUserContent(ctx context.Context, doc plugin.RawDocument) (any, error) {
	prepared, err := PrepareDocumentForModel(ctx, doc)
	if err != nil {
		return nil, err
	}
	if prepared.Kind == "image" {
		dataURL := fmt.Sprintf("data:%s;base64,%s", prepared.ContentType, base64.StdEncoding.EncodeToString(prepared.Bytes))
		return []map[string]any{
			{"type": "text", "text": fmt.Sprintf("Extract all schema fields from image %q (%s).", doc.Filename, prepared.FormatLabel)},
			{"type": "image_url", "image_url": map[string]string{"url": dataURL}},
		}, nil
	}
	if prepared.Kind == "pdf" {
		totalPages := countPDFPages(ctx, prepared.Bytes)
		if pageURLs, err := rasterizePDFWithPoppler(ctx, prepared.Bytes); err == nil && len(pageURLs) > 0 {
			parts := make([]map[string]any, 0, len(pageURLs)+2)
			intro := fmt.Sprintf("Extract all schema fields from the %d rasterized PDF page(s) of %q.", len(pageURLs), doc.Filename)
			if totalPages > len(pageURLs) {
				intro = fmt.Sprintf("Extract all schema fields from PDF %q (%d total pages; first %d pages rasterized below).", doc.Filename, totalPages, len(pageURLs))
			}
			parts = append(parts, map[string]any{
				"type": "text",
				"text": intro,
			})
			for _, u := range pageURLs {
				parts = append(parts, map[string]any{
					"type":      "image_url",
					"image_url": map[string]string{"url": u},
				})
			}
			if totalPages > len(pageURLs) {
				if extraText := extractPDFText(prepared.Bytes); extraText != "" {
					parts = append(parts, map[string]any{
						"type": "text",
						"text": WrapUntrustedDocument(doc.Filename, "PDF remaining pages text", truncateUTF8(extraText, maxConvertedTextBytes)),
					})
				}
			}
			return parts, nil
		}
		if text := extractPDFText(prepared.Bytes); text != "" {
			return WrapUntrustedDocument(doc.Filename, "PDF text stream", text), nil
		}
		return nil, fmt.Errorf("scanned PDF %q has no selectable text and pdftoppm is unavailable; install poppler-utils or use Gemini/Anthropic", doc.Filename)
	}
	return WrapUntrustedDocument(doc.Filename, prepared.FormatLabel, prepared.Text), nil
}

func (e *OpenAICompatExtractor) postChatCompletion(ctx context.Context, payload map[string]any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	endpoint := e.BaseURL + "/chat/completions"
	return doJSONWithRetry(ctx, e.Client, "openai_compat", e.APIKey, func(rCtx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(rCtx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if e.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+e.APIKey)
			if strings.Contains(strings.ToLower(endpoint), ".azure.com") {
				req.Header.Set("api-key", e.APIKey)
			}
		}
		return req, nil
	})
}

// supportsZeroTemperature returns false for reasoning/thinking and fixed-temperature model families
// (OpenAI GPT-5+/GPT-6+/o1/o3/o4, DeepSeek Reasoner/R1, Qwen3/Qwen4/QwQ, Kimi K2/K3, GLM-5, MiniMax)
// that either reject temperature=0 (e.g. strict (0, 1] range) or loop greedily during thinking.
func supportsZeroTemperature(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if idx := strings.LastIndex(m, "/"); idx >= 0 {
		m = m[idx+1:]
	}
	for _, prefix := range []string{
		"gpt-5", "gpt-6", "gpt-7",
		"o1", "o3", "o4",
		"deepseek-reasoner", "deepseek-r1",
		"qwen3", "qwen4", "qwq",
		"kimi-k2", "kimi-k3",
		"glm-5",
		"minimax-",
	} {
		if strings.HasPrefix(m, prefix) {
			return false
		}
	}
	return true
}

func isUnsupportedTemperatureErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "temperature") {
		return false
	}
	return strings.Contains(msg, "http 400") ||
		strings.Contains(msg, "http 422") ||
		strings.Contains(msg, "status 400") ||
		strings.Contains(msg, "status 422") ||
		strings.Contains(msg, "unsupported") ||
		strings.Contains(msg, "does not support") ||
		strings.Contains(msg, "not support") ||
		strings.Contains(msg, "invalid") ||
		strings.Contains(msg, "fixed") ||
		strings.Contains(msg, "only 1") ||
		strings.Contains(msg, "must be 1") ||
		strings.Contains(msg, "out of range") ||
		strings.Contains(msg, "greater than 0") ||
		strings.Contains(msg, "not allowed")
}

func isUnsupportedResponseFormatErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "response_format") && !strings.Contains(msg, "json_object") {
		return false
	}
	return strings.Contains(msg, "http 400") ||
		strings.Contains(msg, "http 422") ||
		strings.Contains(msg, "status 400") ||
		strings.Contains(msg, "status 422") ||
		strings.Contains(msg, "unsupported") ||
		strings.Contains(msg, "does not support") ||
		strings.Contains(msg, "not support") ||
		strings.Contains(msg, "invalid") ||
		strings.Contains(msg, "unknown") ||
		strings.Contains(msg, "unrecognized") ||
		strings.Contains(msg, "not allowed")
}
