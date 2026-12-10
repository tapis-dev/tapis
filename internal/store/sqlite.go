package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/store/migrations"
	_ "modernc.org/sqlite"
)

const (
	StatusIngested       = "INGESTED"
	StatusExtracting     = "EXTRACTING"
	StatusValidating     = "VALIDATING"
	StatusNeedsReview    = "NEEDS_REVIEW"
	StatusApprovedAuto   = "APPROVED_AUTO"
	StatusApprovedHuman  = "APPROVED_HUMAN"
	StatusRejected       = "REJECTED"
	StatusDelivering     = "DELIVERING"
	StatusDelivered      = "DELIVERED"
	StatusDeliveryFailed = "DELIVERY_FAILED"
)

var ErrNotFound = errors.New("not found")

type PipelineRecord struct {
	Name        string `json:"name"`
	Version     int    `json:"version"`
	Description string `json:"description"`
	ConfigYAML  string `json:"config_yaml"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type DocumentRecord struct {
	ID             string            `json:"id"`
	PipelineName   string            `json:"pipeline_name"`
	SHA256         string            `json:"sha256"`
	Filename       string            `json:"filename"`
	ContentType    string            `json:"content_type"`
	BlobPath       string            `json:"blob_path"`
	SourceMeta     map[string]string `json:"source_meta"`
	Status         string            `json:"status"`
	VendorKey      string            `json:"vendor_key"`
	IdempotencyKey string            `json:"idempotency_key"`
	FinalData      map[string]any    `json:"final_data"`
	RejectReason   string            `json:"reject_reason,omitempty"`
	CreatedAt      string            `json:"created_at"`
	UpdatedAt      string            `json:"updated_at"`
}

type ExtractionRecord struct {
	ID               string                        `json:"id"`
	DocumentID       string                        `json:"document_id"`
	Attempt          int                           `json:"attempt"`
	Model            string                        `json:"model"`
	Data             map[string]any                `json:"data"`
	Confidences      map[string]float64            `json:"confidences"`
	BoundingBoxes    map[string]plugin.BoundingBox `json:"bounding_boxes,omitempty"`
	ValidationErrors []plugin.ValidationError      `json:"validation_errors"`
	MinConfidence    float64                       `json:"min_confidence"`
	TokenCostUSD     float64                       `json:"token_cost_usd"`
	LatencyMS        int64                         `json:"latency_ms"`
	CreatedAt        string                        `json:"created_at"`
}

type CorrectionRecord struct {
	ID           string         `json:"id"`
	PipelineName string         `json:"pipeline_name"`
	VendorKey    string         `json:"vendor_key"`
	DocumentID   string         `json:"document_id"`
	BeforeData   map[string]any `json:"before_data"`
	AfterData    map[string]any `json:"after_data"`
	DiffFields   []string       `json:"diff_fields"`
	Note         string         `json:"note,omitempty"`
	Reviewer     string         `json:"reviewer"`
	CreatedAt    string         `json:"created_at"`
}

type DeliveryRecord struct {
	ID             string `json:"id"`
	DocumentID     string `json:"document_id"`
	IdempotencyKey string `json:"idempotency_key"`
	SinkType       string `json:"sink_type"`
	Status         string `json:"status"`
	Attempts       int    `json:"attempts"`
	StatusCode     int    `json:"status_code"`
	Detail         string `json:"detail,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

type EvalRunRecord struct {
	ID            string           `json:"id"`
	PipelineName  string           `json:"pipeline_name"`
	Provider      string           `json:"provider"`
	Model         string           `json:"model"`
	SampleCount   int              `json:"sample_count"`
	FieldAccuracy float64          `json:"field_accuracy"`
	ValidatorPass float64          `json:"validator_pass"`
	TotalCostUSD  float64          `json:"total_cost_usd"`
	AvgLatencyMS  int64            `json:"avg_latency_ms"`
	Results       []map[string]any `json:"results"`
	CreatedAt     string           `json:"created_at"`
}

type RuntimeSettings struct {
	DefaultProvider         string  `json:"default_provider"`
	APIBase                 string  `json:"api_base"`
	APIKey                  string  `json:"api_key"`
	APIModel                string  `json:"api_model"`
	FallbackModel           string  `json:"fallback_model"`
	ReasoningEffort         string  `json:"reasoning_effort"`
	FallbackReasoningEffort string  `json:"fallback_reasoning_effort"`
	GeminiKey               string  `json:"gemini_key"`
	AnthropicKey            string  `json:"anthropic_key"`
	MonthlyCapUSD           float64 `json:"monthly_cap_usd"`
	AlertWebhookURL         string  `json:"alert_webhook_url"`
	PublicBaseURL           string  `json:"public_base_url"`
}

type Metrics struct {
	TotalDocuments   int     `json:"total_documents"`
	NeedsReview      int     `json:"needs_review"`
	AutoApproved     int     `json:"auto_approved"`
	HumanApproved    int     `json:"human_approved"`
	Delivered        int     `json:"delivered"`
	Rejected         int     `json:"rejected"`
	DeliveryFailed   int     `json:"delivery_failed"`
	Quarantined      int     `json:"quarantined"`
	SelfCorrected    int     `json:"self_corrected"`
	STPRate          float64 `json:"stp_rate"`
	TotalCorrections int     `json:"total_corrections"`
	TotalCostUSD     float64 `json:"total_cost_usd"`
}

// UsageRecord tracks non-document VLM spend (AI draft synthesis, dry-runs, provider tests)
// so MonthlySpendUSD enforces the monthly spend cap across every billable model call.
type UsageRecord struct {
	ID           string  `json:"id"`
	Source       string  `json:"source"`
	PipelineName string  `json:"pipeline_name"`
	Model        string  `json:"model"`
	TokenCostUSD float64 `json:"token_cost_usd"`
	CreatedAt    string  `json:"created_at"`
}

// Store wraps SQLite persistence for Tapis with WAL read/write connection pool separation.
type Store struct {
	db      *sql.DB // single-writer pool (MaxOpenConns=1)
	roDB    *sql.DB // concurrent reader pool (MaxOpenConns=4, query_only=ON)
	auditMu sync.Mutex
}

// Open initializes a pure-Go SQLite store with WAL mode, read/write pool separation, and embedded migrations.
func Open(path string) (*Store, error) {
	isFileDB := path != ":memory:" && !strings.HasPrefix(path, "file:")
	writerDSN := path
	if isFileDB {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
		fileURI := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
		writerDSN = fileURI + "?_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)"
	}
	db, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	// Single writer connection keeps SQLite lock-free under concurrent HTTP write requests.
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA temp_store=MEMORY;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec pragma %q: %w", p, err)
		}
	}

	s := &Store{db: db, roDB: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if isFileDB {
		fileURI := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
		roDSN := fileURI + "?_pragma=query_only(ON)&_pragma=busy_timeout(5000)&_pragma=temp_store(MEMORY)"
		if ro, roErr := sql.Open("sqlite", roDSN); roErr == nil {
			ro.SetMaxOpenConns(4)
			ro.SetMaxIdleConns(4)
			if pingErr := ro.Ping(); pingErr == nil {
				s.roDB = ro
			} else {
				_ = ro.Close()
			}
		}
	}
	return s, nil
}

