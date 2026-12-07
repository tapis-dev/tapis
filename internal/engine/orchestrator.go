package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/sink"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/validator"
)

// Options configures the Tapis orchestrator runtime.
type Options struct {
	DataDir  string
	APIBase  string
	APIKey   string
	APIModel string
}

// DocumentDetail bundles a document with its latest extraction and pipeline schema.
type DocumentDetail struct {
	Document   *store.DocumentRecord   `json:"document"`
	Extraction *store.ExtractionRecord `json:"extraction,omitempty"`
	Pipeline   *pipeline.Config        `json:"pipeline,omitempty"`
	Deduplicated bool                  `json:"deduplicated,omitempty"`
}

// Engine coordinates ingestion, extraction, deterministic validation, HITL review,
// vendor correction memory, and idempotent delivery.
type Engine struct {
	store     *store.Store
	opts      Options
	mu        sync.RWMutex
	pipelines map[string]*pipeline.Config
}

func New(st *store.Store, opts Options) *Engine {
	if strings.TrimSpace(opts.DataDir) == "" {
		opts.DataDir = "./data"
	}
	return &Engine{
		store:     st,
		opts:      opts,
		pipelines: make(map[string]*pipeline.Config),
	}
}

func (e *Engine) RegisterPipeline(ctx context.Context, cfg *pipeline.Config) error {
	if err := e.store.UpsertPipeline(ctx, store.PipelineRecord{
		Name:        cfg.Pipeline,
		Version:     cfg.Version,
		Description: cfg.Description,
		ConfigYAML:  cfg.RawYAML,
		Enabled:     true,
	}); err != nil {
		return err
	}
	e.mu.Lock()
	e.pipelines[cfg.Pipeline] = cfg
	e.mu.Unlock()
	return nil
}

func (e *Engine) GetPipeline(name string) (*pipeline.Config, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	cfg, ok := e.pipelines[name]
	return cfg, ok
}

func (e *Engine) ListPipelines() []*pipeline.Config {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]*pipeline.Config, 0, len(e.pipelines))
	for _, p := range e.pipelines {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pipeline < out[j].Pipeline })
	return out
}

func (e *Engine) selectExtractor(cfg *pipeline.Config, overrideModel string) plugin.ExtractorPlugin {
	model := cfg.Extractor.Model
	if strings.TrimSpace(overrideModel) != "" {
		model = overrideModel
	} else if strings.TrimSpace(e.opts.APIModel) != "" {
		model = e.opts.APIModel
	}

	switch cfg.Extractor.Provider {
	case "demo":
		return extractor.NewDemo()
	case "openai_compat":
		return extractor.NewOpenAICompat(e.opts.APIBase, e.opts.APIKey, model)
	default: // "auto"
		if strings.TrimSpace(e.opts.APIKey) != "" {
			return extractor.NewOpenAICompat(e.opts.APIBase, e.opts.APIKey, model)
		}
		return extractor.NewDemo()
	}
}

// Ingest stores a raw document, deduplicates by SHA-256, runs extraction + deterministic
// validation, and either auto-delivers or routes into the HITL review queue.
func (e *Engine) Ingest(ctx context.Context, pipelineName, filename, contentType string, raw []byte, sourceMeta map[string]string) (*DocumentDetail, error) {
	cfg, ok := e.GetPipeline(pipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not found", pipelineName)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty document payload")
	}
	if strings.TrimSpace(filename) == "" {
		filename = "document.bin"
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}

	sum := sha256.Sum256(raw)
	hashHex := hex.EncodeToString(sum[:])

	// 1. Exact file SHA-256 deduplication.
	if existing, err := e.store.FindDocumentBySHA256(ctx, pipelineName, hashHex); err == nil {
		ext, _ := e.store.GetLatestExtraction(ctx, existing.ID)
		return &DocumentDetail{
			Document:     existing,
			Extraction:   ext,
			Pipeline:     cfg,
			Deduplicated: true,
		}, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	docID := newID("doc")
	blobDir := filepath.Join(e.opts.DataDir, "blobs", pipelineName)
	if err := os.MkdirAll(blobDir, 0o755); err != nil {
		return nil, fmt.Errorf("create blob dir: %w", err)
	}
	extName := filepath.Ext(filename)
	blobPath := filepath.Join(blobDir, docID+extName)
	if err := os.WriteFile(blobPath, raw, 0o644); err != nil {
		return nil, fmt.Errorf("write blob: %w", err)
	}

	doc := store.DocumentRecord{
		ID:           docID,
		PipelineName: pipelineName,
		SHA256:       hashHex,
		Filename:     filename,
		ContentType:  contentType,
		BlobPath:     blobPath,
		SourceMeta:   sourceMeta,
		Status:       store.StatusIngested,
	}
	if err := e.store.CreateDocument(ctx, doc); err != nil {
		return nil, err
	}

	return e.processExtraction(ctx, cfg, &doc, raw, 1, "")
}

