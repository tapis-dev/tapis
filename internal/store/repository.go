package store

import (
	"context"

	"github.com/tapis-dev/tapis/internal/plugin"
)

// Repository abstracts Tapis metadata, workflow, document, correction, delivery,
// and eval persistence so SQLite (default single-binary) or alternative backends
// (such as PostgreSQL) can back Engine, API, MCP, Eval, and Context Bundles cleanly.
type Repository interface {
	Close() error
	Ping(ctx context.Context) error

	// Pipelines
	UpsertPipeline(ctx context.Context, rec PipelineRecord) error
	ListPipelines(ctx context.Context) ([]PipelineRecord, error)
	DeletePipeline(ctx context.Context, name string) error

	// Runtime Settings & Spend
	GetSettings(ctx context.Context) (RuntimeSettings, error)
	SaveSettings(ctx context.Context, cfg RuntimeSettings) error
	RecordUsage(ctx context.Context, rec UsageRecord) error
	MonthlySpendUSD(ctx context.Context) (float64, error)

	// Documents & Cross-Document Lookups
	LookupApprovedField(ctx context.Context, targetPipeline, matchField, matchValue string) (map[string]any, bool, error)
	ListGoldenDocuments(ctx context.Context, pipelineName string, limit int) ([]DocumentRecord, error)
	FindDocumentBySHA256(ctx context.Context, pipelineName, sha256 string) (*DocumentRecord, error)
	HasOtherDocumentWithIdempotencyKey(ctx context.Context, pipelineName, idempotencyKey, excludeDocID string) (bool, error)
	CreateDocument(ctx context.Context, doc DocumentRecord) error
	UpdateDocumentState(ctx context.Context, docID, status, vendorKey, idempotencyKey string, finalData map[string]any, rejectReason string) error
	GetDocument(ctx context.Context, docID string) (*DocumentRecord, error)
	ListDocuments(ctx context.Context, pipelineName, status string, limit int) ([]DocumentRecord, error)
	ListDocumentsForExport(ctx context.Context, pipelineName, status string) ([]DocumentRecord, error)
	ListExpiredBlobDocuments(ctx context.Context, pipelineName, cutoffRFC3339 string) ([]DocumentRecord, error)
	ClearDocumentBlobPath(ctx context.Context, docID string) error

	// Extractions
	SaveExtraction(ctx context.Context, rec ExtractionRecord) error
	GetLatestExtraction(ctx context.Context, docID string) (*ExtractionRecord, error)

	// Vendor / Entity Learning Rules (Corrections)
	SaveCorrection(ctx context.Context, rec CorrectionRecord) error
	UpsertCorrection(ctx context.Context, rec CorrectionRecord) error
	ListVendorHints(ctx context.Context, pipelineName, vendorKey string, limit int) ([]plugin.CorrectionHint, error)
	ListDistinctVendorKeys(ctx context.Context, pipelineName string, limit int) ([]string, error)
	ListCorrections(ctx context.Context, pipelineName string, limit int) ([]CorrectionRecord, error)
	ListCorrectionsFiltered(ctx context.Context, pipelineName, vendorKey string, limit int) ([]CorrectionRecord, error)
	DeleteCorrection(ctx context.Context, id string) error

	// Deliveries, Evals & KPIs
	ListDeliveries(ctx context.Context, pipelineName string, limit int) ([]DeliveryRecord, error)
	ListRetryableDeliveries(ctx context.Context, maxAttempts int, limit int) ([]DeliveryRecord, error)
	UpsertDelivery(ctx context.Context, rec DeliveryRecord) error
	SaveEvalRun(ctx context.Context, rec EvalRunRecord) error
	ListEvalRuns(ctx context.Context, pipelineName string, limit int) ([]EvalRunRecord, error)
	GetMetrics(ctx context.Context, pipelineName string) (Metrics, error)

	// Tamper-Evident Hash-Chained Audit Ledger
	AppendAuditEvent(ctx context.Context, ev AuditEvent) (AuditEvent, error)
	ListAuditEvents(ctx context.Context, pipelineName, docID string, limit int) ([]AuditEvent, error)
	VerifyAuditChain(ctx context.Context) (AuditChainReport, error)
}

var _ Repository = (*Store)(nil)