func (s *Store) Close() error {
	var roErr error
	if s.roDB != nil && s.roDB != s.db {
		roErr = s.roDB.Close()
	}
	wErr := s.db.Close()
	if wErr != nil {
		return wErr
	}
	return roErr
}

func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TEXT NOT NULL
		)
	`); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	// Guard against accidentally opening a newer database with an older binary.
	if len(names) > 0 {
		latestKnown := names[len(names)-1]
		var newerCount int
		if err := s.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version > ?`, latestKnown).Scan(&newerCount); err == nil && newerCount > 0 {
			return fmt.Errorf("database contains %d schema migration(s) newer than this Tapis binary (%s); upgrade Tapis before opening this database", newerCount, latestKnown)
		}
	}

	applied := map[string]bool{}
	rows, err := s.db.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("read applied schema_migrations: %w", err)
	}
	for rows.Next() {
		var v string
		if scanErr := rows.Scan(&v); scanErr == nil {
			applied[v] = true
		}
	}
	_ = rows.Close()

	for _, name := range names {
		if applied[name] {
			continue
		}
		raw, err := migrations.FS.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.Exec(string(raw)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO schema_migrations (version, applied_at) VALUES (?, ?)`, name, nowUTC()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return s.ensurePortableCorrectionsTable()
}

// ensurePortableCorrectionsTable upgrades legacy DBs where corrections.document_id
// had a foreign key to documents(id), so portable vendor rules can be imported
// into fresh databases or survive document retention purges.
func (s *Store) ensurePortableCorrectionsTable() error {
	var createSQL string
	err := s.db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='corrections'`).Scan(&createSQL)
	if err != nil || !strings.Contains(strings.ToUpper(createSQL), "REFERENCES DOCUMENTS") {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys=OFF;`); err != nil {
		return fmt.Errorf("disable foreign_keys for corrections migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys=ON;`) }()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmts := []string{
		`CREATE TABLE corrections_portable (
			id            TEXT PRIMARY KEY,
			pipeline_name TEXT NOT NULL REFERENCES pipelines(name) ON DELETE CASCADE,
			vendor_key    TEXT NOT NULL,
			document_id   TEXT NOT NULL DEFAULT '',
			before_json   TEXT NOT NULL,
			after_json    TEXT NOT NULL,
			diff_fields   TEXT NOT NULL DEFAULT '[]',
			note          TEXT NOT NULL DEFAULT '',
			reviewer      TEXT NOT NULL DEFAULT 'human',
			created_at    TEXT NOT NULL
		)`,
		`INSERT INTO corrections_portable (id, pipeline_name, vendor_key, document_id, before_json, after_json, diff_fields, note, reviewer, created_at)
		 SELECT id, pipeline_name, vendor_key, document_id, before_json, after_json, diff_fields, note, reviewer, created_at FROM corrections`,
		`DROP TABLE corrections`,
		`ALTER TABLE corrections_portable RENAME TO corrections`,
		`CREATE INDEX IF NOT EXISTS idx_corrections_vendor ON corrections(pipeline_name, vendor_key, created_at DESC)`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migrate portable corrections: %w", err)
		}
	}
	return tx.Commit()
}

// Fixed-width UTC RFC3339 format guarantees lexicographical SQLite TEXT ordering.
const utcTimestampFormat = "2006-01-02T15:04:05.000000000Z"

func nowUTC() string {
	return time.Now().UTC().Format(utcTimestampFormat)
}