func (e *Engine) processExtraction(ctx context.Context, cfg *pipeline.Config, doc *store.DocumentRecord, raw []byte, attempt int, overrideModel string) (*DocumentDetail, error) {
	_ = e.store.UpdateDocumentState(ctx, doc.ID, store.StatusExtracting, doc.VendorKey, doc.IdempotencyKey, doc.FinalData, "")

	// Load historical vendor corrections (Vendor Correction Flywheel).
	var hints []plugin.CorrectionHint
	if cfg.Extractor.UseVendorMemory {
		hints, _ = e.store.ListVendorHints(ctx, cfg.Pipeline, doc.VendorKey, 3)
	}

	extPlugin := e.selectExtractor(cfg, overrideModel)
	res, err := extPlugin.Extract(ctx, plugin.RawDocument{
		ID:          doc.ID,
		Pipeline:    cfg.Pipeline,
		Filename:    doc.Filename,
		ContentType: doc.ContentType,
		SHA256:      doc.SHA256,
		BlobPath:    doc.BlobPath,
		Bytes:       raw,
		SourceMeta:  doc.SourceMeta,
	}, cfg.SchemaAsMap(), hints)
	if err != nil {
		return nil, fmt.Errorf("extract %s: %w", doc.ID, err)
	}

	vendorKey := deriveVendorKey(res.Data)
	idemKey := cfg.RenderIdempotencyKey(res.Data, doc.ID)

	// Run deterministic validators.
	valErrs := validator.Evaluate(cfg, res.Data)

	// Check business-key duplicate across non-rejected documents.
	if dup, err := e.store.HasOtherDocumentWithIdempotencyKey(ctx, cfg.Pipeline, idemKey, doc.ID); err == nil && dup {
		valErrs = append(valErrs, plugin.ValidationError{
			Rule:    "duplicate_business_key",
			Field:   "invoice_no",
			Message: fmt.Sprintf("Duplicate business key %q already exists in this pipeline", idemKey),
		})
	}

	extRec := store.ExtractionRecord{
		ID:               newID("ext"),
		DocumentID:       doc.ID,
		Attempt:          attempt,
		Model:            res.Model,
		Data:             res.Data,
		Confidences:      res.Confidences,
		BoundingBoxes:    res.BoundingBoxes,
		ValidationErrors: valErrs,
		MinConfidence:    res.MinConfidence,
		TokenCostUSD:     res.TokenCostUSD,
		LatencyMS:        res.LatencyMS,
	}
	if err := e.store.SaveExtraction(ctx, extRec); err != nil {
		return nil, err
	}

	autoApprove := len(valErrs) == 0 && res.MinConfidence >= cfg.Routing.MinConfidence
	if !autoApprove {
		if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusNeedsReview, vendorKey, idemKey, res.Data, ""); err != nil {
			return nil, err
		}
		updated, _ := e.store.GetDocument(ctx, doc.ID)
		return &DocumentDetail{Document: updated, Extraction: &extRec, Pipeline: cfg}, nil
	}

	if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusApprovedAuto, vendorKey, idemKey, res.Data, ""); err != nil {
		return nil, err
	}
	return e.deliver(ctx, cfg, doc.ID, vendorKey, idemKey, res.Data, &extRec)
}

