package sink

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/tapis-dev/tapis/internal/textnorm"
)

type refLock struct {
	mu   sync.Mutex
	refs int
}

var (
	fileLocksMu sync.Mutex
	fileLocks   = make(map[string]*refLock)
)

// lockSinkPath acquires a process-wide ref-counted mutex keyed by cleaned absolute path so
// concurrent deliveries using freshly constructed sink instances never race on the same file,
// while idle entries are reclaimed immediately to prevent unbounded memory growth.
func lockSinkPath(path string) func() {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	fileLocksMu.Lock()
	rl, ok := fileLocks[abs]
	if !ok {
		rl = &refLock{}
		fileLocks[abs] = rl
	}
	rl.refs++
	fileLocksMu.Unlock()

	rl.mu.Lock()
	return func() {
		rl.mu.Unlock()
		fileLocksMu.Lock()
		rl.refs--
		if rl.refs == 0 {
			delete(fileLocks, abs)
		}
		fileLocksMu.Unlock()
	}
}

// sanitizeCSVCell defends spreadsheet/accounting imports (Excel, AutoCount, Xero, Bukku)
// against CSV formula injection (including leading whitespace/newlines, fullwidth operators,
// and Unicode minus) while preserving valid negative/positive numbers like -125.50.
func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	if s[0] == '\t' || s[0] == '\r' || s[0] == '\n' || s[0] == '\v' {
		return "'" + s
	}
	trimmed := strings.TrimLeftFunc(s, unicode.IsSpace)
	if trimmed == "" {
		return s
	}
	first, _ := utf8.DecodeRuneInString(trimmed)
	switch first {
	case '=', '@', '\uFF1D', '\uFF20': // =, @, fullwidth ＝, ＠
		return "'" + s
	case '+', '-', '\u2212', '\uFF0B', '\uFF0D': // +, -, Unicode −, fullwidth ＋, －
		if _, ok := textnorm.CleanNumber(trimmed); !ok {
			return "'" + s
		}
		// Reject formula-looking strings even if trimmed starts with +/- unless pure Go float.
		if _, err := strconv.ParseFloat(strings.TrimSpace(textnorm.FoldUnicodeText(trimmed)), 64); err != nil {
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
		return strings.ReplaceAll(t, "\x00", "")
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
