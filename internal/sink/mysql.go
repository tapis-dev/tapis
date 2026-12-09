package sink

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/pathguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
)

const (
	mysqlDialNetAll       = "tapis_netguard_tcp"
	mysqlDialNetLocalOnly = "tapis_netguard_local_tcp"
)

var registerMySQLDialersOnce sync.Once

func ensureMySQLDialersRegistered() {
	registerMySQLDialersOnce.Do(func() {
		dialAll := netguard.SafeDialContext(10*time.Second, false)
		dialLocal := netguard.SafeDialContext(10*time.Second, true)
		mysql.RegisterDialContext(mysqlDialNetAll, func(ctx context.Context, addr string) (netConn, error) {
			return dialAll(ctx, "tcp", addr)
		})
		mysql.RegisterDialContext(mysqlDialNetLocalOnly, func(ctx context.Context, addr string) (netConn, error) {
			return dialLocal(ctx, "tcp", addr)
		})
	})
}

func mysqlIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func redactDSNError(err error, dsn string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if trimmed := strings.TrimSpace(dsn); trimmed != "" {
		msg = strings.ReplaceAll(msg, trimmed, "<REDACTED_DSN>")
		if u, parseErr := url.Parse(trimmed); parseErr == nil && u.User != nil {
			if pw, ok := u.User.Password(); ok && pw != "" {
				msg = strings.ReplaceAll(msg, pw, "<REDACTED>")
			}
		}
		if cfg, parseErr := mysql.ParseDSN(trimmed); parseErr == nil && cfg.Passwd != "" {
			msg = strings.ReplaceAll(msg, cfg.Passwd, "<REDACTED>")
		}
	}
	return errors.New(msg)
}

// MySQLSink delivers validated records idempotently into MySQL / MariaDB / TiDB
// using either JSON payload mode or ACID relational parent + child table mapping.
type MySQLSink struct {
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

func NewMySQLFromConfig(pipelineName string, cfg pipeline.SinkConfig) (*MySQLSink, error) {
	resolved := strings.TrimSpace(cfg.DSN)
	if resolved == "" && strings.TrimSpace(cfg.DSNEnv) != "" {
		v, err := pathguard.ResolveSecretEnv(cfg.DSNEnv)
		if err != nil {
			return nil, fmt.Errorf("mysql sink dsn_env: %w", err)
		}
		resolved = strings.TrimSpace(v)
	}
	if !safeTableIdent.MatchString(cfg.Table) {
		return nil, fmt.Errorf("invalid mysql table identifier %q", cfg.Table)
	}
	if cfg.ChildTable != "" && !safeTableIdent.MatchString(cfg.ChildTable) {
		return nil, fmt.Errorf("invalid mysql child_table identifier %q", cfg.ChildTable)
	}
	fk := cfg.ChildForeignKey
	if fk == "" {
		fk = "parent_idempotency_key"
	}
	if !safeTableIdent.MatchString(fk) {
		return nil, fmt.Errorf("invalid mysql child_foreign_key identifier %q", fk)
	}
	parentBuiltins := map[string]bool{
		"idempotency_key": true,
		"pipeline_name":   true,
		"payload":         true,
		"delivered_at":    true,
	}
	for col := range cfg.ColumnMap {
		if !safeTableIdent.MatchString(col) {
			return nil, fmt.Errorf("invalid mysql column identifier %q", col)
		}
		if parentBuiltins[strings.ToLower(col)] {
			return nil, fmt.Errorf("mysql column_map key %q collides with built-in column", col)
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
			return nil, fmt.Errorf("invalid mysql child column identifier %q", col)
		}
		if childBuiltins[strings.ToLower(col)] {
			return nil, fmt.Errorf("mysql child_columns key %q collides with built-in column", col)
		}
	}
	return &MySQLSink{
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

func (m *MySQLSink) Name() string { return "mysql" }

// parseMySQLDSN accepts either standard Go MySQL DSN (`user:pass@tcp(host:3306)/db`)
// or RFC 3986 URI format (`mysql://user:pass@host:3306/db?tls=true`).
func parseMySQLDSN(raw string) (*mysql.Config, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(trimmed), "mysql://") || strings.HasPrefix(strings.ToLower(trimmed), "mariadb://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid mysql uri format")
		}
		cfg := mysql.NewConfig()
		cfg.Net = "tcp"
		host := u.Hostname()
		port := u.Port()
		if host != "" {
			if port == "" {
				port = "3306"
			}
			cfg.Addr = net.JoinHostPort(host, port)
		}
		if u.User != nil {
			cfg.User = u.User.Username()
			if pw, ok := u.User.Password(); ok {
				cfg.Passwd = pw
			}
		}
		cfg.DBName = strings.TrimPrefix(u.Path, "/")
		if len(u.Query()) > 0 {
			for k, vals := range u.Query() {
				if len(vals) == 0 {
					continue
				}
				val := vals[0]
				switch strings.ToLower(k) {
				case "tls":
					cfg.TLSConfig = val
				case "parsetime":
					cfg.ParseTime = strings.EqualFold(val, "true")
				case "timeout":
					if d, dErr := time.ParseDuration(val); dErr == nil {
						cfg.Timeout = d
					}
				case "readtimeout":
					if d, dErr := time.ParseDuration(val); dErr == nil {
						cfg.ReadTimeout = d
					}
				case "writetimeout":
					if d, dErr := time.ParseDuration(val); dErr == nil {
						cfg.WriteTimeout = d
					}
				case "collation":
					cfg.Collation = val
				case "charset", "allowallfiles", "multistatements":
					// Ignore unsafe or driver-only URI params so they are never sent as SET SESSION SQL.
				}
			}
		}
		return cfg, nil
	}
	parsed, err := mysql.ParseDSN(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid mysql dsn format")
	}
	return parsed, nil
}

