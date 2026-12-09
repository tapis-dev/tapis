package sink

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/pathguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
)

type netConn = net.Conn

type mssqlSafeDialer struct {
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

func (d mssqlSafeDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return d.dial(ctx, network, addr)
}

func mssqlIdent(name string) string {
	return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
}

// MSSQLSink delivers validated records idempotently into Microsoft SQL Server / Azure SQL
// using either JSON payload mode or ACID relational parent + child table mapping.
type MSSQLSink struct {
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

func NewMSSQLFromConfig(pipelineName string, cfg pipeline.SinkConfig) (*MSSQLSink, error) {
	resolved := strings.TrimSpace(cfg.DSN)
	if resolved == "" && strings.TrimSpace(cfg.DSNEnv) != "" {
		v, err := pathguard.ResolveSecretEnv(cfg.DSNEnv)
		if err != nil {
			return nil, fmt.Errorf("mssql sink dsn_env: %w", err)
		}
		resolved = strings.TrimSpace(v)
	}
	if !safeTableIdent.MatchString(cfg.Table) {
		return nil, fmt.Errorf("invalid mssql table identifier %q", cfg.Table)
	}
	if cfg.ChildTable != "" && !safeTableIdent.MatchString(cfg.ChildTable) {
		return nil, fmt.Errorf("invalid mssql child_table identifier %q", cfg.ChildTable)
	}
	fk := cfg.ChildForeignKey
	if fk == "" {
		fk = "parent_idempotency_key"
	}
	if !safeTableIdent.MatchString(fk) {
		return nil, fmt.Errorf("invalid mssql child_foreign_key identifier %q", fk)
	}
	parentBuiltins := map[string]bool{
		"idempotency_key": true,
		"pipeline_name":   true,
		"payload":         true,
		"delivered_at":    true,
	}
	for col := range cfg.ColumnMap {
		if !safeTableIdent.MatchString(col) {
			return nil, fmt.Errorf("invalid mssql column identifier %q", col)
		}
		if parentBuiltins[strings.ToLower(col)] {
			return nil, fmt.Errorf("mssql column_map key %q collides with built-in column", col)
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
			return nil, fmt.Errorf("invalid mssql child column identifier %q", col)
		}
		if childBuiltins[strings.ToLower(col)] {
			return nil, fmt.Errorf("mssql child_columns key %q collides with built-in column", col)
		}
	}
	return &MSSQLSink{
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

func (m *MSSQLSink) Name() string { return "mssql" }

func (m *MSSQLSink) Deliver(ctx context.Context, idempotencyKey string, data map[string]any) (plugin.DeliveryResult, error) {
	if m.DSN == "" {
		return plugin.DeliveryResult{
			SinkType:       m.Name(),
			IdempotencyKey: idempotencyKey,
		}, fmt.Errorf("mssql sink DSN is empty")
	}

	if !safeTableIdent.MatchString(m.Table) {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("invalid mssql table identifier %q", m.Table)
	}
	connector, err := mssql.NewConnector(m.DSN)
	if err != nil {
		return plugin.DeliveryResult{
			SinkType:       m.Name(),
			IdempotencyKey: idempotencyKey,
		}, fmt.Errorf("parse mssql dsn: %w", redactDSNError(err, m.DSN))
	}
	connector.Dialer = mssqlSafeDialer{
		dial: netguard.SafeDialContext(10*time.Second, m.LocalOnly),
	}

	db := sql.OpenDB(connector)
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		return plugin.DeliveryResult{
			SinkType:       m.Name(),
			IdempotencyKey: idempotencyKey,
		}, fmt.Errorf("connect mssql: %w", redactDSNError(err, m.DSN))
	}

	qParent := "[dbo]." + mssqlIdent(m.Table)
	extraCols := sortedKeys(m.ColumnMap)

	// 1. Ensure parent table and mapped columns exist before opening DML transaction.
	colDefs := []string{
		"[idempotency_key] NVARCHAR(255) NOT NULL PRIMARY KEY",
		"[pipeline_name] NVARCHAR(191) NOT NULL",
		"[payload] NVARCHAR(MAX) NOT NULL",
		"[delivered_at] DATETIME2 NOT NULL DEFAULT SYSUTCDATETIME()",
	}
	for _, col := range extraCols {
		colDefs = append(colDefs, mssqlIdent(col)+" NVARCHAR(MAX) NULL")
	}
	createParent := fmt.Sprintf(
		"IF OBJECT_ID(N'dbo.%s', N'U') IS NULL CREATE TABLE %s (%s)",
		mssqlIdent(m.Table), qParent, strings.Join(colDefs, ", "),
	)
	if _, err := db.ExecContext(ctx, createParent); err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure parent table: %w", err)
	}
	for _, col := range extraCols {
		alter := fmt.Sprintf(
			"IF COL_LENGTH(N'dbo.%s', N'%s') IS NULL ALTER TABLE %s ADD %s NVARCHAR(MAX) NULL",
			mssqlIdent(m.Table), col, qParent, mssqlIdent(col),
		)
		if _, err := db.ExecContext(ctx, alter); err != nil {
			return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("evolve parent column %s: %w", col, err)
		}
	}

	var childCols []string
	if m.ChildTable != "" && m.ChildArrayField != "" {
		qChild := "[dbo]." + mssqlIdent(m.ChildTable)
		qFK := mssqlIdent(m.ChildForeignKey)
		childCols = sortedKeys(m.ChildColumns)
		childDefs := []string{
			qFK + " NVARCHAR(255) NOT NULL",
			"[line_index] INT NOT NULL",
			"[payload] NVARCHAR(MAX) NOT NULL",
			fmt.Sprintf("PRIMARY KEY (%s, [line_index])", qFK),
		}
		for _, c := range childCols {
			childDefs = append(childDefs, mssqlIdent(c)+" NVARCHAR(MAX) NULL")
		}
		createChild := fmt.Sprintf(
			"IF OBJECT_ID(N'dbo.%s', N'U') IS NULL CREATE TABLE %s (%s)",
			mssqlIdent(m.ChildTable), qChild, strings.Join(childDefs, ", "),
		)
		if _, err := db.ExecContext(ctx, createChild); err != nil {
			return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure child table: %w", err)
		}
		for _, c := range childCols {
			alter := fmt.Sprintf(
				"IF COL_LENGTH(N'dbo.%s', N'%s') IS NULL ALTER TABLE %s ADD %s NVARCHAR(MAX) NULL",
				mssqlIdent(m.ChildTable), c, qChild, mssqlIdent(c),
			)
			if _, err := db.ExecContext(ctx, alter); err != nil {
				return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("evolve child column %s: %w", c, err)
			}
		}
	}

	payloadJSON, err := json.Marshal(data)
	if err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, err
	}
	safePayloadJSON := strings.ReplaceAll(string(payloadJSON), `\u0000`, "")
	safeIdemKey := strings.ReplaceAll(idempotencyKey, "\x00", "")

	// 2. Execute idempotent MERGE (with HOLDLOCK) + child table sync in a single ACID transaction.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, err
	}
	defer func() { _ = tx.Rollback() }()

	selectCols := []string{"@p1 AS [idempotency_key]", "@p2 AS [pipeline_name]", "@p3 AS [payload]"}
	updateSets := []string{
		"[pipeline_name] = source.[pipeline_name]",
		"[payload] = source.[payload]",
		"[delivered_at] = SYSUTCDATETIME()",
	}
	insertCols := []string{"[idempotency_key]", "[pipeline_name]", "[payload]", "[delivered_at]"}
	insertVals := []string{"source.[idempotency_key]", "source.[pipeline_name]", "source.[payload]", "SYSUTCDATETIME()"}
	args := []any{safeIdemKey, m.PipelineName, safePayloadJSON}

	for _, col := range extraCols {
		qCol := mssqlIdent(col)
		args = append(args, formatSQLScalar(data[m.ColumnMap[col]]))
		param := fmt.Sprintf("@p%d", len(args))
		selectCols = append(selectCols, fmt.Sprintf("%s AS %s", param, qCol))
		updateSets = append(updateSets, fmt.Sprintf("%s = source.%s", qCol, qCol))
		insertCols = append(insertCols, qCol)
		insertVals = append(insertVals, "source."+qCol)
	}

	mergeSQL := fmt.Sprintf(
		"MERGE %s WITH (HOLDLOCK) AS target "+
			"USING (SELECT %s) AS source "+
			"ON target.[idempotency_key] = source.[idempotency_key] "+
			"WHEN MATCHED THEN UPDATE SET %s "+
			"WHEN NOT MATCHED THEN INSERT (%s) VALUES (%s);",
		qParent,
		strings.Join(selectCols, ", "),
		strings.Join(updateSets, ", "),
		strings.Join(insertCols, ", "),
		strings.Join(insertVals, ", "),
	)
	if _, err := tx.ExecContext(ctx, mergeSQL, args...); err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("merge parent row: %w", err)
	}

	childCount := 0
	if m.ChildTable != "" && m.ChildArrayField != "" {
		qChild := "[dbo]." + mssqlIdent(m.ChildTable)
		qFK := mssqlIdent(m.ChildForeignKey)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s = @p1", qChild, qFK), safeIdemKey); err != nil {
			return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("reset child rows: %w", err)
		}
		items := extractRowMaps(data[m.ChildArrayField])
		for idx, itemMap := range items {
			itemJSON, _ := json.Marshal(itemMap)
			cCols := []string{qFK, "[line_index]", "[payload]"}
			cPlace := []string{"@p1", "@p2", "@p3"}
			cArgs := []any{safeIdemKey, idx, strings.ReplaceAll(string(itemJSON), `\u0000`, "")}
			for _, col := range childCols {
				cCols = append(cCols, mssqlIdent(col))
				cArgs = append(cArgs, formatSQLScalar(itemMap[m.ChildColumns[col]]))
				cPlace = append(cPlace, fmt.Sprintf("@p%d", len(cArgs)))
			}
			insChild := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qChild, strings.Join(cCols, ", "), strings.Join(cPlace, ", "))
			if _, err := tx.ExecContext(ctx, insChild, cArgs...); err != nil {
				return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("insert child row %d: %w", idx, err)
			}
			childCount++
		}
	}

	if err := tx.Commit(); err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, err
	}

	detail := "merged into mssql table " + m.Table
	if childCount > 0 {
		detail += fmt.Sprintf(" (+ %d rows in %s)", childCount, m.ChildTable)
	}
	return plugin.DeliveryResult{
		SinkType:       m.Name(),
		IdempotencyKey: idempotencyKey,
		StatusCode:     200,
		Detail:         detail,
	}, nil
}
