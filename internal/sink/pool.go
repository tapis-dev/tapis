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
	inUse    int
	retired  bool
}

type pooledPGPool struct {
	pool     *pgxpool.Pool
	lastUsed time.Time
	inUse    int
	retired  bool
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
	var closeDBs []*sql.DB
	var closePGs []*pgxpool.Pool

	sqlPoolMu.Lock()
	for k, entry := range sqlPools {
		entry.retired = true
		delete(sqlPools, k)
		if entry.inUse == 0 {
			closeDBs = append(closeDBs, entry.db)
		}
	}
	for k, entry := range pgPools {
		entry.retired = true
		delete(pgPools, k)
		if entry.inUse == 0 {
			closePGs = append(closePGs, entry.pool)
		}
	}
	sqlPoolMu.Unlock()

	for _, db := range closeDBs {
		_ = db.Close()
	}
	for _, p := range closePGs {
		p.Close()
	}

	schemaReadyMu.Lock()
	schemaReady = map[string]bool{}
	schemaReadyMu.Unlock()
}

func evictIdleSQLPoolsLocked(now time.Time) (closeDBs []*sql.DB, closePGs []*pgxpool.Pool) {
	for k, entry := range sqlPools {
		if entry.inUse == 0 && now.Sub(entry.lastUsed) > sinkPoolIdleTTL {
			entry.retired = true
			delete(sqlPools, k)
			closeDBs = append(closeDBs, entry.db)
		}
	}
	for k, entry := range pgPools {
		if entry.inUse == 0 && now.Sub(entry.lastUsed) > sinkPoolIdleTTL {
			entry.retired = true
			delete(pgPools, k)
			closePGs = append(closePGs, entry.pool)
		}
	}
	return closeDBs, closePGs
}

func closeDetachedPools(dbs []*sql.DB, pgs []*pgxpool.Pool) {
	for _, db := range dbs {
		_ = db.Close()
	}
	for _, p := range pgs {
		p.Close()
	}
}

func evictOldestIdlePGPoolLocked() *pgxpool.Pool {
	var oldestKey string
	var oldest *pooledPGPool
	for k, e := range pgPools {
		if e.inUse > 0 {
			continue
		}
		if oldest == nil || e.lastUsed.Before(oldest.lastUsed) {
			oldestKey = k
			oldest = e
		}
	}
	if oldest != nil {
		oldest.retired = true
		delete(pgPools, oldestKey)
		return oldest.pool
	}
	return nil
}

func evictOldestIdleSQLPoolLocked() *sql.DB {
	var oldestKey string
	var oldest *pooledSQLDB
	for k, e := range sqlPools {
		if e.inUse > 0 {
			continue
		}
		if oldest == nil || e.lastUsed.Before(oldest.lastUsed) {
			oldestKey = k
			oldest = e
		}
	}
	if oldest != nil {
		oldest.retired = true
		delete(sqlPools, oldestKey)
		return oldest.db
	}
	return nil
}

func releasePGPool(entry *pooledPGPool) {
	var toClose *pgxpool.Pool
	sqlPoolMu.Lock()
	entry.inUse--
	entry.lastUsed = time.Now()
	if entry.inUse <= 0 && entry.retired {
		toClose = entry.pool
	}
	sqlPoolMu.Unlock()
	if toClose != nil {
		toClose.Close()
	}
}

func releaseSQLPool(entry *pooledSQLDB) {
	var toClose *sql.DB
	sqlPoolMu.Lock()
	entry.inUse--
	entry.lastUsed = time.Now()
	if entry.inUse <= 0 && entry.retired {
		toClose = entry.db
	}
	sqlPoolMu.Unlock()
	if toClose != nil {
		_ = toClose.Close()
	}
}

