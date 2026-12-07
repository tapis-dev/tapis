package plugin

import "context"

// RawDocument represents an ingested file or message entering a Tapis pipeline.
type RawDocument struct {
	ID          string
	Pipeline    string
	Filename    string
	ContentType string
	SHA256      string
	BlobPath    string
	Bytes       []byte
	SourceMeta  map[string]string
}

// BoundingBox stores normalized coordinates (0.0 to 1.0) on a page for visual UI highlighting.
type BoundingBox struct {
	Page   int     `json:"page"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// CorrectionHint is a historical human correction injected into future extractions
// for the same vendor fingerprint (the Vendor Correction Flywheel).
type CorrectionHint struct {
	VendorKey   string         `json:"vendor_key"`
	Field       string         `json:"field"`
	BeforeValue any            `json:"before_value"`
	AfterValue  any            `json:"after_value"`
	Note        string         `json:"note,omitempty"`
	BeforeJSON  map[string]any `json:"before_json,omitempty"`
	AfterJSON   map[string]any `json:"after_json,omitempty"`
}

// ExtractionResult captures the structured output of an ExtractorPlugin.
type ExtractionResult struct {
	Model          string                 `json:"model"`
	Data           map[string]any         `json:"data"`
	Confidences    map[string]float64     `json:"confidences"`
	BoundingBoxes  map[string]BoundingBox `json:"bounding_boxes,omitempty"`
	MinConfidence  float64                `json:"min_confidence"`
	TokenCostUSD   float64                `json:"token_cost_usd"`
	LatencyMS      int64                  `json:"latency_ms"`
}

// ValidationError describes a deterministic rule failure or schema violation.
type ValidationError struct {
	Rule    string `json:"rule"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// DeliveryResult describes the outcome of writing a validated record to a SinkPlugin.
type DeliveryResult struct {
	SinkType       string `json:"sink_type"`
	IdempotencyKey string `json:"idempotency_key"`
	StatusCode     int    `json:"status_code"`
	Detail         string `json:"detail,omitempty"`
}

// SourcePlugin watches an external channel and emits RawDocuments into the engine.
type SourcePlugin interface {
	Name() string
	Watch(ctx context.Context, emit func(RawDocument) error) error
}

// ExtractorPlugin converts a RawDocument into typed fields using an LLM, VLM, or OCR parser.
type ExtractorPlugin interface {
	Name() string
	Extract(ctx context.Context, doc RawDocument, schema map[string]any, hints []CorrectionHint) (ExtractionResult, error)
}

// ValidatorPlugin runs deterministic business or compliance checks against extracted data.
type ValidatorPlugin interface {
	Name() string
	Validate(ctx context.Context, data map[string]any) []ValidationError
}

// SinkPlugin delivers verified records idempotently to a downstream database or webhook.
type SinkPlugin interface {
	Name() string
	Deliver(ctx context.Context, idempotencyKey string, data map[string]any) (DeliveryResult, error)
}