func (s *Store) UpsertPipeline(ctx context.Context, rec PipelineRecord) error {
	now := nowUTC()
	enabled := 0
	if rec.Enabled {
		enabled = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO pipelines (name, version, description, config_yaml, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			version = excluded.version,
			description = excluded.description,
			config_yaml = excluded.config_yaml,
			enabled = excluded.enabled,
			updated_at = excluded.updated_at
	`, rec.Name, rec.Version, rec.Description, rec.ConfigYAML, enabled, now, now)
	return err
}

func (s *Store) ListPipelines(ctx context.Context) ([]PipelineRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, version, description, config_yaml, enabled, created_at, updated_at
		FROM pipelines ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PipelineRecord, 0)
	for rows.Next() {
		var r PipelineRecord
		var enabled int
		if err := rows.Scan(&r.Name, &r.Version, &r.Description, &r.ConfigYAML, &enabled, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Enabled = enabled == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeletePipeline(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM pipelines WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetSettings(ctx context.Context) (RuntimeSettings, error) {
	var cfg RuntimeSettings
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return cfg, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return cfg, err
		}
		switch k {
		case "default_provider":
			cfg.DefaultProvider = v
		case "api_base":
			cfg.APIBase = v
		case "api_key":
			if plain, err := OpenSecret(v); err == nil {
				cfg.APIKey = plain
			}
		case "api_model":
			cfg.APIModel = v
		case "fallback_model":
			cfg.FallbackModel = v
		case "reasoning_effort":
			cfg.ReasoningEffort = v
		case "fallback_reasoning_effort":
			cfg.FallbackReasoningEffort = v
		case "gemini_key":
			if plain, err := OpenSecret(v); err == nil {
				cfg.GeminiKey = plain
			}
		case "anthropic_key":
			if plain, err := OpenSecret(v); err == nil {
				cfg.AnthropicKey = plain
			}
		case "monthly_cap_usd":
			_, _ = fmt.Sscanf(v, "%f", &cfg.MonthlyCapUSD)
		case "alert_webhook_url":
			cfg.AlertWebhookURL = v
		case "public_base_url":
			cfg.PublicBaseURL = v
		}
	}
	return cfg, rows.Err()
}

func (s *Store) SaveSettings(ctx context.Context, cfg RuntimeSettings) error {
	now := nowUTC()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			rbCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(rbCtx, "ROLLBACK")
		}
	}()

	sealOrPreserve := func(key, plain string) (string, error) {
		if strings.TrimSpace(plain) == "" {
			// Guard against silently wiping encrypted secrets if TAPIS_MASTER_KEY is temporarily missing/rotated.
			var existing string
			if err := conn.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&existing); err == nil {
				if strings.HasPrefix(existing, secretBoxPrefix) {
					if _, decErr := OpenSecret(existing); decErr != nil {
						return existing, nil
					}
				}
			}
		}
		return SealSecret(plain)
	}

	sealedAPI, err := sealOrPreserve("api_key", cfg.APIKey)
	if err != nil {
		return err
	}
	sealedGem, err := sealOrPreserve("gemini_key", cfg.GeminiKey)
	if err != nil {
		return err
	}
	sealedAnt, err := sealOrPreserve("anthropic_key", cfg.AnthropicKey)
	if err != nil {
		return err
	}
	pairs := map[string]string{
		"default_provider":          strings.TrimSpace(cfg.DefaultProvider),
		"api_base":                  strings.TrimSpace(cfg.APIBase),
		"api_key":                   sealedAPI,
		"api_model":                 strings.TrimSpace(cfg.APIModel),
		"fallback_model":            strings.TrimSpace(cfg.FallbackModel),
		"reasoning_effort":          strings.TrimSpace(cfg.ReasoningEffort),
		"fallback_reasoning_effort": strings.TrimSpace(cfg.FallbackReasoningEffort),
		"gemini_key":                sealedGem,
		"anthropic_key":             sealedAnt,
		"monthly_cap_usd":           strconv.FormatFloat(cfg.MonthlyCapUSD, 'f', -1, 64),
		"alert_webhook_url":         strings.TrimSpace(cfg.AlertWebhookURL),
		"public_base_url":           strings.TrimSpace(cfg.PublicBaseURL),
	}
	for k, v := range pairs {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
		`, k, v, now); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}

func (s *Store) RecordUsage(ctx context.Context, rec UsageRecord) error {
	if rec.TokenCostUSD <= 0 {
		return nil
	}
	if strings.TrimSpace(rec.ID) == "" {
		var rnd [8]byte
		_, _ = rand.Read(rnd[:])
		rec.ID = "usg_" + hex.EncodeToString(rnd[:])
	}
	created := strings.TrimSpace(rec.CreatedAt)
	if created == "" {
		created = nowUTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO usage_ledger (id, source, pipeline_name, model, token_cost_usd, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, rec.ID, strings.TrimSpace(rec.Source), strings.TrimSpace(rec.PipelineName), strings.TrimSpace(rec.Model), rec.TokenCostUSD, created)
	return err
}

func (s *Store) MonthlySpendUSD(ctx context.Context) (float64, error) {
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(utcTimestampFormat)
	nextMonthStart := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC).Format(utcTimestampFormat)
	var sum float64
	err := s.roDB.QueryRowContext(ctx, `
		SELECT
			COALESCE((SELECT SUM(token_cost_usd) FROM extractions WHERE created_at >= ? AND created_at < ?), 0) +
			COALESCE((SELECT SUM(total_cost_usd) FROM eval_runs WHERE created_at >= ? AND created_at < ?), 0) +
			COALESCE((SELECT SUM(token_cost_usd) FROM usage_ledger WHERE created_at >= ? AND created_at < ?), 0)
	`, monthStart, nextMonthStart, monthStart, nextMonthStart, monthStart, nextMonthStart).Scan(&sum)
	return sum, err
}

func (s *Store) LookupApprovedField(ctx context.Context, targetPipeline, matchField, matchValue string) (map[string]any, bool, error) {
	want := strings.ToLower(strings.TrimSpace(matchValue))
	if want == "" {
		return nil, false, nil
	}
	// Fast path: O(log N) composite index lookup with zero row-count ceiling.
	var indexedRaw string
	err := s.roDB.QueryRowContext(ctx, `
		SELECT d.final_json
		FROM document_lookup_index idx
		JOIN documents d ON d.id = idx.document_id
		WHERE idx.pipeline_name = ? AND idx.field_name = ? AND idx.norm_value = ?
		  AND d.status IN (?, ?, ?)
		ORDER BY idx.updated_at DESC
		LIMIT 1
	`, targetPipeline, matchField, want, StatusDelivered, StatusApprovedAuto, StatusApprovedHuman).Scan(&indexedRaw)
	if err == nil {
		var m map[string]any
		if json.Unmarshal([]byte(indexedRaw), &m) == nil {
			return m, true, nil
		}
	}

	// Fallback for pre-migration rows that existed before document_lookup_index was populated.
	rows, err := s.roDB.QueryContext(ctx, `
		SELECT final_json FROM documents
		WHERE pipeline_name = ? AND status IN (?, ?, ?)
		  AND NOT EXISTS (SELECT 1 FROM document_lookup_index idx WHERE idx.document_id = documents.id)
		ORDER BY updated_at DESC LIMIT 500
	`, targetPipeline, StatusDelivered, StatusApprovedAuto, StatusApprovedHuman)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, false, err
		}
		var m map[string]any
		if json.Unmarshal([]byte(raw), &m) == nil {
			if val, ok := m[matchField]; ok && strings.ToLower(strings.TrimSpace(fmt.Sprint(val))) == want {
				return m, true, nil
			}
		}
	}
	return nil, false, rows.Err()
}

