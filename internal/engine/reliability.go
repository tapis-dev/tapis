package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/store"
)

const (
	defaultOutboxMaxAttempts = 5
	defaultOutboxInterval    = 30 * time.Second
)

// IngestAsync persists the uploaded blob and creates a document record immediately,
// then runs extraction, validation, self-correction, and delivery asynchronously in the background.
// Progress and completion are broadcast over the existing SSE event hub.
func (e *Engine) IngestAsync(ctx context.Context, pipelineName, filename, contentType string, raw []byte, sourceMeta map[string]string) (*DocumentDetail, error) {
	cfg, ok := e.GetPipeline(pipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not registered", pipelineName)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty document payload")
	}
	filename = sanitizeFilename(filename)
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	sum := sha256.Sum256(raw)
	hashHex := hex.EncodeToString(sum[:])

	if existing, err := e.store.FindDocumentBySHA256(ctx, pipelineName, hashHex); err == nil && existing != nil {
		ext, _ := e.store.GetLatestExtraction(ctx, existing.ID)
		return &DocumentDetail{
			Document:     existing,
			Extraction:   ext,
			Pipeline:     cfg,
			Deduplicated: true,
		}, nil
	}

	// Enforce bounded async queue capacity before allocating blob copy / goroutine.
	if e.asyncSem != nil {
		select {
		case e.asyncSem <- struct{}{}:
		default:
			return nil, fmt.Errorf("async ingestion queue is full; retry shortly")
		}
	}
	releaseAsync := func() {
		if e.asyncSem != nil {
			<-e.asyncSem
		}
	}

	docID := newID("doc")
	extName := safeBlobExt(filename)
	blobPath, err := e.blobs.Put(ctx, pipelineName, docID+extName, raw)
	if err != nil {
		releaseAsync()
		return nil, fmt.Errorf("store raw document blob: %w", err)
	}

	metaCopy := make(map[string]string, len(sourceMeta))
	for k, v := range sourceMeta {
		metaCopy[k] = v
	}
	doc := store.DocumentRecord{
		ID:           docID,
		PipelineName: pipelineName,
		SHA256:       hashHex,
		Filename:     filename,
		ContentType:  contentType,
		BlobPath:     blobPath,
		SourceMeta:   metaCopy,
		Status:       store.StatusExtracting,
	}
	if err := e.store.CreateDocument(ctx, doc); err != nil {
		_ = e.blobs.Delete(ctx, blobPath)
		releaseAsync()
		if existing, findErr := e.store.FindDocumentBySHA256(ctx, pipelineName, hashHex); findErr == nil && existing != nil {
			ext, _ := e.store.GetLatestExtraction(ctx, existing.ID)
			return &DocumentDetail{
				Document:     existing,
				Extraction:   ext,
				Pipeline:     cfg,
				Deduplicated: true,
			}, nil
		}
		return nil, fmt.Errorf("create document row: %w", err)
	}
	actor := "system"
	actorType := "system"
	if metaCopy["actor"] != "" {
		actor = metaCopy["actor"]
		actorType = "human"
	} else if metaCopy["origin"] == "mcp" {
		actor = "mcp-agent"
		actorType = "mcp_agent"
	}
	e.recordAudit(ctx, pipelineName, docID, "document_ingested_async", actor, actorType, map[string]any{
		"filename":     filename,
		"content_type": contentType,
		"sha256":       hashHex,
	})
	e.emitEvent("document_created", pipelineName, docID)

	rawCopy := append([]byte(nil), raw...)
	docCopy := doc
	e.bgWG.Add(1)
	go func() {
		defer e.bgWG.Done()
		defer releaseAsync()
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if _, err := e.processExtraction(bgCtx, cfg, &docCopy, rawCopy, 1, ""); err != nil {
			slog.Warn("async_ingest_failed", "pipeline", pipelineName, "doc_id", docID, "error", err)
		}
	}()

	created, _ := e.store.GetDocument(ctx, docID)
	if created == nil {
		created = &doc
	}
	return &DocumentDetail{
		Document: created,
		Pipeline: cfg,
	}, nil
}