// ApproveHuman applies human edits, records Vendor Correction Memory when fields changed,
// re-checks deterministic rules, and idempotently delivers the record to the Sink.
func (e *Engine) ApproveHuman(ctx context.Context, docID string, editedData map[string]any, note, reviewer string, force bool) (*DocumentDetail, error) {
	doc, err := e.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	cfg, ok := e.GetPipeline(doc.PipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not registered", doc.PipelineName)
	}
	latestExt, _ := e.store.GetLatestExtraction(ctx, docID)

	if editedData == nil {
		editedData = doc.FinalData
	}
	valErrs := validator.Evaluate(cfg, editedData)
	if len(valErrs) > 0 && !force {
		return nil, &ValidationFailedError{Errors: valErrs}
	}

	vendorKey := deriveVendorKey(editedData)
	idemKey := cfg.RenderIdempotencyKey(editedData, doc.ID)

	// Record Vendor Correction Flywheel if human modified extracted fields.
	var beforeData map[string]any
	if latestExt != nil {
		beforeData = latestExt.Data
	} else {
		beforeData = doc.FinalData
	}
	diffFields := computeDiffFields(beforeData, editedData)
	if len(diffFields) > 0 || strings.TrimSpace(note) != "" {
		if strings.TrimSpace(reviewer) == "" {
			reviewer = "human"
		}
		_ = e.store.SaveCorrection(ctx, store.CorrectionRecord{
			ID:           newID("cor"),
			PipelineName: doc.PipelineName,
			VendorKey:    vendorKey,
			DocumentID:   doc.ID,
			BeforeData:   beforeData,
			AfterData:    editedData,
			DiffFields:   diffFields,
			Note:         note,
			Reviewer:     reviewer,
		})
	}

	if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusApprovedHuman, vendorKey, idemKey, editedData, ""); err != nil {
		return nil, err
	}
	return e.deliver(ctx, cfg, doc.ID, vendorKey, idemKey, editedData, latestExt)
}

// RejectDocument marks a document as rejected with an audit reason.
func (e *Engine) RejectDocument(ctx context.Context, docID, reason string) (*DocumentDetail, error) {
	doc, err := e.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "rejected during human review"
	}
	if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusRejected, doc.VendorKey, doc.IdempotencyKey, doc.FinalData, reason); err != nil {
		return nil, err
	}
	updated, _ := e.store.GetDocument(ctx, docID)
	ext, _ := e.store.GetLatestExtraction(ctx, docID)
	cfg, _ := e.GetPipeline(doc.PipelineName)
	return &DocumentDetail{Document: updated, Extraction: ext, Pipeline: cfg}, nil
}

// Reextract re-runs extraction on an existing document (optionally using a stronger fallback model).
func (e *Engine) Reextract(ctx context.Context, docID, overrideModel string) (*DocumentDetail, error) {
	doc, err := e.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	cfg, ok := e.GetPipeline(doc.PipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not registered", doc.PipelineName)
	}
	raw, err := os.ReadFile(doc.BlobPath)
	if err != nil {
		return nil, fmt.Errorf("read stored blob: %w", err)
	}
	attempt := 1
	if prev, err := e.store.GetLatestExtraction(ctx, docID); err == nil {
		attempt = prev.Attempt + 1
	}
	if strings.TrimSpace(overrideModel) == "" && strings.TrimSpace(cfg.Extractor.FallbackModel) != "" {
		overrideModel = cfg.Extractor.FallbackModel
	}
	return e.processExtraction(ctx, cfg, doc, raw, attempt, overrideModel)
}

