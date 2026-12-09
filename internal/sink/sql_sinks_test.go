package sink

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/tapis-dev/tapis/internal/pipeline"
)

func TestMySQLAndMSSQLConfigValidationAndSecretGuards(t *testing.T) {
	// 1. URI + native DSN parsing for MySQL / MariaDB
	cfg1, err := parseMySQLDSN("mysql://tapis:secret@127.0.0.1:3306/tapis_db?tls=false")
	if err != nil {
		t.Fatalf("parseMySQLDSN uri: %v", err)
	}
	if cfg1.User != "tapis" || cfg1.Passwd != "secret" || cfg1.Addr != "127.0.0.1:3306" || cfg1.DBName != "tapis_db" {
		t.Fatalf("unexpected parsed mysql uri config: %+v", cfg1)
	}
	cfg2, err := parseMySQLDSN("tapis:secret@tcp(127.0.0.1:3306)/tapis_db")
	if err != nil || cfg2.DBName != "tapis_db" {
		t.Fatalf("parseMySQLDSN native failed: %+v err=%v", cfg2, err)
	}

	// 2. Reject core secret env vars via pathguard
	t.Setenv("TAPIS_MYSQL_DSN", "mysql://u:p@127.0.0.1:3306/db")
	t.Setenv("TAPIS_MSSQL_DSN", "sqlserver://sa:StrongPass1!@127.0.0.1:1433?database=master")

	if _, err := NewMySQLFromConfig("p", pipeline.SinkConfig{Type: "mysql", DSNEnv: "OPENAI_API_KEY", Table: "inv"}); err == nil {
		t.Fatal("expected OPENAI_API_KEY dsn_env to be blocked for mysql")
	}
	if _, err := NewMSSQLFromConfig("p", pipeline.SinkConfig{Type: "mssql", DSNEnv: "TAPIS_AUTH_TOKEN", Table: "inv"}); err == nil {
		t.Fatal("expected TAPIS_AUTH_TOKEN dsn_env to be blocked for mssql")
	}

	// 3. Reject invalid identifiers & built-in column collisions
	if _, err := NewMySQLFromConfig("p", pipeline.SinkConfig{
		Type:      "mysql",
		DSNEnv:    "TAPIS_MYSQL_DSN",
		Table:     "invoices",
		ColumnMap: map[string]string{"idempotency_key": "invoice_no"},
	}); err == nil {
		t.Fatal("expected built-in column collision error for mysql")
	}
	if _, err := NewMSSQLFromConfig("p", pipeline.SinkConfig{
		Type:         "mssql",
		DSNEnv:       "TAPIS_MSSQL_DSN",
		Table:        "invoices",
		ChildTable:   "invoice_lines",
		ChildColumns: map[string]string{"line_index": "idx"},
	}); err == nil {
		t.Fatal("expected built-in child column collision error for mssql")
	}

	// 4. LocalOnly blocks non-loopback targets via netguard.SafeDialContext
	ms, err := NewMySQLFromConfig("p", pipeline.SinkConfig{Type: "mysql", DSN: "mysql://u:p@169.254.169.254:3306/db", Table: "inv"})
	if err != nil {
		t.Fatalf("NewMySQLFromConfig: %v", err)
	}
	ms.LocalOnly = true
	if _, err := ms.Deliver(context.Background(), "k1", map[string]any{"total": 10}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected IMDS/non-loopback block for mysql LocalOnly, got: %v", err)
	}

	ss, err := NewMSSQLFromConfig("p", pipeline.SinkConfig{Type: "mssql", DSN: "sqlserver://sa:Pass1!@169.254.169.254:1433?database=master", Table: "inv"})
	if err != nil {
		t.Fatalf("NewMSSQLFromConfig: %v", err)
	}
	ss.LocalOnly = true
	if _, err := ss.Deliver(context.Background(), "k1", map[string]any{"total": 10}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected IMDS/non-loopback block for mssql LocalOnly, got: %v", err)
	}
}