// RecoverInterrupted scans for documents left stranded in EXTRACTING or DELIVERING
// from a previous ungraceful shutdown (SIGKILL / OOM / container restart) and transitions
// them cleanly into NEEDS_REVIEW or DELIVERY_FAILED (for automatic outbox retry).
func (e *Engine) RecoverInterrupted(ctx context.Context) (recoveredExtracting int, recoveredDelivering int, err error) {
	extractingDocs, err := e.store.ListDocuments(ctx, "", store.StatusExtracting, 500)
	if err != nil {
		return 0, 0, fmt.Errorf("list stranded extracting documents: %w", err)
	}
	for _, doc := range extractingDocs {
		reason := "interrupted during extraction before restart; click Re-scan to retry"
		if upErr := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusNeedsReview, doc.VendorKey, doc.IdempotencyKey, doc.FinalData, reason); upErr == nil {
			recoveredExtracting++
			e.recordAudit(ctx, doc.PipelineName, doc.ID, "interrupted_extraction_recovered", "system", "system", map[string]any{
				"previous_status": store.StatusExtracting,
			})
			e.emitEvent("document_updated", doc.PipelineName, doc.ID)
		}
	}

	deliveringDocs, err := e.store.ListDocuments(ctx, "", store.StatusDelivering, 500)
	if err != nil {
		return recoveredExtracting, 0, fmt.Errorf("list stranded delivering documents: %w", err)
	}
	for _, doc := range deliveringDocs {
		reason := "interrupted during delivery before restart; queued for automatic outbox retry"
		if upErr := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusDeliveryFailed, doc.VendorKey, doc.IdempotencyKey, doc.FinalData, reason); upErr == nil {
			recoveredDelivering++
			sinkType := "unknown"
			idem := strings.TrimSpace(doc.IdempotencyKey)
			if cfg, ok := e.GetPipeline(doc.PipelineName); ok {
				sinkType = cfg.Sink.Type
				if idem == "" {
					idem = cfg.RenderIdempotencyKey(doc.FinalData, doc.ID)
				}
			}
			if idem == "" {
				idem = doc.PipelineName + ":" + doc.ID
			}
			_ = e.store.UpsertDelivery(ctx, store.DeliveryRecord{
				ID:             newID("del"),
				DocumentID:     doc.ID,
				IdempotencyKey: idem,
				SinkType:       sinkType,
				Status:         store.StatusDeliveryFailed,
				Attempts:       1,
				LastError:      reason,
			})
			e.recordAudit(ctx, doc.PipelineName, doc.ID, "interrupted_delivery_recovered", "system", "system", map[string]any{
				"previous_status": store.StatusDelivering,
			})
			e.emitEvent("document_updated", doc.PipelineName, doc.ID)
		}
	}
	return recoveredExtracting, recoveredDelivering, nil
}

// StartDeliveryOutbox starts a background exponential-backoff retry worker for transient
// DELIVERY_FAILED documents (up to 5 attempts per document). Stops cleanly when ctx is canceled.
func (e *Engine) StartDeliveryOutbox(ctx context.Context) {
	e.bgWG.Add(1)
	go func() {
		defer e.bgWG.Done()
		ticker := time.NewTicker(defaultOutboxInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if retried, succeeded := e.ProcessDeliveryOutboxOnce(ctx, time.Now().UTC(), false); retried > 0 {
					slog.Info("delivery_outbox_tick", "retried", retried, "succeeded", succeeded)
				}
			}
		}
	}()
}

// ProcessDeliveryOutboxOnce inspects failed deliveries eligible for exponential-backoff retry
// and replays them idempotently. Pass ignoreBackoff=true only in tests.
func (e *Engine) ProcessDeliveryOutboxOnce(ctx context.Context, now time.Time, ignoreBackoff bool) (retried int, succeeded int) {
	// Fetch up to 100 candidates ordered by (attempts ASC, updated_at ASC) so high-backoff
	// rows never cause head-of-line starvation for newly eligible attempt-1 retries.
	pending, err := e.store.ListRetryableDeliveries(ctx, defaultOutboxMaxAttempts, 100)
	if err != nil || len(pending) == 0 {
		return 0, 0
	}
	const maxPerTick = 25
	for _, rec := range pending {
		if ctx.Err() != nil || retried >= maxPerTick {
			return retried, succeeded
		}
		if !ignoreBackoff && !isOutboxBackoffElapsed(rec.UpdatedAt, rec.Attempts, now) {
			continue
		}
		retried++
		if _, retryErr := e.RetryDelivery(ctx, rec.DocumentID); retryErr == nil {
			succeeded++
		}
	}
	return retried, succeeded
}

func isOutboxBackoffElapsed(updatedAt string, attempts int, now time.Time) bool {
	ts, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(updatedAt))
	if err != nil {
		return true
	}
	if attempts < 1 {
		attempts = 1
	}
	shift := attempts - 1
	if shift > 5 {
		shift = 5
	}
	backoff := defaultOutboxInterval * time.Duration(1<<shift)
	if backoff > 15*time.Minute {
		backoff = 15 * time.Minute
	}
	return now.Sub(ts) >= backoff
}
