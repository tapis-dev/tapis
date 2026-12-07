package engine

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/normalizer"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/validator"
)

// DryRunResult returns the complete in-memory simulation output for YAML Studio debugging
// without mutating SQLite or triggering external Sink deliveries.
type DryRunResult struct {
	Pipeline         string                      `json:"pipeline"`
	Model            string                      `json:"model"`
	Filename         string                      `json:"filename"`
	ExtractedData    map[string]any              `json:"extracted_data"`
	NormalizedData   map[string]any              `json:"normalized_data"`
	QRCodes          []string                    `json:"qr_codes,omitempty"`
	Confidences      map[string]float64          `json:"confidences"`
	MinConfidence    float64                     `json:"min_confidence"`
	ValidationErrors []plugin.ValidationError    `json:"validation_errors"`
	ReviewTriggers   []plugin.ValidationError    `json:"review_triggers"`
	WouldAutoApprove bool                        `json:"would_auto_approve"`
	LatencyMS        int64                       `json:"latency_ms"`
}

// DryRun parses a candidate YAML definition and runs extraction, QR decoding, normalizers,
// deterministic/CEL/webhook validators, and review triggers entirely in memory.
func (e *Engine) DryRun(ctx context.Context, rawYAML, filename, contentType string, rawBytes []byte, useSample bool) (*DryRunResult, error) {
	cfg, err := pipeline.Parse([]byte(rawYAML))
	if err != nil {
		return nil, err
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

	extPlugin, resolvedModel, err := e.selectExtractorChecked(ctx, cfg, "", "")
	if err != nil {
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
	valErrs := validator.EvaluateWithOptions(ctx, cfg, normData, validator.Options{Lookup: lookup})
	triggers := validator.EvaluateReviewTriggers(cfg, normData)

	wouldAuto := len(valErrs) == 0 && len(triggers) == 0 && res.MinConfidence >= cfg.Routing.MinConfidence
	return &DryRunResult{
		Pipeline:         cfg.Pipeline,
		Model:            firstNonEmpty(res.Model, resolvedModel),
		Filename:         filename,
		ExtractedData:    rawData,
		NormalizedData:   normData,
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
	for _, cfg := range e.ListPipelines() {
		if cfg.Compliance.RetentionDays <= 0 {
			continue
		}
		cutoff := time.Now().UTC().AddDate(0, 0, -cfg.Compliance.RetentionDays).Format(time.RFC3339Nano)
		docs, err := e.store.ListExpiredBlobDocuments(ctx, cfg.Pipeline, cutoff)
		if err != nil {
			return purged, err
		}
		for _, doc := range docs {
			if strings.TrimSpace(doc.BlobPath) != "" {
				_ = os.Remove(doc.BlobPath)
			}
			if err := e.store.ClearDocumentBlobPath(ctx, doc.ID); err == nil {
				purged++
			}
		}
	}
	return purged, nil
}

// MaskPII returns a shallow copy of data with compliance.pii_fields masked for logs/previews.
func MaskPII(cfg *pipeline.Config, data map[string]any) map[string]any {
	if cfg == nil || len(cfg.Compliance.PIIFields) == 0 || len(data) == 0 {
		return data
	}
	out := cloneMap(data)
	for _, field := range cfg.Compliance.PIIFields {
		if v, ok := out[field]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if len(s) <= 4 {
				out[field] = "****"
			} else {
				out[field] = strings.Repeat("*", len(s)-4) + s[len(s)-4:]
			}
		}
	}
	return out
}

func isLoopbackURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