func (m *MySQLSink) Deliver(ctx context.Context, idempotencyKey string, data map[string]any) (plugin.DeliveryResult, error) {
	if m.DSN == "" {
		return plugin.DeliveryResult{
			SinkType:       m.Name(),
			IdempotencyKey: idempotencyKey,
		}, fmt.Errorf("mysql sink DSN is empty")
	}

	if !safeTableIdent.MatchString(m.Table) {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("invalid mysql table identifier %q", m.Table)
	}
	ensureMySQLDialersRegistered()
	connCfg, err := parseMySQLDSN(m.DSN)
	if err != nil {
		return plugin.DeliveryResult{
			SinkType:       m.Name(),
			IdempotencyKey: idempotencyKey,
		}, fmt.Errorf("parse mysql dsn: %w", redactDSNError(err, m.DSN))
	}
	// Hard-disable local infile reads and stacked SQL statements regardless of DSN parameters.
	connCfg.AllowAllFiles = false
	connCfg.MultiStatements = false
	if m.LocalOnly {
		connCfg.Net = mysqlDialNetLocalOnly
	} else {
		connCfg.Net = mysqlDialNetAll
	}
	if connCfg.Timeout == 0 {
		connCfg.Timeout = 10 * time.Second
	}
	connCfg.ParseTime = true

	connector, err := mysql.NewConnector(connCfg)
	if err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("create mysql connector: %w", redactDSNError(err, m.DSN))
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("connect mysql: %w", redactDSNError(err, m.DSN))
	}

	qParent := mysqlIdent(m.Table)
	extraCols := sortedKeys(m.ColumnMap)

	// 1. Run DDL before starting the DML transaction (MySQL implicitly commits on DDL).
	colDefs := []string{
		"`idempotency_key` VARCHAR(255) NOT NULL PRIMARY KEY",
		"`pipeline_name` VARCHAR(191) NOT NULL",
		"`payload` LONGTEXT NOT NULL",
		"`delivered_at` TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)",
	}
	for _, col := range extraCols {
		colDefs = append(colDefs, mysqlIdent(col)+" TEXT NULL")
	}
	createParent := fmt.Sprintf(
		"CREATE TABLE IF NOT EXISTS %s (%s) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		qParent, strings.Join(colDefs, ", "),
	)
	if _, err := db.ExecContext(ctx, createParent); err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure parent table: %w", err)
	}
	if err := ensureMySQLColumns(ctx, db, m.Table, extraCols); err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, err
	}

	var childCols []string
	if m.ChildTable != "" && m.ChildArrayField != "" {
		qChild := mysqlIdent(m.ChildTable)
		qFK := mysqlIdent(m.ChildForeignKey)
		childCols = sortedKeys(m.ChildColumns)
		childDefs := []string{
			qFK + " VARCHAR(255) NOT NULL",
			"`line_index` INT NOT NULL",
			"`payload` LONGTEXT NOT NULL",
			fmt.Sprintf("PRIMARY KEY (%s, `line_index`)", qFK),
		}
		for _, c := range childCols {
			childDefs = append(childDefs, mysqlIdent(c)+" TEXT NULL")
		}
		createChild := fmt.Sprintf(
			"CREATE TABLE IF NOT EXISTS %s (%s) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
			qChild, strings.Join(childDefs, ", "),
		)
		if _, err := db.ExecContext(ctx, createChild); err != nil {
			return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("ensure child table: %w", err)
		}
		if err := ensureMySQLColumns(ctx, db, m.ChildTable, childCols); err != nil {
			return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, err
		}
	}

	payloadJSON, err := json.Marshal(data)
	if err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, err
	}
	safePayloadJSON := strings.ReplaceAll(string(payloadJSON), `\u0000`, "")
	safeIdemKey := strings.ReplaceAll(idempotencyKey, "\x00", "")

	// 2. Execute parent upsert + child delete/insert inside one atomic ACID transaction.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, err
	}
	defer func() { _ = tx.Rollback() }()

	insertCols := []string{"`idempotency_key`", "`pipeline_name`", "`payload`"}
	placeholders := []string{"?", "?", "?"}
	updates := []string{"`pipeline_name` = VALUES(`pipeline_name`)", "`payload` = VALUES(`payload`)", "`delivered_at` = CURRENT_TIMESTAMP(6)"}
	args := []any{safeIdemKey, m.PipelineName, safePayloadJSON}

	for _, col := range extraCols {
		qCol := mysqlIdent(col)
		insertCols = append(insertCols, qCol)
		placeholders = append(placeholders, "?")
		args = append(args, formatSQLScalar(data[m.ColumnMap[col]]))
		updates = append(updates, fmt.Sprintf("%s = VALUES(%s)", qCol, qCol))
	}

	upsertParent := fmt.Sprintf(
		"INSERT INTO %s (%s, `delivered_at`) VALUES (%s, CURRENT_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE %s",
		qParent, strings.Join(insertCols, ", "), strings.Join(placeholders, ", "), strings.Join(updates, ", "),
	)
	if _, err := tx.ExecContext(ctx, upsertParent, args...); err != nil {
		return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("upsert parent row: %w", err)
	}

	childCount := 0
	if m.ChildTable != "" && m.ChildArrayField != "" {
		qChild := mysqlIdent(m.ChildTable)
		qFK := mysqlIdent(m.ChildForeignKey)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s = ?", qChild, qFK), safeIdemKey); err != nil {
			return plugin.DeliveryResult{SinkType: m.Name(), IdempotencyKey: idempotencyKey}, fmt.Errorf("reset child rows: %w", err)
		}
		items := extractRowMaps(data[m.ChildArrayField])
		for idx, itemMap := range items {
			itemJSON, _ := json.Marshal(itemMap)
			cCols := []string{qFK, "`line_index`", "`payload`"}
			cPlace := []string{"?", "?", "?"}
			cArgs := []any{safeIdemKey, idx, strings.ReplaceAll(string(itemJSON), `\u0000`, "")}
			for _, col := range childCols {
				cCols = append(cCols, mysqlIdent(col))
				cPlace = append(cPlace, "?")
				cArgs = append(cArgs, formatSQLScalar(itemMap[m.ChildColumns[col]]))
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

	detail := "upserted into mysql table " + m.Table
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

func ensureMySQLColumns(ctx context.Context, db *sql.DB, table string, cols []string) error {
	if len(cols) == 0 {
		return nil
	}
	existing := make(map[string]bool)
	rows, err := db.QueryContext(ctx, `SELECT COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`, table)
	if err != nil {
		return fmt.Errorf("inspect mysql columns for %s: %w", table, err)
	}
	for rows.Next() {
		var name string
		if scanErr := rows.Scan(&name); scanErr == nil {
			existing[strings.ToLower(name)] = true
		}
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return fmt.Errorf("read mysql columns for %s: %w", table, rowsErr)
	}

	qTable := mysqlIdent(table)
	for _, col := range cols {
		if existing[strings.ToLower(col)] {
			continue
		}
		alter := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s TEXT NULL", qTable, mysqlIdent(col))
		if _, err := db.ExecContext(ctx, alter); err != nil {
			// Ignore MySQL Error 1060 (Duplicate column name) caused by concurrent schema evolution.
			var myErr *mysql.MySQLError
			if errors.As(err, &myErr) && myErr.Number == 1060 {
				continue
			}
			return fmt.Errorf("evolve mysql column %s.%s: %w", table, col, err)
		}
	}
	return nil
}
