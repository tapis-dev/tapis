package engine

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/normalizer"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/validator"
)

const utcTimestampFormat = "2006-01-02T15:04:05.000000000Z"

// DryRunResult returns the complete in-memory simulation output for YAML Studio debugging
// without mutating SQLite or triggering external Sink deliveries.
type DryRunResult struct {
	Pipeline         string                   `json:"pipeline"`
	Model            string                   `json:"model"`
	Filename         string                   `json:"filename"`
	ExtractedData    map[string]any           `json:"extracted_data"`
	NormalizedData   map[string]any           `json:"normalized_data"`
	QRCodes          []string                 `json:"qr_codes,omitempty"`
	Confidences      map[string]float64       `json:"confidences"`
	MinConfidence    float64                  `json:"min_confidence"`
	ValidationErrors []plugin.ValidationError `json:"validation_errors"`
	ReviewTriggers   []plugin.ValidationError `json:"review_triggers"`
	WouldAutoApprove bool                     `json:"would_auto_approve"`
	LatencyMS        int64                    `json:"latency_ms"`
}

// DryRun parses a candidate YAML definition and runs extraction, QR decoding, normalizers,
// deterministic/CEL/webhook validators, and review triggers entirely in memory.
func (e *Engine) DryRun(ctx context.Context, rawYAML, filename, contentType string, rawBytes []byte, useSample bool) (*DryRunResult, error) {
	return e.DryRunWithOptions(ctx, rawYAML, filename, contentType, rawBytes, useSample, false)
}