func (s *Store) SaveEvalRun(ctx context.Context, rec EvalRunRecord) error {
	resBytes, _ := json.Marshal(rec.Results)
	if string(resBytes) == "null" {
		resBytes = []byte("[]")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO eval_runs (
			id, pipeline_name, provider, model, sample_count, field_accuracy,
			validator_pass, total_cost_usd, avg_latency_ms, results_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.ID, rec.PipelineName, rec.Provider, rec.Model, rec.SampleCount, rec.FieldAccuracy,
		rec.ValidatorPass, rec.TotalCostUSD, rec.AvgLatencyMS, string(resBytes), nowUTC())
	return err
}

func (s *Store) ListEvalRuns(ctx context.Context, pipelineName string, limit int) ([]EvalRunRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := `
		SELECT id, pipeline_name, provider, model, sample_count, field_accuracy,
		       validator_pass, total_cost_usd, avg_latency_ms, results_json, created_at
		FROM eval_runs
	`
	args := []any{}
	if pipelineName != "" {
		query += " WHERE pipeline_name = ?"
		args = append(args, pipelineName)
	}
	query += " ORDER BY created_at DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.roDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]EvalRunRecord, 0)
	for rows.Next() {
		var r EvalRunRecord
		var resRaw string
		if err := rows.Scan(&r.ID, &r.PipelineName, &r.Provider, &r.Model, &r.SampleCount,
			&r.FieldAccuracy, &r.ValidatorPass, &r.TotalCostUSD, &r.AvgLatencyMS, &resRaw, &r.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(resRaw), &r.Results)
		if r.Results == nil {
			r.Results = []map[string]any{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListGoldenDocuments(ctx context.Context, pipelineName string, limit int) ([]DocumentRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.roDB.QueryContext(ctx, `
		SELECT id, pipeline_name, sha256, filename, content_type, blob_path, source_meta,
		       status, vendor_key, idempotency_key, final_json, reject_reason, created_at, updated_at
		FROM documents
		WHERE pipeline_name = ? AND status IN (?, ?, ?)
		ORDER BY updated_at DESC LIMIT ?
	`, pipelineName, StatusDelivered, StatusApprovedAuto, StatusApprovedHuman, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DocumentRecord, 0)
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *doc)
	}
	return out, rows.Err()
}

func (s *Store) FindDocumentBySHA256(ctx context.Context, pipelineName, sha256 string) (*DocumentRecord, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, pipeline_name, sha256, filename, content_type, blob_path, source_meta,
		       status, vendor_key, idempotency_key, final_json, reject_reason, created_at, updated_at
		FROM documents WHERE pipeline_name = ? AND sha256 = ?
	`, pipelineName, sha256)
	return scanDocument(row)
}

func (s *Store) HasOtherDocumentWithIdempotencyKey(ctx context.Context, pipelineName, idempotencyKey, excludeDocID string) (bool, error) {
	if strings.TrimSpace(idempotencyKey) == "" {
		return false, nil
	}
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM documents
		WHERE pipeline_name = ? AND idempotency_key = ? AND id != ? AND status != ?
	`, pipelineName, idempotencyKey, excludeDocID, StatusRejected).Scan(&count)
	return count > 0, err
}

func isApprovedLookupStatus(status string) bool {
	return status == StatusDelivered || status == StatusApprovedAuto || status == StatusApprovedHuman
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func syncLookupIndexTx(ctx context.Context, tx *sql.Tx, docID, pipelineName, status, updatedAt string, finalData map[string]any) error {
	return syncLookupIndexExec(ctx, tx, docID, pipelineName, status, updatedAt, finalData)
}

func syncLookupIndexExec(ctx context.Context, exec sqlExecer, docID, pipelineName, status, updatedAt string, finalData map[string]any) error {
	if _, err := exec.ExecContext(ctx, `DELETE FROM document_lookup_index WHERE document_id = ?`, docID); err != nil {
		return err
	}
	if !isApprovedLookupStatus(status) || len(finalData) == 0 {
		return nil
	}
	for k, v := range finalData {
		if strings.HasPrefix(k, "_") || v == nil {
			continue
		}
		// Index scalar fields only (skip arrays/objects).
		switch v.(type) {
		case map[string]any, []any, []map[string]any, []string:
			continue
		}
		norm := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if norm == "" || len(norm) > 256 {
			continue
		}
		if _, err := exec.ExecContext(ctx, `
			INSERT INTO document_lookup_index (document_id, pipeline_name, field_name, norm_value, updated_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(document_id, field_name) DO UPDATE SET
				norm_value = excluded.norm_value,
				updated_at = excluded.updated_at
		`, docID, pipelineName, k, norm, updatedAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CreateDocument(ctx context.Context, doc DocumentRecord) error {
	now := nowUTC()
	metaBytes, _ := json.Marshal(doc.SourceMeta)
	if len(metaBytes) == 0 || string(metaBytes) == "null" {
		metaBytes = []byte("{}")
	}
	finalBytes, _ := json.Marshal(doc.FinalData)
	if len(finalBytes) == 0 || string(finalBytes) == "null" {
		finalBytes = []byte("{}")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO documents (
			id, pipeline_name, sha256, filename, content_type, blob_path, source_meta,
			status, vendor_key, idempotency_key, final_json, reject_reason, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, doc.ID, doc.PipelineName, doc.SHA256, doc.Filename, doc.ContentType, doc.BlobPath,
		string(metaBytes), doc.Status, doc.VendorKey, doc.IdempotencyKey, string(finalBytes),
		doc.RejectReason, now, now); err != nil {
		return err
	}
	if err := syncLookupIndexTx(ctx, tx, doc.ID, doc.PipelineName, doc.Status, now, doc.FinalData); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) UpdateDocumentState(ctx context.Context, docID, status, vendorKey, idempotencyKey string, finalData map[string]any, rejectReason string) error {
	finalBytes, _ := json.Marshal(finalData)
	if len(finalBytes) == 0 || string(finalBytes) == "null" {
		finalBytes = []byte("{}")
	}
	now := nowUTC()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			rbCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(rbCtx, "ROLLBACK")
		}
	}()

	var pipelineName string
	if err := conn.QueryRowContext(ctx, `SELECT pipeline_name FROM documents WHERE id = ?`, docID).Scan(&pipelineName); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if _, err := conn.ExecContext(ctx, `
		UPDATE documents
		SET status = ?, vendor_key = ?, idempotency_key = ?, final_json = ?, reject_reason = ?, updated_at = ?
		WHERE id = ?
	`, status, vendorKey, idempotencyKey, string(finalBytes), rejectReason, now, docID); err != nil {
		return err
	}
	if err := syncLookupIndexExec(ctx, conn, docID, pipelineName, status, now, finalData); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}

func (s *Store) GetDocument(ctx context.Context, docID string) (*DocumentRecord, error) {
	row := s.roDB.QueryRowContext(ctx, `
		SELECT id, pipeline_name, sha256, filename, content_type, blob_path, source_meta,
		       status, vendor_key, idempotency_key, final_json, reject_reason, created_at, updated_at
		FROM documents WHERE id = ?
	`, docID)
	return scanDocument(row)
}

func (s *Store) ListDocuments(ctx context.Context, pipelineName, status string, limit int) ([]DocumentRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var clauses []string
	var args []any
	if pipelineName != "" {
		clauses = append(clauses, "pipeline_name = ?")
		args = append(args, pipelineName)
	}
	if status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	query := `
		SELECT id, pipeline_name, sha256, filename, content_type, blob_path, source_meta,
		       status, vendor_key, idempotency_key, final_json, reject_reason, created_at, updated_at
		FROM documents
	`
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY created_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DocumentRecord, 0)
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *doc)
	}
	return out, rows.Err()
}

func (s *Store) ListDocumentsForExport(ctx context.Context, pipelineName, status string) ([]DocumentRecord, error) {
	query := `
		SELECT id, pipeline_name, sha256, filename, content_type, blob_path, source_meta,
		       status, vendor_key, idempotency_key, final_json, reject_reason, created_at, updated_at
		FROM documents
		WHERE 1=1
	`
	args := []any{}
	if pipelineName != "" {
		query += ` AND pipeline_name = ?`
		args = append(args, pipelineName)
	}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY created_at ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]DocumentRecord, 0)
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *doc)
	}
	return out, rows.Err()
}

