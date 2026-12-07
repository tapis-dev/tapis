package sink

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var fileLockRegistry sync.Map // map[string]*sync.Mutex

// lockSinkPath acquires a process-wide mutex keyed by cleaned absolute path so
// concurrent deliveries using freshly constructed sink instances never race on the same file.
func lockSinkPath(path string) func() {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	v, _ := fileLockRegistry.LoadOrStore(abs, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// sanitizeCSVCell defends spreadsheet/accounting imports (Excel, AutoCount, Xero, Bukku)
// against CSV formula injection while preserving valid negative/positive numbers like -125.50.
func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	first := s[0]
	if first == '=' || first == '@' || first == '\t' || first == '\r' {
		return "'" + s
	}
	if first == '+' || first == '-' {
		if _, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil {
			return "'" + s
		}
	}
	return s
}

// formatCSVValue formats a value for accounting CSV output without scientific notation
// and applies CSV formula-injection neutralization.
func formatCSVValue(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return sanitizeCSVCell(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case int, int64, int32, uint, uint64, bool:
		return fmt.Sprint(t)
	default:
		b, _ := json.Marshal(t)
		return sanitizeCSVCell(string(b))
	}
}

// formatSQLScalar converts an arbitrary JSON value to a SQL TEXT argument or SQL NULL (nil),
// avoiding Go's "<nil>" stringification and float64 scientific notation.
func formatSQLScalar(v any) any {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case int, int64, int32, uint, uint64, bool:
		return fmt.Sprint(t)
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}