func TestMySQLSinkLiveDocker(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TAPIS_TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TAPIS_TEST_MYSQL_DSN not set; skipping live Docker MySQL test")
	}
	ctx := context.Background()

	// Phase 1: Initial delivery with parent + 2 child line items.
	s1, err := NewMySQLFromConfig("ap_invoices", pipeline.SinkConfig{
		Type:            "mysql",
		DSN:             dsn,
		Table:           "tapis_test_invoices",
		ColumnMap:       map[string]string{"vendor_name": "vendor_name", "grand_total": "total"},
		ChildTable:      "tapis_test_invoice_lines",
		ChildArrayField: "line_items",
		ChildForeignKey: "invoice_key",
		ChildColumns:    map[string]string{"item_desc": "description", "item_amount": "amount"},
	})
	if err != nil {
		t.Fatalf("NewMySQLFromConfig: %v", err)
	}
	s1.LocalOnly = true // proves loopback Docker container passes LocalOnly!

	doc1 := map[string]any{
		"vendor_name": "Pacific Precision Sdn Bhd",
		"total":       1080.0,
		"currency":    "MYR",
		"line_items": []any{
			map[string]any{"description": "CNC Housing", "amount": 600.0},
			map[string]any{"description": "Sensor Kit", "amount": 400.0},
		},
	}
	res1, err := s1.Deliver(ctx, "ap:inv-001", doc1)
	if err != nil {
		t.Fatalf("MySQL Deliver 1 failed: %v", err)
	}
	if res1.StatusCode != 200 || !strings.Contains(res1.Detail, "+ 2 rows") {
		t.Fatalf("unexpected MySQL deliver 1 result: %+v", res1)
	}

	// Phase 2: Re-deliver SAME idempotency_key with evolved column ("currency") + updated total + 3 child rows.
	s2, err := NewMySQLFromConfig("ap_invoices", pipeline.SinkConfig{
		Type:            "mysql",
		DSN:             dsn,
		Table:           "tapis_test_invoices",
		ColumnMap:       map[string]string{"vendor_name": "vendor_name", "grand_total": "total", "currency_code": "currency"},
		ChildTable:      "tapis_test_invoice_lines",
		ChildArrayField: "line_items",
		ChildForeignKey: "invoice_key",
		ChildColumns:    map[string]string{"item_desc": "description", "item_amount": "amount"},
	})
	if err != nil {
		t.Fatalf("NewMySQLFromConfig v2: %v", err)
	}
	s2.LocalOnly = true
	doc1Updated := map[string]any{
		"vendor_name": "Pacific Precision Sdn Bhd",
		"total":       1188.0,
		"currency":    "MYR",
		"line_items": []any{
			map[string]any{"description": "CNC Housing", "amount": 600.0},
			map[string]any{"description": "Sensor Kit", "amount": 400.0},
			map[string]any{"description": "Calibration Fee", "amount": 100.0},
		},
	}
	res2, err := s2.Deliver(ctx, "ap:inv-001", doc1Updated)
	if err != nil {
		t.Fatalf("MySQL Deliver 2 (idempotent upsert + schema evolution) failed: %v", err)
	}
	if !strings.Contains(res2.Detail, "+ 3 rows") {
		t.Fatalf("unexpected MySQL deliver 2 result: %+v", res2)
	}

	// Phase 3: Verify exact DB state via direct SQL query.
	parsedCfg, err := parseMySQLDSN(dsn)
	if err != nil {
		t.Fatalf("parseMySQLDSN: %v", err)
	}
	conn, err := mysql.NewConnector(parsedCfg)
	if err != nil {
		t.Fatalf("mysql.NewConnector: %v", err)
	}
	db := sql.OpenDB(conn)
	defer db.Close()

	var parentCount, childCount int
	var grandTotal, currency string
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM tapis_test_invoices`).Scan(&parentCount); err != nil {
		t.Fatalf("count mysql parents: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT grand_total, currency_code FROM tapis_test_invoices WHERE idempotency_key = ?`, "ap:inv-001").Scan(&grandTotal, &currency); err != nil {
		t.Fatalf("select mysql parent: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM tapis_test_invoice_lines WHERE invoice_key = ?`, "ap:inv-001").Scan(&childCount); err != nil {
		t.Fatalf("count mysql children: %v", err)
	}
	if parentCount != 1 || grandTotal != "1188" || currency != "MYR" || childCount != 3 {
		t.Fatalf("unexpected MySQL state: parents=%d total=%q currency=%q children=%d", parentCount, grandTotal, currency, childCount)
	}
}