func (s *Store) ListExpiredBlobDocuments(ctx context.Context, pipelineName, cutoffRFC3339 string) ([]DocumentRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, pipeline_name, sha256, filename, content_type, blob_path, source_meta,
		       status, vendor_key, idempotency_key, final_json, reject_reason, created_at, updated_at
		FROM documents
		WHERE pipeline_name = ? AND blob_path != '' AND status IN (?, ?) AND updated_at <= ?
		LIMIT 500
	`, pipelineName, StatusDelivered, StatusRejected, cutoffRFC3339)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DocumentRecord, 0)
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *doc)
	}
	return out, rows.Err()
}

func (s *Store) ClearDocumentBlobPath(ctx context.Context, docID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE documents SET blob_path = '', updated_at = ? WHERE id = ?`, nowUTC(), docID)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDocument(row rowScanner) (*DocumentRecord, error) {
	var d DocumentRecord
	var metaRaw, finalRaw string
	err := row.Scan(
		&d.ID, &d.PipelineName, &d.SHA256, &d.Filename, &d.ContentType, &d.BlobPath,
		&metaRaw, &d.Status, &d.VendorKey, &d.IdempotencyKey, &finalRaw, &d.RejectReason,
		&d.CreatedAt, &d.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(metaRaw), &d.SourceMeta)
	_ = json.Unmarshal([]byte(finalRaw), &d.FinalData)
	if d.SourceMeta == nil {
		d.SourceMeta = map[string]string{}
	}
	if d.FinalData == nil {
		d.FinalData = map[string]any{}
	}
	return &d, nil
}

