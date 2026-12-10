package sink

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/tapis-dev/tapis/internal/pathguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
)

var safeTableIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

func pgIdent(name string) string {
	return pgx.Identifier{name}.Sanitize()
}

// PostgresSink delivers validated records idempotently into PostgreSQL using
// either JSONB mode or ACID relational parent + child table mapping.
type PostgresSink struct {
	DSN             string
	Table           string
	PipelineName    string
	ColumnMap       map[string]string
	ChildTable      string
	ChildArrayField string
	ChildForeignKey string
	ChildColumns    map[string]string
	LocalOnly       bool
}

func NewPostgresFromConfig(pipelineName string, cfg pipeline.SinkConfig) (*PostgresSink, error) {
	resolved := strings.TrimSpace(cfg.DSN)
	if resolved == "" && strings.TrimSpace(cfg.DSNEnv) != "" {
		v, err := pathguard.ResolveSecretEnv(cfg.DSNEnv)
		if err != nil {
			return nil, fmt.Errorf("postgres sink dsn_env: %w", err)
		}
		resolved = strings.TrimSpace(v)
	}
	if !safeTableIdent.MatchString(cfg.Table) {
		return nil, fmt.Errorf("invalid postgres table identifier %q", cfg.Table)
	}
	if cfg.ChildTable != "" && !safeTableIdent.MatchString(cfg.ChildTable) {
		return nil, fmt.Errorf("invalid postgres child_table identifier %q", cfg.ChildTable)
	}
	fk := cfg.ChildForeignKey
	if fk == "" {
		fk = "parent_idempotency_key"
	}
	if !safeTableIdent.MatchString(fk) {
		return nil, fmt.Errorf("invalid postgres child_foreign_key identifier %q", fk)
	}
	parentBuiltins := map[string]bool{
		"idempotency_key": true,
		"pipeline_name":   true,
		"payload":         true,
		"delivered_at":    true,
	}
	for col := range cfg.ColumnMap {
		if !safeTableIdent.MatchString(col) {
			return nil, fmt.Errorf("invalid postgres column identifier %q", col)
		}
		if parentBuiltins[strings.ToLower(col)] {
			return nil, fmt.Errorf("postgres column_map key %q collides with built-in column", col)
		}
	}
	childBuiltins := map[string]bool{
		strings.ToLower(fk): true,
		"line_index":        true,
		"payload":           true,
		"delivered_at":      true,
	}
	for col := range cfg.ChildColumns {
		if !safeTableIdent.MatchString(col) {
			return nil, fmt.Errorf("invalid postgres child column identifier %q", col)
		}
		if childBuiltins[strings.ToLower(col)] {
			return nil, fmt.Errorf("postgres child_columns key %q collides with built-in column", col)
		}
	}
	return &PostgresSink{
		DSN:             resolved,
		Table:           cfg.Table,
		PipelineName:    pipelineName,
		ColumnMap:       cfg.ColumnMap,
		ChildTable:      cfg.ChildTable,
		ChildArrayField: cfg.ChildArrayField,
		ChildForeignKey: fk,
		ChildColumns:    cfg.ChildColumns,
	}, nil
}

// NewPostgres constructs a JSONB PostgresSink directly (backward-compatible helper).
func NewPostgres(dsn, dsnEnv, table, pipelineName string) (*PostgresSink, error) {
	return NewPostgresFromConfig(pipelineName, pipeline.SinkConfig{
		DSN:    dsn,
		DSNEnv: dsnEnv,
		Table:  table,
	})
}

func (p *PostgresSink) Name() string { return "postgres" }

