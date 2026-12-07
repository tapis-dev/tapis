package sink

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
)

var safeTableIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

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
}

func NewPostgresFromConfig(pipelineName string, cfg pipeline.SinkConfig) (*PostgresSink, error) {
	resolved := strings.TrimSpace(cfg.DSN)
	if resolved == "" && strings.TrimSpace(cfg.DSNEnv) != "" {
		resolved = strings.TrimSpace(os.Getenv(cfg.DSNEnv))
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
	for col := range cfg.ColumnMap {
		if !safeTableIdent.MatchString(col) {
			return nil, fmt.Errorf("invalid postgres column identifier %q", col)
		}
	}
	for col := range cfg.ChildColumns {
		if !safeTableIdent.MatchString(col) {
			return nil, fmt.Errorf("invalid postgres child column identifier %q", col)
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

	conn, err := pgx.Connect(ctx, p.DSN)
	if err != nil {
		return plugin.DeliveryResult{
			SinkType:       p.Name(),
			IdempotencyKey: idempotencyKey,
		}, fmt.Errorf("connect postgres: %w", err)
	}
	defer conn.Close(ctx)

	tx, err := conn.Begin(ctx)
	if err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 1. Ensure parent table exists (with optional mapped typed columns + raw payload JSONB).
	extraCols := sortedKeys(p.ColumnMap)
	colDefs := []string{
		"idempotency_key TEXT PRIMARY KEY",
		"pipeline_name TEXT NOT NULL",
		"payload JSONB NOT NULL",
		"delivered_at TIMESTAMPTZ NOT NULL DEFAULT NOW()",
	}
	for _, col := range extraCols {
		colDefs = append(colDefs, col+" TEXT")
	}
	createParent := fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (%s)", p.Table, strings.Join(colDefs, ", "))
	if _, err := tx.Exec(ctx, createParent); err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure parent table: %w", err)
	}

	payloadJSON, err := json.Marshal(data)
	if err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, err
	}

	insertCols := []string{"idempotency_key", "pipeline_name", "payload"}
	placeholders := []string{"$1", "$2", "$3::jsonb"}
	updates := []string{"payload = EXCLUDED.payload", "delivered_at = NOW()"}
	args := []any{idempotencyKey, p.PipelineName, string(payloadJSON)}

	for _, col := range extraCols {
		srcField := p.ColumnMap[col]
		insertCols = append(insertCols, col)
		args = append(args, fmt.Sprint(data[srcField]))
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		updates = append(updates, fmt.Sprintf("%s = EXCLUDED.%s", col, col))
	}

	upsertParent := fmt.Sprintf(
		"INSERT INTO %s (%s, delivered_at) VALUES (%s, NOW()) ON CONFLICT (idempotency_key) DO UPDATE SET %s",
		p.Table, strings.Join(insertCols, ", "), strings.Join(placeholders, ", "), strings.Join(updates, ", "),
	)
	if _, err := tx.Exec(ctx, upsertParent, args...); err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("upsert parent row: %w", err)
	}

	// 2. Optional relational child table sync (idempotent delete-then-insert inside same ACID transaction).
	childCount := 0
	if p.ChildTable != "" && p.ChildArrayField != "" {
		childCols := sortedKeys(p.ChildColumns)
		childDefs := []string{
			p.ChildForeignKey + " TEXT NOT NULL",
			"line_index INTEGER NOT NULL",
			"payload JSONB NOT NULL",
			fmt.Sprintf("PRIMARY KEY (%s, line_index)", p.ChildForeignKey),
		}
		for _, c := range childCols {
			childDefs = append(childDefs, c+" TEXT")
		}
		createChild := fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (%s)", p.ChildTable, strings.Join(childDefs, ", "))
		if _, err := tx.Exec(ctx, createChild); err != nil {
			return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure child table: %w", err)
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s = $1", p.ChildTable, p.ChildForeignKey), idempotencyKey); err != nil {
			return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("reset child rows: %w", err)
		}
		if rawArr, ok := data[p.ChildArrayField].([]any); ok {
			for idx, rawItem := range rawArr {
				itemMap, _ := rawItem.(map[string]any)
				itemJSON, _ := json.Marshal(rawItem)
				cCols := []string{p.ChildForeignKey, "line_index", "payload"}
				cPlace := []string{"$1", "$2", "$3::jsonb"}
				cArgs := []any{idempotencyKey, idx, string(itemJSON)}
				for _, col := range childCols {
					cCols = append(cCols, col)
					cArgs = append(cArgs, fmt.Sprint(itemMap[p.ChildColumns[col]]))
					cPlace = append(cPlace, fmt.Sprintf("$%d", len(cArgs)))
				}
				insChild := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", p.ChildTable, strings.Join(cCols, ", "), strings.Join(cPlace, ", "))
				if _, err := tx.Exec(ctx, insChild, cArgs...); err != nil {
					return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("insert child row %d: %w", idx, err)
				}
				childCount++
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, err
	}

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