func (s *Store) SaveExtraction(ctx context.Context, rec ExtractionRecord) error {
	dataBytes, _ := json.Marshal(rec.Data)
	confBytes, _ := json.Marshal(rec.Confidences)
	bboxBytes, _ := json.Marshal(rec.BoundingBoxes)
	valBytes, _ := json.Marshal(rec.ValidationErrors)
	if string(valBytes) == "null" {
		valBytes = []byte("[]")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO extractions (
			id, document_id, attempt, model, extracted_json, confidence_json, bbox_json,
			validation_errors, min_confidence, token_cost_usd, latency_ms, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.ID, rec.DocumentID, rec.Attempt, rec.Model, string(dataBytes), string(confBytes),
		string(bboxBytes), string(valBytes), rec.MinConfidence, rec.TokenCostUSD, rec.LatencyMS, nowUTC())
	return err
}

func (s *Store) GetLatestExtraction(ctx context.Context, docID string) (*ExtractionRecord, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, document_id, attempt, model, extracted_json, confidence_json, bbox_json,
		       validation_errors, min_confidence, token_cost_usd, latency_ms, created_at
		FROM extractions WHERE document_id = ? ORDER BY attempt DESC LIMIT 1
	`, docID)
	var r ExtractionRecord
	var dataRaw, confRaw, bboxRaw, valRaw string
	err := row.Scan(
		&r.ID, &r.DocumentID, &r.Attempt, &r.Model, &dataRaw, &confRaw, &bboxRaw,
		&valRaw, &r.MinConfidence, &r.TokenCostUSD, &r.LatencyMS, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(dataRaw), &r.Data)
	_ = json.Unmarshal([]byte(confRaw), &r.Confidences)
	_ = json.Unmarshal([]byte(bboxRaw), &r.BoundingBoxes)
	_ = json.Unmarshal([]byte(valRaw), &r.ValidationErrors)
	if r.ValidationErrors == nil {
		r.ValidationErrors = []plugin.ValidationError{}
	}
	return &r, nil
}

func (s *Store) SaveCorrection(ctx context.Context, rec CorrectionRecord) error {
	beforeBytes, _ := json.Marshal(rec.BeforeData)
	if len(beforeBytes) == 0 || string(beforeBytes) == "null" {
		beforeBytes = []byte("{}")
	}
	afterBytes, _ := json.Marshal(rec.AfterData)
	if len(afterBytes) == 0 || string(afterBytes) == "null" {
		afterBytes = []byte("{}")
	}
	diffBytes, _ := json.Marshal(rec.DiffFields)
	if len(diffBytes) == 0 || string(diffBytes) == "null" {
		diffBytes = []byte("[]")
	}
	createdAt := strings.TrimSpace(rec.CreatedAt)
	if createdAt == "" {
		createdAt = nowUTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO corrections (
			id, pipeline_name, vendor_key, document_id, before_json, after_json,
			diff_fields, note, reviewer, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.ID, rec.PipelineName, rec.VendorKey, rec.DocumentID, string(beforeBytes),
		string(afterBytes), string(diffBytes), rec.Note, rec.Reviewer, createdAt)
	return err
}

// UpsertCorrection idempotently inserts or updates a portable vendor learning rule by ID.
func (s *Store) UpsertCorrection(ctx context.Context, rec CorrectionRecord) error {
	beforeBytes, _ := json.Marshal(rec.BeforeData)
	if len(beforeBytes) == 0 || string(beforeBytes) == "null" {
		beforeBytes = []byte("{}")
	}
	afterBytes, _ := json.Marshal(rec.AfterData)
	if len(afterBytes) == 0 || string(afterBytes) == "null" {
		afterBytes = []byte("{}")
	}
	diffBytes, _ := json.Marshal(rec.DiffFields)
	if len(diffBytes) == 0 || string(diffBytes) == "null" {
		diffBytes = []byte("[]")
	}
	createdAt := strings.TrimSpace(rec.CreatedAt)
	if createdAt == "" {
		createdAt = nowUTC()
	}
	reviewer := strings.TrimSpace(rec.Reviewer)
	if reviewer == "" {
		reviewer = "imported"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO corrections (
			id, pipeline_name, vendor_key, document_id, before_json, after_json,
			diff_fields, note, reviewer, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			pipeline_name = excluded.pipeline_name,
			vendor_key = excluded.vendor_key,
			document_id = excluded.document_id,
			before_json = excluded.before_json,
			after_json = excluded.after_json,
			diff_fields = excluded.diff_fields,
			note = excluded.note,
			reviewer = excluded.reviewer
	`, rec.ID, rec.PipelineName, rec.VendorKey, rec.DocumentID, string(beforeBytes),
		string(afterBytes), string(diffBytes), rec.Note, reviewer, createdAt)
	return err
}

