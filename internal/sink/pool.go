package sink

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgxpool"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/tapis-dev/tapis/internal/netguard"
)

const (
	maxPooledSQLDrivers = 32
	sinkPoolIdleTTL     = 10 * time.Minute
)

type pooledSQLDB struct {
	db       *sql.DB
	lastUsed time.Time
}

type pooledPGPool struct {
	pool     *pgxpool.Pool
	lastUsed time.Time
}

var (
	sqlPoolMu     sync.Mutex
	sqlPools      = map[string]*pooledSQLDB{}
	pgPools       = map[string]*pooledPGPool{}
	schemaReadyMu sync.RWMutex
	schemaReady   = map[string]bool{}
)

func sinkPoolKey(driver string, localOnly bool, dsn string) string {
	sum := sha256.Sum256([]byte(dsn))
	return fmt.Sprintf("%s:%t:%s", driver, localOnly, hex.EncodeToString(sum[:16]))
}

func schemaCacheKey(poolKey, table string, cols []string, childTable, fk string, childCols []string) string {
	return poolKey + "|" + table + "|" + strings.Join(cols, ",") + "|" + childTable + "|" + fk + "|" + strings.Join(childCols, ",")
}

func isSchemaReady(key string) bool {
	schemaReadyMu.RLock()
	ok := schemaReady[key]
	schemaReadyMu.RUnlock()
	return ok
}

func markSchemaReady(key string) {
	schemaReadyMu.Lock()
	if len(schemaReady) > 1024 {
		schemaReady = make(map[string]bool, 64)
	}
	schemaReady[key] = true
	schemaReadyMu.Unlock()
}

func invalidateSchemaReady(key string) {
	schemaReadyMu.Lock()
	delete(schemaReady, key)
	schemaReadyMu.Unlock()
}

// ResetSinkPools closes all cached SQL sink pools and clears DDL caches (useful in tests or shutdown).
func ResetSinkPools() {
	sqlPoolMu.Lock()
	for k, entry := range sqlPools {
		_ = entry.db.Close()
		delete(sqlPools, k)
	}
	for k, entry := range pgPools {
		entry.pool.Close()
		delete(pgPools, k)
	}
	sqlPoolMu.Unlock()

	schemaReadyMu.Lock()
	schemaReady = map[string]bool{}
	schemaReadyMu.Unlock()
}

func evictIdleSQLPoolsLocked(now time.Time) {
	for k, entry := range sqlPools {
		if now.Sub(entry.lastUsed) > sinkPoolIdleTTL {
			_ = entry.db.Close()
			delete(sqlPools, k)
		}
	}
	for k, entry := range pgPools {
		if now.Sub(entry.lastUsed) > sinkPoolIdleTTL {
			entry.pool.Close()
			delete(pgPools, k)
		}
	}
}

func getPooledPostgres(ctx context.Context, dsn string, localOnly bool) (*pgxpool.Pool, string, error) {
	key := sinkPoolKey("postgres", localOnly, dsn)
	now := time.Now()

	sqlPoolMu.Lock()
	evictIdleSQLPoolsLocked(now)
	if entry, ok := pgPools[key]; ok {
		entry.lastUsed = now
		sqlPoolMu.Unlock()
		return entry.pool, key, nil
	}
	sqlPoolMu.Unlock()

	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, "", fmt.Errorf("parse postgres dsn: %w", redactDSNError(err, dsn))
	}
	poolCfg.ConnConfig.DialFunc = netguard.SafeDialContext(10*time.Second, localOnly)
	poolCfg.MaxConns = 4
	poolCfg.MinConns = 0
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.MaxConnLifetime = 15 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, "", fmt.Errorf("connect postgres: %w", redactDSNError(err, dsn))
	}

	sqlPoolMu.Lock()
	if existing, ok := pgPools[key]; ok {
		existing.lastUsed = time.Now()
		sqlPoolMu.Unlock()
		pool.Close()
		return existing.pool, key, nil
	}
	if len(pgPools) >= maxPooledSQLDrivers {
		for oldK, old := range pgPools {
			old.pool.Close()
			delete(pgPools, oldK)
			break
		}
	}
	pgPools[key] = &pooledPGPool{pool: pool, lastUsed: time.Now()}
	sqlPoolMu.Unlock()
	return pool, key, nil
}

func getPooledMySQL(dsn string, localOnly bool) (*sql.DB, string, error) {
	key := sinkPoolKey("mysql", localOnly, dsn)
	now := time.Now()

	sqlPoolMu.Lock()
	evictIdleSQLPoolsLocked(now)
	if entry, ok := sqlPools[key]; ok {
		entry.lastUsed = now
		sqlPoolMu.Unlock()
		return entry.db, key, nil
	}
	sqlPoolMu.Unlock()

	ensureMySQLDialersRegistered()
	connCfg, err := parseMySQLDSN(dsn)
	if err != nil {
		return nil, "", fmt.Errorf("parse mysql dsn: %w", redactDSNError(err, dsn))
	}
	connCfg.AllowAllFiles = false
	connCfg.MultiStatements = false
	if localOnly {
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
		return nil, "", fmt.Errorf("create mysql connector: %w", redactDSNError(err, dsn))
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(15 * time.Minute)

	sqlPoolMu.Lock()
	if existing, ok := sqlPools[key]; ok {
		existing.lastUsed = time.Now()
		sqlPoolMu.Unlock()
		_ = db.Close()
		return existing.db, key, nil
	}
	if len(sqlPools) >= maxPooledSQLDrivers {
		for oldK, old := range sqlPools {
			_ = old.db.Close()
			delete(sqlPools, oldK)
			break
		}
	}
	sqlPools[key] = &pooledSQLDB{db: db, lastUsed: time.Now()}
	sqlPoolMu.Unlock()
	return db, key, nil
}

func getPooledMSSQL(dsn string, localOnly bool) (*sql.DB, string, error) {
	key := sinkPoolKey("mssql", localOnly, dsn)
	now := time.Now()

	sqlPoolMu.Lock()
	evictIdleSQLPoolsLocked(now)
	if entry, ok := sqlPools[key]; ok {
		entry.lastUsed = now
		sqlPoolMu.Unlock()
		return entry.db, key, nil
	}
	sqlPoolMu.Unlock()

	connector, err := mssql.NewConnector(dsn)
	if err != nil {
		return nil, "", fmt.Errorf("parse mssql dsn: %w", redactDSNError(err, dsn))
	}
	connector.Dialer = mssqlSafeDialer{
		dial: netguard.SafeDialContext(10*time.Second, localOnly),
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(15 * time.Minute)

	sqlPoolMu.Lock()
	if existing, ok := sqlPools[key]; ok {
		existing.lastUsed = time.Now()
		sqlPoolMu.Unlock()
		_ = db.Close()
		return existing.db, key, nil
	}
	if len(sqlPools) >= maxPooledSQLDrivers {
		for oldK, old := range sqlPools {
			_ = old.db.Close()
			delete(sqlPools, oldK)
			break
		}
	}
	sqlPools[key] = &pooledSQLDB{db: db, lastUsed: time.Now()}
	sqlPoolMu.Unlock()
	return db, key, nil
}