func getPooledPostgres(ctx context.Context, dsn string, localOnly bool) (*pgxpool.Pool, string, func(), error) {
	key := sinkPoolKey("postgres", localOnly, dsn)
	now := time.Now()

	sqlPoolMu.Lock()
	evictDBs, evictPGs := evictIdleSQLPoolsLocked(now)
	if entry, ok := pgPools[key]; ok {
		entry.lastUsed = now
		entry.inUse++
		sqlPoolMu.Unlock()
		closeDetachedPools(evictDBs, evictPGs)
		return entry.pool, key, func() { releasePGPool(entry) }, nil
	}
	sqlPoolMu.Unlock()
	closeDetachedPools(evictDBs, evictPGs)

	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, "", nil, fmt.Errorf("parse postgres dsn: %w", redactDSNError(err, dsn))
	}
	poolCfg.ConnConfig.DialFunc = netguard.SafeDialContext(10*time.Second, localOnly)
	poolCfg.MaxConns = 4
	poolCfg.MinConns = 0
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.MaxConnLifetime = 15 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, "", nil, fmt.Errorf("connect postgres: %w", redactDSNError(err, dsn))
	}

	var toClose *pgxpool.Pool
	sqlPoolMu.Lock()
	if existing, ok := pgPools[key]; ok {
		existing.lastUsed = time.Now()
		existing.inUse++
		sqlPoolMu.Unlock()
		pool.Close()
		return existing.pool, key, func() { releasePGPool(existing) }, nil
	}
	if len(pgPools) >= maxPooledSQLDrivers {
		toClose = evictOldestIdlePGPoolLocked()
	}
	entry := &pooledPGPool{pool: pool, lastUsed: time.Now(), inUse: 1}
	pgPools[key] = entry
	sqlPoolMu.Unlock()
	if toClose != nil {
		toClose.Close()
	}
	return pool, key, func() { releasePGPool(entry) }, nil
}

func getPooledMySQL(dsn string, localOnly bool) (*sql.DB, string, func(), error) {
	key := sinkPoolKey("mysql", localOnly, dsn)
	now := time.Now()

	sqlPoolMu.Lock()
	evictDBs, evictPGs := evictIdleSQLPoolsLocked(now)
	if entry, ok := sqlPools[key]; ok {
		entry.lastUsed = now
		entry.inUse++
		sqlPoolMu.Unlock()
		closeDetachedPools(evictDBs, evictPGs)
		return entry.db, key, func() { releaseSQLPool(entry) }, nil
	}
	sqlPoolMu.Unlock()
	closeDetachedPools(evictDBs, evictPGs)

	ensureMySQLDialersRegistered()
	connCfg, err := parseMySQLDSN(dsn)
	if err != nil {
		return nil, "", nil, fmt.Errorf("parse mysql dsn: %w", redactDSNError(err, dsn))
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
		return nil, "", nil, fmt.Errorf("create mysql connector: %w", redactDSNError(err, dsn))
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(15 * time.Minute)

	var toClose *sql.DB
	sqlPoolMu.Lock()
	if existing, ok := sqlPools[key]; ok {
		existing.lastUsed = time.Now()
		existing.inUse++
		sqlPoolMu.Unlock()
		_ = db.Close()
		return existing.db, key, func() { releaseSQLPool(existing) }, nil
	}
	if len(sqlPools) >= maxPooledSQLDrivers {
		toClose = evictOldestIdleSQLPoolLocked()
	}
	entry := &pooledSQLDB{db: db, lastUsed: time.Now(), inUse: 1}
	sqlPools[key] = entry
	sqlPoolMu.Unlock()
	if toClose != nil {
		_ = toClose.Close()
	}
	return db, key, func() { releaseSQLPool(entry) }, nil
}

func getPooledMSSQL(dsn string, localOnly bool) (*sql.DB, string, func(), error) {
	key := sinkPoolKey("mssql", localOnly, dsn)
	now := time.Now()

	sqlPoolMu.Lock()
	evictDBs, evictPGs := evictIdleSQLPoolsLocked(now)
	if entry, ok := sqlPools[key]; ok {
		entry.lastUsed = now
		entry.inUse++
		sqlPoolMu.Unlock()
		closeDetachedPools(evictDBs, evictPGs)
		return entry.db, key, func() { releaseSQLPool(entry) }, nil
	}
	sqlPoolMu.Unlock()
	closeDetachedPools(evictDBs, evictPGs)

	connector, err := mssql.NewConnector(dsn)
	if err != nil {
		return nil, "", nil, fmt.Errorf("parse mssql dsn: %w", redactDSNError(err, dsn))
	}
	connector.Dialer = mssqlSafeDialer{
		dial: netguard.SafeDialContext(10*time.Second, localOnly),
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(15 * time.Minute)

	var toClose *sql.DB
	sqlPoolMu.Lock()
	if existing, ok := sqlPools[key]; ok {
		existing.lastUsed = time.Now()
		existing.inUse++
		sqlPoolMu.Unlock()
		_ = db.Close()
		return existing.db, key, func() { releaseSQLPool(existing) }, nil
	}
	if len(sqlPools) >= maxPooledSQLDrivers {
		toClose = evictOldestIdleSQLPoolLocked()
	}
	entry := &pooledSQLDB{db: db, lastUsed: time.Now(), inUse: 1}
	sqlPools[key] = entry
	sqlPoolMu.Unlock()
	if toClose != nil {
		_ = toClose.Close()
	}
	return db, key, func() { releaseSQLPool(entry) }, nil
}