func (p *PostgresSink) Deliver(ctx context.Context, idempotencyKey string, data map[string]any) (plugin.DeliveryResult, error) {
	if p.DSN == "" {
		return plugin.DeliveryResult{
			SinkType:       p.Name(),
			IdempotencyKey: idempotencyKey,
		}, fmt.Errorf("postgres sink DSN is empty")
	}

	pool, poolKey, releasePool, err := getPooledPostgres(ctx, p.DSN, p.LocalOnly)
	if err != nil {
		return plugin.DeliveryResult{
			SinkType:       p.Name(),
			IdempotencyKey: idempotencyKey,
		}, err
	}
	defer releasePool()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("connect postgres: %w", redactDSNError(err, p.DSN))
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qParent := pgIdent(p.Table)
	extraCols := sortedKeys(p.ColumnMap)
	var childCols []string
	if p.ChildTable != "" && p.ChildArrayField != "" {
		childCols = sortedKeys(p.ChildColumns)
	}
	ddlKey := schemaCacheKey(poolKey, p.Table, extraCols, p.ChildTable, p.ChildForeignKey, childCols)

	// 1. Ensure parent (+ optional child) tables and mapped columns exist once per schema signature.
	if !isSchemaReady(ddlKey) {
		colDefs := []string{
			`"idempotency_key" TEXT PRIMARY KEY`,
			`"pipeline_name" TEXT NOT NULL`,
			`"payload" JSONB NOT NULL`,
			`"delivered_at" TIMESTAMPTZ NOT NULL DEFAULT NOW()`,
		}
		for _, col := range extraCols {
			colDefs = append(colDefs, pgIdent(col)+" TEXT")
		}
		createParent := fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (%s)", qParent, strings.Join(colDefs, ", "))
		if _, err := tx.Exec(ctx, createParent); err != nil {
			return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure parent table: %w", err)
		}
		for _, col := range extraCols {
			alter := fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s TEXT", qParent, pgIdent(col))
			if _, err := tx.Exec(ctx, alter); err != nil {
				return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("evolve parent column %s: %w", col, err)
			}
		}
		if p.ChildTable != "" && p.ChildArrayField != "" {
			qChild := pgIdent(p.ChildTable)
			qFK := pgIdent(p.ChildForeignKey)
			childDefs := []string{
				qFK + " TEXT NOT NULL",
				`"line_index" INTEGER NOT NULL`,
				`"payload" JSONB NOT NULL`,
				fmt.Sprintf(`PRIMARY KEY (%s, "line_index")`, qFK),
			}
			for _, c := range childCols {
				childDefs = append(childDefs, pgIdent(c)+" TEXT")
			}
			createChild := fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (%s)", qChild, strings.Join(childDefs, ", "))
			if _, err := tx.Exec(ctx, createChild); err != nil {
				return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure child table: %w", err)
			}
			for _, c := range childCols {
				alter := fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s TEXT", qChild, pgIdent(c))
				if _, err := tx.Exec(ctx, alter); err != nil {
					return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("evolve child column %s: %w", c, err)
				}
			}
		}
	}

	payloadJSON, err := json.Marshal(data)
	if err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, err
	}
	safePayloadJSON := strings.ReplaceAll(string(payloadJSON), `\u0000`, "")

	safeIdemKey := strings.ReplaceAll(idempotencyKey, "\x00", "")
	insertCols := []string{`"idempotency_key"`, `"pipeline_name"`, `"payload"`}
	placeholders := []string{"$1", "$2", "$3::jsonb"}
	updates := []string{`"payload" = EXCLUDED."payload"`, `"delivered_at" = NOW()`}
	args := []any{safeIdemKey, p.PipelineName, safePayloadJSON}

	for _, col := range extraCols {
		srcField := p.ColumnMap[col]
		qCol := pgIdent(col)
		insertCols = append(insertCols, qCol)
		args = append(args, formatSQLScalar(data[srcField]))
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		updates = append(updates, fmt.Sprintf("%s = EXCLUDED.%s", qCol, qCol))
	}

	upsertParent := fmt.Sprintf(
		`INSERT INTO %s (%s, "delivered_at") VALUES (%s, NOW()) ON CONFLICT ("idempotency_key") DO UPDATE SET %s`,
		qParent, strings.Join(insertCols, ", "), strings.Join(placeholders, ", "), strings.Join(updates, ", "),
	)
	if _, err := tx.Exec(ctx, upsertParent, args...); err != nil {
		invalidateSchemaReady(ddlKey)
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("upsert parent row: %w", err)
	}

	// 2. Optional relational child table sync (idempotent delete-then-insert inside same ACID transaction).
	childCount := 0
	if p.ChildTable != "" && p.ChildArrayField != "" {
		qChild := pgIdent(p.ChildTable)
		qFK := pgIdent(p.ChildForeignKey)
		if _, err := tx.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s = $1", qChild, qFK), safeIdemKey); err != nil {
			invalidateSchemaReady(ddlKey)
			return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("reset child rows: %w", err)
		}
		items := extractRowMaps(data[p.ChildArrayField])
		for idx, itemMap := range items {
			itemJSON, _ := json.Marshal(itemMap)
			safeItemJSON := strings.ReplaceAll(string(itemJSON), `\u0000`, "")
			cCols := []string{qFK, `"line_index"`, `"payload"`}
			cPlace := []string{"$1", "$2", "$3::jsonb"}
			cArgs := []any{safeIdemKey, idx, safeItemJSON}
			for _, col := range childCols {
				cCols = append(cCols, pgIdent(col))
				cArgs = append(cArgs, formatSQLScalar(itemMap[p.ChildColumns[col]]))
				cPlace = append(cPlace, fmt.Sprintf("$%d", len(cArgs)))
			}
			insChild := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qChild, strings.Join(cCols, ", "), strings.Join(cPlace, ", "))
			if _, err := tx.Exec(ctx, insChild, cArgs...); err != nil {
				invalidateSchemaReady(ddlKey)
				return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("insert child row %d: %w", idx, err)
			}
			childCount++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, err
	}
	markSchemaReady(ddlKey)

	detail := "upserted into postgres table " + p.Table
	if childCount > 0 {
		detail += fmt.Sprintf(" (+ %d rows in %s)", childCount, p.ChildTable)
	}
	return plugin.DeliveryResult{
		SinkType:       p.Name(),
		IdempotencyKey: idempotencyKey,
		StatusCode:     200,
		Detail:         detail,
	}, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