// DryRunWithOptions runs an in-memory pipeline simulation with optional outbound webhook disabling
// (used by MCP --read-only mode so untrusted YAML cannot exfiltrate local files via webhook validators).
func (e *Engine) DryRunWithOptions(ctx context.Context, rawYAML, filename, contentType string, rawBytes []byte, useSample, disableWebhooks bool) (*DryRunResult, error) {
	cfg, err := pipeline.Parse([]byte(rawYAML))
	if err != nil {
		return nil, err
	}
	if disableWebhooks {
		if strings.TrimSpace(cfg.Extractor.BaseURL) != "" || strings.TrimSpace(cfg.Extractor.APIKeyEnv) != "" {
			return nil, fmt.Errorf("read-only dry-run blocks custom extractor.base_url and extractor.api_key_env overrides")
		}
	}
	if ForceLocalOnly() {
		cfg.Compliance.LocalOnly = true
	} else {
		// Mirror workspace-wide local_only lock when every registered pipeline enforces local_only.
		registered := e.ListPipelines()
		if len(registered) > 0 {
			allLocal := true
			for _, p := range registered {
				if !p.Compliance.LocalOnly {
					allLocal = false
					break
				}
			}
			if allLocal {
				cfg.Compliance.LocalOnly = true
			}
		}
	}
	if useSample || len(rawBytes) == 0 {
		dateStr := time.Now().UTC().Format("2006-01-02")
		filename = "dryrun_sample.svg"
		contentType = "image/svg+xml"
		rawBytes = extractor.RenderSampleInvoiceSVG("INV-DRYRUN-001", dateStr, true)
	}
	if filename == "" {
		filename = "dryrun_upload.bin"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	extPlugin, resolvedModel, err := e.SelectExtractorChecked(ctx, cfg, "", "")
	if err != nil {
		return nil, err
	}
	if err := e.CheckMonthlyCap(ctx, extPlugin); err != nil {
		return nil, err
	}

	start := time.Now()
	res, err := extPlugin.Extract(ctx, plugin.RawDocument{
		Filename:    filename,
		ContentType: contentType,
		Bytes:       rawBytes,
	}, cfg.SchemaAsMap(), nil)
	if err != nil {
		return nil, fmt.Errorf("dry-run extract: %w", err)
	}
	if res.TokenCostUSD > 0 {
		_ = e.store.RecordUsage(ctx, store.UsageRecord{
			Source:       "dry_run",
			PipelineName: cfg.Pipeline,
			Model:        firstNonEmpty(res.Model, resolvedModel),
			TokenCostUSD: res.TokenCostUSD,
		})
	}

	qrCodes := extractor.DecodeQRCodes(ctx, contentType, rawBytes)
	rawData := cloneMap(res.Data)
	normData := normalizer.Apply(cfg, rawData)
	if len(qrCodes) > 0 {
		normData["_qr_codes"] = qrCodes
		normData["_qr_first"] = qrCodes[0]
	}

	lookup := func(targetPipe, matchField, matchVal string) (map[string]any, bool, error) {
		return e.store.LookupApprovedField(ctx, targetPipe, matchField, matchVal)
	}
	valErrs := validator.EvaluateWithOptions(ctx, cfg, normData, validator.Options{
		Lookup:          lookup,
		DisableWebhooks: disableWebhooks,
	})
	triggers := validator.EvaluateReviewTriggers(cfg, normData)

	secFlags := extractor.ScanPromptInjection(filename, contentType, rawBytes, "")
	if valFlags := extractor.ScanExtractedValues(normData); len(valFlags) > 0 {
		secFlags = append(secFlags, valFlags...)
	}
	if len(secFlags) > 0 {
		codes := make([]string, 0, len(secFlags))
		for _, sf := range secFlags {
			codes = append(codes, sf.Code)
			msg := sf.Message
			if sf.Evidence != "" {
				msg = fmt.Sprintf("%s (matched: %q)", sf.Message, sf.Evidence)
			}
			valErrs = append(valErrs, plugin.ValidationError{
				Rule:    "prompt_injection_guard",
				Field:   "_security_flags",
				Message: msg,
			})
		}
		normData["_security_flags"] = codes
	}

	wouldAuto := len(valErrs) == 0 && len(triggers) == 0 && res.MinConfidence >= cfg.Routing.MinConfidence
	return &DryRunResult{
		Pipeline:         cfg.Pipeline,
		Model:            firstNonEmpty(res.Model, resolvedModel),
		Filename:         filename,
		ExtractedData:    MaskPII(cfg, rawData),
		NormalizedData:   MaskPII(cfg, normData),
		QRCodes:          qrCodes,
		Confidences:      res.Confidences,
		MinConfidence:    res.MinConfidence,
		ValidationErrors: valErrs,
		ReviewTriggers:   triggers,
		WouldAutoApprove: wouldAuto,
		LatencyMS:        time.Since(start).Milliseconds(),
	}, nil
}

// PurgeExpiredBlobs enforces compliance.retention_days across all registered pipelines
// by deleting expired raw files on disk while keeping structured audit rows intact.
func (e *Engine) PurgeExpiredBlobs(ctx context.Context) (int, error) {
	purged := 0
	var firstErr error
	for _, cfg := range e.ListPipelines() {
		if cfg.Compliance.RetentionDays <= 0 {
			continue
		}
		cutoff := time.Now().UTC().AddDate(0, 0, -cfg.Compliance.RetentionDays).Format(utcTimestampFormat)
		for batch := 0; batch < 100; batch++ {
			docs, err := e.store.ListExpiredBlobDocuments(ctx, cfg.Pipeline, cutoff)
			if err != nil {
				return purged, err
			}
			if len(docs) == 0 {
				break
			}
			batchPurged := 0
			for _, doc := range docs {
				if strings.TrimSpace(doc.BlobPath) != "" {
					if err := e.blobs.Delete(ctx, doc.BlobPath); err != nil {
						slog.Warn("purge_expired_blob_failed", "doc_id", doc.ID, "path", doc.BlobPath, "error", err)
						if firstErr == nil {
							firstErr = err
						}
						continue
					}
				}
				if err := e.store.ClearDocumentBlobPath(ctx, doc.ID); err == nil {
					purged++
					batchPurged++
				}
			}
			if len(docs) < 500 || batchPurged == 0 {
				break
			}
		}
	}
	return purged, firstErr
}

// MaskPII returns a copy of data with compliance.pii_fields masked safely for Unicode/CJK strings,
// including nested objects and array rows (e.g. employees[], line_items[]).
func MaskPII(cfg *pipeline.Config, data map[string]any) map[string]any {
	if cfg == nil || len(cfg.Compliance.PIIFields) == 0 || len(data) == 0 {
		return data
	}
	piiSet := make(map[string]bool, len(cfg.Compliance.PIIFields))
	for _, f := range cfg.Compliance.PIIFields {
		piiSet[f] = true
	}
	return maskPIIMap(data, piiSet)
}

func maskPIIMap(in map[string]any, piiSet map[string]bool) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if piiSet[k] && v != nil {
			out[k] = maskPIIValue(v)
			continue
		}
		switch sub := v.(type) {
		case map[string]any:
			out[k] = maskPIIMap(sub, piiSet)
		case []any:
			arr := make([]any, len(sub))
			for i, item := range sub {
				if m, ok := item.(map[string]any); ok {
					arr[i] = maskPIIMap(m, piiSet)
				} else {
					arr[i] = item
				}
			}
			out[k] = arr
		default:
			out[k] = v
		}
	}
	return out
}

func maskPIIValue(v any) string {
	runes := []rune(strings.TrimSpace(fmt.Sprint(v)))
	if len(runes) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(runes)-4) + string(runes[len(runes)-4:])
}

func isLoopbackURL(rawURL string) bool {
	return netguard.IsLoopbackURL(rawURL)
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
