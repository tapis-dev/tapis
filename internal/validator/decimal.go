package validator

import (
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/tapis-dev/tapis/internal/textnorm"
)

// toRat parses a numeric value into an exact arbitrary-precision decimal *big.Rat,
// eliminating IEEE-754 binary floating-point accumulation drift on large currencies
// (e.g. 15-digit IDR/VND/KRW totals) and high-precision unit prices.
func toRat(v any) (*big.Rat, bool) {
	switch n := v.(type) {
	case nil:
		return nil, false
	case int:
		return big.NewRat(int64(n), 1), true
	case int64:
		return big.NewRat(n, 1), true
	case int32:
		return big.NewRat(int64(n), 1), true
	case uint:
		r := new(big.Rat)
		r.SetString(strconv.FormatUint(uint64(n), 10))
		return r, true
	case uint64:
		r := new(big.Rat)
		r.SetString(strconv.FormatUint(n, 10))
		return r, true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, false
		}
		r, ok := new(big.Rat).SetString(strconv.FormatFloat(n, 'f', -1, 64))
		return r, ok
	case float32:
		f64 := float64(n)
		if math.IsNaN(f64) || math.IsInf(f64, 0) {
			return nil, false
		}
		r, ok := new(big.Rat).SetString(strconv.FormatFloat(f64, 'f', -1, 32))
		return r, ok
	case json.Number:
		return parseDecimalRat(n.String())
	case string:
		return parseDecimalRat(n)
	default:
		return nil, false
	}
}

func parseDecimalRat(raw string) (*big.Rat, bool) {
	s, ok := textnorm.CleanDecimalString(raw, false)
	if !ok || strings.TrimSpace(s) == "" {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, false
	}
	return r, true
}

func ratAbsDiff(a, b *big.Rat) *big.Rat {
	diff := new(big.Rat).Sub(a, b)
	return diff.Abs(diff)
}

func ratToFloat(r *big.Rat) float64 {
	if r == nil {
		return 0
	}
	f, _ := r.Float64()
	return f
}