func (s *Store) ListVendorHints(ctx context.Context, pipelineName, vendorKey string, limit int) ([]plugin.CorrectionHint, error) {
	if limit <= 0 {
		limit = 3
	}
	vendorKey = strings.TrimSpace(vendorKey)
	if vendorKey == "" {
		return []plugin.CorrectionHint{}, nil
	}
	rows, err := s.roDB.QueryContext(ctx, `
		SELECT vendor_key, before_json, after_json, diff_fields, note
		FROM corrections
		WHERE pipeline_name = ? AND vendor_key = ?
		ORDER BY CASE WHEN reviewer = 'auto-self-correction' THEN 1 ELSE 0 END ASC, created_at DESC LIMIT ?
	`, pipelineName, vendorKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hints := make([]plugin.CorrectionHint, 0)
	for rows.Next() {
		var vk, beforeRaw, afterRaw, diffRaw, note string
		if err := rows.Scan(&vk, &beforeRaw, &afterRaw, &diffRaw, &note); err != nil {
			return nil, err
		}
		var beforeMap, afterMap map[string]any
		var diffFields []string
		_ = json.Unmarshal([]byte(beforeRaw), &beforeMap)
		_ = json.Unmarshal([]byte(afterRaw), &afterMap)
		_ = json.Unmarshal([]byte(diffRaw), &diffFields)
		if len(diffFields) == 0 {
			hints = append(hints, plugin.CorrectionHint{
				VendorKey:  vk,
				Note:       note,
				BeforeJSON: beforeMap,
				AfterJSON:  afterMap,
			})
			continue
		}
		for _, field := range diffFields {
			hints = append(hints, plugin.CorrectionHint{
				VendorKey:   vk,
				Field:       field,
				BeforeValue: beforeMap[field],
				AfterValue:  afterMap[field],
				Note:        note,
				BeforeJSON:  beforeMap,
				AfterJSON:   afterMap,
			})
		}
	}
	return hints, rows.Err()
}

func (s *Store) ListDistinctVendorKeys(ctx context.Context, pipelineName string, limit int) ([]string, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.roDB.QueryContext(ctx, `
		SELECT vendor_key
		FROM corrections
		WHERE pipeline_name = ? AND vendor_key != '' AND vendor_key != 'default_vendor'
		GROUP BY vendor_key
		ORDER BY MAX(created_at) DESC
		LIMIT ?
	`, pipelineName, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var vk string
		if err := rows.Scan(&vk); err != nil {
			return nil, err
		}
		out = append(out, vk)
	}
	return out, rows.Err()
}

func (s *Store) ListCorrections(ctx context.Context, pipelineName string, limit int) ([]CorrectionRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return s.ListCorrectionsFiltered(ctx, pipelineName, "", limit)
}

// ListCorrectionsFiltered lists vendor learning rules with optional pipeline and vendor_key filters.
// Passing limit <= 0 returns all matching rows (for full context exports).
func (s *Store) ListCorrectionsFiltered(ctx context.Context, pipelineName, vendorKey string, limit int) ([]CorrectionRecord, error) {
	query := `
		SELECT id, pipeline_name, vendor_key, document_id, before_json, after_json,
		       diff_fields, note, reviewer, created_at
		FROM corrections
	`
	conds := []string{}
	args := []any{}
	if strings.TrimSpace(pipelineName) != "" {
		conds = append(conds, "pipeline_name = ?")
		args = append(args, strings.TrimSpace(pipelineName))
	}
	if strings.TrimSpace(vendorKey) != "" {
		conds = append(conds, "vendor_key = ?")
		args = append(args, strings.TrimSpace(vendorKey))
	}
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY created_at DESC, id ASC"
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}

	rows, err := s.roDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CorrectionRecord, 0)
	for rows.Next() {
		var r CorrectionRecord
		var beforeRaw, afterRaw, diffRaw string
		if err := rows.Scan(&r.ID, &r.PipelineName, &r.VendorKey, &r.DocumentID, &beforeRaw, &afterRaw, &diffRaw, &r.Note, &r.Reviewer, &r.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(beforeRaw), &r.BeforeData)
		_ = json.Unmarshal([]byte(afterRaw), &r.AfterData)
		_ = json.Unmarshal([]byte(diffRaw), &r.DiffFields)
		if r.BeforeData == nil {
			r.BeforeData = map[string]any{}
		}
		if r.AfterData == nil {
			r.AfterData = map[string]any{}
		}
		if r.DiffFields == nil {
			r.DiffFields = []string{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeleteCorrection(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM corrections WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListDeliveries(ctx context.Context, pipelineName string, limit int) ([]DeliveryRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `
		SELECT d.id, d.document_id, d.idempotency_key, d.sink_type, d.status,
		       d.attempts, d.status_code, d.detail, d.last_error, d.created_at, d.updated_at
		FROM deliveries d
		JOIN documents doc ON doc.id = d.document_id
	`
	args := []any{}
	if pipelineName != "" {
		query += " WHERE doc.pipeline_name = ?"
		args = append(args, pipelineName)
	}
	query += " ORDER BY d.updated_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.roDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DeliveryRecord, 0)
	for rows.Next() {
		var r DeliveryRecord
		if err := rows.Scan(&r.ID, &r.DocumentID, &r.IdempotencyKey, &r.SinkType, &r.Status,
			&r.Attempts, &r.StatusCode, &r.Detail, &r.LastError, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListRetryableDeliveries(ctx context.Context, maxAttempts int, limit int) ([]DeliveryRecord, error) {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	if limit <= 0 || limit > 200 {
		limit = 25
	}
	rows, err := s.roDB.QueryContext(ctx, `
		SELECT d.id, d.document_id, d.idempotency_key, d.sink_type, d.status,
		       d.attempts, d.status_code, d.detail, d.last_error, d.created_at, d.updated_at
		FROM deliveries d
		JOIN documents doc ON doc.id = d.document_id
		WHERE d.status = ? AND doc.status = ? AND d.attempts < ?
		  AND d.status_code NOT IN (400, 401, 403, 404, 422)
		ORDER BY d.attempts ASC, d.updated_at ASC
		LIMIT ?
	`, StatusDeliveryFailed, StatusDeliveryFailed, maxAttempts, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DeliveryRecord, 0)
	for rows.Next() {
		var r DeliveryRecord
		if err := rows.Scan(&r.ID, &r.DocumentID, &r.IdempotencyKey, &r.SinkType, &r.Status,
			&r.Attempts, &r.StatusCode, &r.Detail, &r.LastError, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpsertDelivery(ctx context.Context, rec DeliveryRecord) error {
	now := nowUTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO deliveries (
			id, document_id, idempotency_key, sink_type, status, attempts,
			status_code, detail, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(idempotency_key, sink_type) DO UPDATE SET
			document_id = excluded.document_id,
			status = excluded.status,
			attempts = CASE WHEN deliveries.document_id != excluded.document_id THEN 1 ELSE deliveries.attempts + 1 END,
			status_code = excluded.status_code,
			detail = excluded.detail,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at
	`, rec.ID, rec.DocumentID, rec.IdempotencyKey, rec.SinkType, rec.Status, rec.Attempts,
		rec.StatusCode, rec.Detail, rec.LastError, now, now)
	return err
}

func (s *Store) GetMetrics(ctx context.Context, pipelineName string) (Metrics, error) {
	var m Metrics
	filter := ""
	args := []any{}
	if pipelineName != "" {
		filter = " WHERE pipeline_name = ?"
		args = append(args, pipelineName)
	}
	rows, err := s.roDB.QueryContext(ctx, `SELECT status, COUNT(1) FROM documents`+filter+` GROUP BY status`, args...)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var cnt int
		if err := rows.Scan(&st, &cnt); err != nil {
			return m, err
		}
		m.TotalDocuments += cnt
		switch st {
		case StatusNeedsReview:
			m.NeedsReview += cnt
		case StatusApprovedAuto:
			m.AutoApproved += cnt
		case StatusApprovedHuman:
			m.HumanApproved += cnt
		case StatusDelivered:
			m.Delivered += cnt
		case StatusRejected:
			m.Rejected += cnt
		case StatusDeliveryFailed:
			m.DeliveryFailed += cnt
		}
	}
	// Accurately count delivered docs that were straight-through auto-approved using the same roDB pool.
	var autoDelivered int
	if pipelineName != "" {
		_ = s.roDB.QueryRowContext(ctx, `
			SELECT COUNT(1) FROM documents d
			WHERE d.pipeline_name = ? AND d.status = ?
			  AND (
			    EXISTS (SELECT 1 FROM audit_events a WHERE a.document_id = d.id AND a.action = 'document_auto_approved')
			    OR (
			      NOT EXISTS (SELECT 1 FROM audit_events a WHERE a.document_id = d.id AND a.action IN ('document_approved', 'document_auto_approved'))
			      AND NOT EXISTS (SELECT 1 FROM corrections c WHERE c.document_id = d.id)
			    )
			  )
		`, pipelineName, StatusDelivered).Scan(&autoDelivered)
		_ = s.roDB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT document_id) FROM audit_events WHERE pipeline_name = ? AND action = 'prompt_injection_quarantined'`, pipelineName).Scan(&m.Quarantined)
		_ = s.roDB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT document_id) FROM audit_events WHERE pipeline_name = ? AND action = 'self_correction_attempted'`, pipelineName).Scan(&m.SelfCorrected)
		_ = s.roDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM corrections WHERE pipeline_name = ?`, pipelineName).Scan(&m.TotalCorrections)
		_ = s.roDB.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(e.token_cost_usd), 0)
			FROM extractions e JOIN documents d ON d.id = e.document_id
			WHERE d.pipeline_name = ?
		`, pipelineName).Scan(&m.TotalCostUSD)
	} else {
		_ = s.roDB.QueryRowContext(ctx, `
			SELECT COUNT(1) FROM documents d
			WHERE d.status = ?
			  AND (
			    EXISTS (SELECT 1 FROM audit_events a WHERE a.document_id = d.id AND a.action = 'document_auto_approved')
			    OR (
			      NOT EXISTS (SELECT 1 FROM audit_events a WHERE a.document_id = d.id AND a.action IN ('document_approved', 'document_auto_approved'))
			      AND NOT EXISTS (SELECT 1 FROM corrections c WHERE c.document_id = d.id)
			    )
			  )
		`, StatusDelivered).Scan(&autoDelivered)
		_ = s.roDB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT document_id) FROM audit_events WHERE action = 'prompt_injection_quarantined'`).Scan(&m.Quarantined)
		_ = s.roDB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT document_id) FROM audit_events WHERE action = 'self_correction_attempted'`).Scan(&m.SelfCorrected)
		_ = s.roDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM corrections`).Scan(&m.TotalCorrections)
		_ = s.roDB.QueryRowContext(ctx, `SELECT COALESCE(SUM(token_cost_usd), 0) FROM extractions`).Scan(&m.TotalCostUSD)
	}
	if autoDelivered > m.Delivered {
		autoDelivered = m.Delivered
	}
	m.AutoApproved += autoDelivered
	humanDelivered := m.Delivered - autoDelivered
	if humanDelivered < 0 {
		humanDelivered = 0
	}
	m.HumanApproved += humanDelivered
	if m.TotalDocuments > 0 {
		m.STPRate = float64(m.AutoApproved) / float64(m.TotalDocuments)
		if m.STPRate > 1.0 {
			m.STPRate = 1.0
		}
	}
	return m, nil
}
