package sink

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/tapis-dev/tapis/internal/plugin"
)

var safeTableIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// PostgresSink delivers validated records idempotently into a PostgreSQL table
// using INSERT ... ON CONFLICT (idempotency_key) DO UPDATE.
type PostgresSink struct {
	DSN          string
	Table        string
	PipelineName string
}

func NewPostgres(dsn, dsnEnv, table, pipelineName string) (*PostgresSink, error) {
	resolved := strings.TrimSpace(dsn)
	if resolved == "" && strings.TrimSpace(dsnEnv) != "" {
		resolved = strings.TrimSpace(os.Getenv(dsnEnv))
	}
	if !safeTableIdent.MatchString(table) {
		return nil, fmt.Errorf("invalid postgres table identifier %q", table)
	}
	return &PostgresSink{
		DSN:          resolved,
		Table:        table,
		PipelineName: pipelineName,
	}, nil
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

	createDDL := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			idempotency_key TEXT PRIMARY KEY,
			pipeline_name   TEXT NOT NULL,
			payload         JSONB NOT NULL,
			delivered_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`, p.Table)
	if _, err := conn.Exec(ctx, createDDL); err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure table %s: %w", p.Table, err)
	}

	payloadJSON, err := json.Marshal(data)
	if err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, err
	}

	upsertSQL := fmt.Sprintf(`
		INSERT INTO %s (idempotency_key, pipeline_name, payload, delivered_at)
		VALUES ($1, $2, $3::jsonb, NOW())
		ON CONFLICT (idempotency_key) DO UPDATE SET
			payload = EXCLUDED.payload,
			delivered_at = NOW()
	`, p.Table)
	if _, err := conn.Exec(ctx, upsertSQL, idempotencyKey, p.PipelineName, string(payloadJSON)); err != nil {
		return plugin.DeliveryResult{SinkType: p.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("upsert postgres row: %w", err)
	}

	return plugin.DeliveryResult{
		SinkType:       p.Name(),
		IdempotencyKey: idempotencyKey,
		StatusCode:     200,
		Detail:         "upserted into postgres table " + p.Table,
	}, nil
}