// LoadSampleInvoice generates and ingests a realistic sample invoice SVG so first-time
// users can experience the full HITL review + Vendor Correction Flywheel in 1 click.
func (e *Engine) LoadSampleInvoice(ctx context.Context, pipelineName string) (*DocumentDetail, error) {
	dateStr := time.Now().UTC().Format("2006-01-02")
	// Check if vendor memory already exists; if so, generate invoice #0892 to demonstrate auto-STP!
	hints, _ := e.store.ListVendorHints(ctx, pipelineName, "abc_trading_sdn_bhd", 1)
	if len(hints) > 0 {
		suffix := newID("s")[2:6]
		invNo := "INV-2026-0892-" + strings.ToUpper(suffix)
		svg := extractor.RenderSampleInvoiceSVG(invNo, dateStr, false)
		return e.Ingest(ctx, pipelineName, fmt.Sprintf("sample_0892_%s.svg", suffix), "image/svg+xml", svg, map[string]string{
			"origin": "sample_flywheel_demo",
		})
	}
	suffix := newID("s")[2:6]
	svg := extractor.RenderSampleInvoiceSVG("INV-2026-0891", dateStr, true)
	return e.Ingest(ctx, pipelineName, fmt.Sprintf("sample_messy_0891_%s.svg", suffix), "image/svg+xml", svg, map[string]string{
		"origin": "sample_messy_demo",
	})
}

func (e *Engine) deliver(ctx context.Context, cfg *pipeline.Config, docID, vendorKey, idemKey string, data map[string]any, extRec *store.ExtractionRecord) (*DocumentDetail, error) {
	_ = e.store.UpdateDocumentState(ctx, docID, store.StatusDelivering, vendorKey, idemKey, data, "")
	sinkPlugin, err := sink.NewFromConfig(cfg.Sink)
	if err != nil {
		return nil, err
	}
	res, delErr := sinkPlugin.Deliver(ctx, idemKey, data)
	if delErr != nil {
		_ = e.store.UpsertDelivery(ctx, store.DeliveryRecord{
			ID:             newID("del"),
			DocumentID:     docID,
			IdempotencyKey: idemKey,
			SinkType:       sinkPlugin.Name(),
			Status:         store.StatusDeliveryFailed,
			Attempts:       1,
			StatusCode:     res.StatusCode,
			LastError:      delErr.Error(),
		})
		_ = e.store.UpdateDocumentState(ctx, docID, store.StatusDeliveryFailed, vendorKey, idemKey, data, delErr.Error())
		updated, _ := e.store.GetDocument(ctx, docID)
		return &DocumentDetail{Document: updated, Extraction: extRec, Pipeline: cfg}, delErr
	}

	_ = e.store.UpsertDelivery(ctx, store.DeliveryRecord{
		ID:             newID("del"),
		DocumentID:     docID,
		IdempotencyKey: idemKey,
		SinkType:       sinkPlugin.Name(),
		Status:         store.StatusDelivered,
		Attempts:       1,
		StatusCode:     res.StatusCode,
		Detail:         res.Detail,
	})
	_ = e.store.UpdateDocumentState(ctx, docID, store.StatusDelivered, vendorKey, idemKey, data, "")
	updated, _ := e.store.GetDocument(ctx, docID)
	return &DocumentDetail{Document: updated, Extraction: extRec, Pipeline: cfg}, nil
}

// ValidationFailedError is returned when human edits still fail deterministic validators.
type ValidationFailedError struct {
	Errors []plugin.ValidationError
}

func (v *ValidationFailedError) Error() string {
	return fmt.Sprintf("validation failed with %d error(s)", len(v.Errors))
}

func deriveVendorKey(data map[string]any) string {
	for _, key := range []string{"vendor_name", "supplier_name", "merchant", "company"} {
		if raw, ok := data[key]; ok && raw != nil {
			s := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
			if s != "" {
				return strings.Join(strings.Fields(s), "_")
			}
		}
	}
	return "default_vendor"
}

func computeDiffFields(before, after map[string]any) []string {
	seen := map[string]struct{}{}
	for k := range before {
		seen[k] = struct{}{}
	}
	for k := range after {
		seen[k] = struct{}{}
	}
	diff := make([]string, 0)
	for k := range seen {
		if !reflect.DeepEqual(before[k], after[k]) {
			diff = append(diff, k)
		}
	}
	sort.Strings(diff)
	return diff
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
