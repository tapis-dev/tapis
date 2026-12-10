package sink

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/pathguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
)

// NewFromConfig builds a SinkPlugin from a pipeline SinkConfig.
func NewFromConfig(pipelineName string, cfg pipeline.SinkConfig) (plugin.SinkPlugin, error) {
	switch cfg.Type {
	case "jsonl":
		return NewJSONL(cfg.Path), nil
	case "csv":
		return NewCSV(cfg.Path, cfg.Columns), nil
	case "csv_flat":
		return NewCSVFlat(cfg.Path, cfg.ChildArrayField, cfg.Columns), nil
	case "webhook":
		secret := ""
		if cfg.SecretEnv != "" {
			var err error
			secret, err = pathguard.ResolveSecretEnv(cfg.SecretEnv)
			if err != nil {
				return nil, fmt.Errorf("webhook sink secret_env: %w", err)
			}
		}
		return NewWebhook(cfg.URL, cfg.Headers, secret), nil
	case "postgres":
		return NewPostgresFromConfig(pipelineName, cfg)
	case "mysql":
		return NewMySQLFromConfig(pipelineName, cfg)
	case "mssql":
		return NewMSSQLFromConfig(pipelineName, cfg)
	default:
		return nil, fmt.Errorf("unsupported sink type %q", cfg.Type)
	}
}

// JSONLSink appends idempotent JSON Lines records to a local file.
type JSONLSink struct {
	Path string
}

func NewJSONL(path string) *JSONLSink {
	return &JSONLSink{Path: path}
}

func (s *JSONLSink) Name() string { return "jsonl" }

func (s *JSONLSink) Deliver(_ context.Context, idempotencyKey string, data map[string]any) (plugin.DeliveryResult, error) {
	unlock := lockSinkPath(s.Path)
	defer unlock()

	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return plugin.DeliveryResult{}, fmt.Errorf("mkdir sink dir: %w", err)
	}

	// Idempotent check: skip duplicate write if idempotency_key already exists in file.
	existing, err := s.hasKey(idempotencyKey)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return plugin.DeliveryResult{}, fmt.Errorf("scan jsonl idempotency: %w", err)
	}
	if existing {
		return plugin.DeliveryResult{
			SinkType:       s.Name(),
			IdempotencyKey: idempotencyKey,
			StatusCode:     200,
			Detail:         "already delivered (idempotent no-op)",
		}, nil
	}

	f, err := os.OpenFile(s.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return plugin.DeliveryResult{}, err
	}
	defer f.Close()

	envelope := map[string]any{
		"idempotency_key": idempotencyKey,
		"delivered_at":    time.Now().UTC().Format(time.RFC3339),
		"data":            data,
	}
	line, err := json.Marshal(envelope)
	if err != nil {
		return plugin.DeliveryResult{}, err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return plugin.DeliveryResult{}, err
	}
	return plugin.DeliveryResult{
		SinkType:       s.Name(),
		IdempotencyKey: idempotencyKey,
		StatusCode:     200,
		Detail:         "appended to " + s.Path,
	}, nil
}

func (s *JSONLSink) hasKey(key string) (bool, error) {
	f, err := os.Open(s.Path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	// Use bufio.Reader.ReadBytes instead of bufio.Scanner so lines exceeding 16 MiB
	// never wedge future deliveries with bufio.ErrTooLong.
	r := bufio.NewReaderSize(f, 64*1024)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var row struct {
				IdempotencyKey string `json:"idempotency_key"`
			}
			if json.Unmarshal(line, &row) == nil && row.IdempotencyKey == key {
				return true, nil
			}
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
}

// marshalJSONStripNUL removes actual NUL bytes (0x00) from strings before JSON marshaling
// so PostgreSQL JSONB never rejects NUL characters AND literal "\u0000" text in documents
// is preserved as valid JSON without corrupting escape sequences.
func marshalJSONStripNUL(v any) (string, error) {
	cleaned := stripNULValue(v)
	b, err := json.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func stripNULValue(v any) any {
	switch val := v.(type) {
	case string:
		if strings.ContainsRune(val, '\x00') {
			return strings.ReplaceAll(val, "\x00", "")
		}
		return val
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[strings.ReplaceAll(k, "\x00", "")] = stripNULValue(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = stripNULValue(item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(val))
		for i, item := range val {
			m := make(map[string]any, len(item))
			for k, mv := range item {
				m[strings.ReplaceAll(k, "\x00", "")] = stripNULValue(mv)
			}
			out[i] = m
		}
		return out
	default:
		return v
	}
}

// WebhookSink delivers validated records via HTTP POST with Idempotency-Key
// and optional HMAC-SHA256 signing (X-Tapis-Signature).
type WebhookSink struct {
	URL     string
	Headers map[string]string
	Secret  string
	Client  *http.Client
}

func NewWebhook(url string, headers map[string]string, secret ...string) *WebhookSink {
	sec := ""
	if len(secret) > 0 {
		sec = secret[0]
	}
	return &WebhookSink{
		URL:     url,
		Headers: headers,
		Secret:  sec,
		Client:  netguard.SafeHTTPClient(20 * time.Second),
	}
}

func (w *WebhookSink) Name() string { return "webhook" }

func (w *WebhookSink) Deliver(ctx context.Context, idempotencyKey string, data map[string]any) (plugin.DeliveryResult, error) {
	body, err := json.Marshal(map[string]any{
		"idempotency_key": idempotencyKey,
		"delivered_at":    time.Now().UTC().Format(time.RFC3339),
		"data":            data,
	})
	if err != nil {
		return plugin.DeliveryResult{}, err
	}
	const maxAttempts = 3
	var lastRes plugin.DeliveryResult
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
		if err != nil {
			return plugin.DeliveryResult{}, err
		}
		for k, v := range w.Headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", idempotencyKey)
		req.Header.Set("X-Tapis-Idempotency-Key", idempotencyKey)
		if w.Secret != "" {
			mac := hmac.New(sha256.New, []byte(w.Secret))
			_, _ = mac.Write(body)
			req.Header.Set("X-Tapis-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
		resp, err := w.Client.Do(req)
		if err != nil {
			lastErr = err
			if attempt < maxAttempts {
				select {
				case <-ctx.Done():
					return plugin.DeliveryResult{}, ctx.Err()
				case <-time.After(time.Duration(attempt*attempt) * 200 * time.Millisecond):
					continue
				}
			}
			return plugin.DeliveryResult{}, err
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		res := plugin.DeliveryResult{
			SinkType:       w.Name(),
			IdempotencyKey: idempotencyKey,
			StatusCode:     resp.StatusCode,
			Detail:         string(respBody),
		}
		if resp.StatusCode < 300 {
			return res, nil
		}
		lastRes = res
		lastErr = fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
		// Retry only on transient rate-limit (429) or 5xx server failures.
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		if retryable && attempt < maxAttempts {
			select {
			case <-ctx.Done():
				return lastRes, ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 200 * time.Millisecond):
				continue
			}
		}
		return lastRes, lastErr
	}
	return lastRes, lastErr
}