func TestMSSQLSinkLiveDocker(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TAPIS_TEST_MSSQL_DSN"))
	if dsn == "" {
		t.Skip("TAPIS_TEST_MSSQL_DSN not set; skipping live Docker MSSQL test")
	}
	ctx := context.Background()

	// Phase 1: Initial delivery with parent + 2 child line items.
	s1, err := NewMSSQLFromConfig("ap_invoices", pipeline.SinkConfig{
		Type:            "mssql",
		DSN:             dsn,
		Table:           "tapis_test_invoices",
		ColumnMap:       map[string]string{"vendor_name": "vendor_name", "grand_total": "total"},
		ChildTable:      "tapis_test_invoice_lines",
		ChildArrayField: "line_items",
		ChildForeignKey: "invoice_key",
		ChildColumns:    map[string]string{"item_desc": "description", "item_amount": "amount"},
	})
	if err != nil {
		t.Fatalf("NewMSSQLFromConfig: %v", err)
	}
	s1.LocalOnly = true

	doc1 := map[string]any{
		"vendor_name": "Sunway Engineering Sdn Bhd",
		"total":       2500.5,
		"currency":    "MYR",
		"line_items": []any{
			map[string]any{"description": "Switchgear Panel", "amount": 1500.0},
			map[string]any{"description": "Commissioning", "amount": 1000.5},
		},
	}
	res1, err := s1.Deliver(ctx, "ap:ms-001", doc1)
	if err != nil {
		t.Fatalf("MSSQL Deliver 1 failed: %v", err)
	}
	if res1.StatusCode != 200 || !strings.Contains(res1.Detail, "+ 2 rows") {
		t.Fatalf("unexpected MSSQL deliver 1 result: %+v", res1)
	}

	// Phase 2: Re-deliver SAME idempotency_key with evolved column ("currency_code") + updated total + 3 child rows.
	s2, err := NewMSSQLFromConfig("ap_invoices", pipeline.SinkConfig{
		Type:            "mssql",
		DSN:             dsn,
		Table:           "tapis_test_invoices",
		ColumnMap:       map[string]string{"vendor_name": "vendor_name", "grand_total": "total", "currency_code": "currency"},
		ChildTable:      "tapis_test_invoice_lines",
		ChildArrayField: "line_items",
		ChildForeignKey: "invoice_key",
		ChildColumns:    map[string]string{"item_desc": "description", "item_amount": "amount"},
	})
	if err != nil {
		t.Fatalf("NewMSSQLFromConfig v2: %v", err)
	}
	s2.LocalOnly = true
	doc1Updated := map[string]any{
		"vendor_name": "Sunway Engineering Sdn Bhd",
		"total":       3000.0,
		"currency":    "SGD",
		"line_items": []any{
			map[string]any{"description": "Switchgear Panel", "amount": 1500.0},
			map[string]any{"description": "Commissioning", "amount": 1000.0},
			map[string]any{"description": "Site Certification", "amount": 500.0},
		},
	}
	res2, err := s2.Deliver(ctx, "ap:ms-001", doc1Updated)
	if err != nil {
		t.Fatalf("MSSQL Deliver 2 (idempotent MERGE + schema evolution) failed: %v", err)
	}
	if !strings.Contains(res2.Detail, "+ 3 rows") {
		t.Fatalf("unexpected MSSQL deliver 2 result: %+v", res2)
	}

	// Phase 3: Verify exact DB state via direct SQL query.
	connector, err := mssql.NewConnector(dsn)
	if err != nil {
		t.Fatalf("mssql.NewConnector: %v", err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	var parentCount, childCount int
	var grandTotal, currency string
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM [dbo].[tapis_test_invoices]`).Scan(&parentCount); err != nil {
		t.Fatalf("count mssql parents: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT [grand_total], [currency_code] FROM [dbo].[tapis_test_invoices] WHERE [idempotency_key] = @p1`, "ap:ms-001").Scan(&grandTotal, &currency); err != nil {
		t.Fatalf("select mssql parent: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM [dbo].[tapis_test_invoice_lines] WHERE [invoice_key] = @p1`, "ap:ms-001").Scan(&childCount); err != nil {
		t.Fatalf("count mssql children: %v", err)
	}
	if parentCount != 1 || grandTotal != "3000" || currency != "SGD" || childCount != 3 {
		t.Fatalf("unexpected MSSQL state: parents=%d total=%q currency=%q children=%d", parentCount, grandTotal, currency, childCount)
	}
}
