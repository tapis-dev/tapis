package expr

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"github.com/tapis-dev/tapis/internal/textnorm"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	defaultCostLimit       = 50000
	maxCELExprBytes        = 4096
	maxProgramCacheEntries = 1024
)

var (
	envOnce           sync.Once
	sharedEnv         *cel.Env
	sharedEnvErr      error
	programCache      sync.Map // map[string]cel.Program
	programCacheCount atomic.Int64
)

func getEnv() (*cel.Env, error) {
	envOnce.Do(func() {
		mapDynType := cel.MapType(cel.StringType, cel.DynType)
		sharedEnv, sharedEnvErr = cel.NewEnv(
			cel.Variable("doc", mapDynType),
			cel.Function("num",
				cel.Overload("num_dyn",
					[]*cel.Type{cel.DynType}, cel.DoubleType,
					cel.UnaryBinding(func(v ref.Val) ref.Val {
						return types.Double(anyToFloat(v.Value()))
					}),
				),
			),
			cel.Function("str",
				cel.Overload("str_dyn",
					[]*cel.Type{cel.DynType}, cel.StringType,
					cel.UnaryBinding(func(v ref.Val) ref.Val {
						return types.String(anyToString(v.Value()))
					}),
				),
			),
			cel.Function("abs",
				cel.Overload("abs_dyn",
					[]*cel.Type{cel.DynType}, cel.DoubleType,
					cel.UnaryBinding(func(v ref.Val) ref.Val {
						return types.Double(math.Abs(anyToFloat(v.Value())))
					}),
				),
			),
			cel.Function("round2",
				cel.Overload("round2_dyn",
					[]*cel.Type{cel.DynType}, cel.DoubleType,
					cel.UnaryBinding(func(v ref.Val) ref.Val {
						return types.Double(math.Round(anyToFloat(v.Value())*100) / 100)
					}),
				),
			),
			cel.Function("get_list",
				cel.Overload("get_list_map_str",
					[]*cel.Type{mapDynType, cel.StringType}, cel.ListType(cel.DynType),
					cel.BinaryBinding(func(mVal, kVal ref.Val) ref.Val {
						m, ok := extractStringMap(mVal.Value())
						if !ok {
							return types.DefaultTypeAdapter.NativeToValue([]any{})
						}
						raw, exists := m[anyToString(kVal.Value())]
						if !exists || isNullValue(raw) {
							return types.DefaultTypeAdapter.NativeToValue([]any{})
						}
						switch raw.(type) {
						case []any, []map[string]any, []string, []ref.Val:
							return types.DefaultTypeAdapter.NativeToValue(raw)
						default:
							return types.DefaultTypeAdapter.NativeToValue([]any{})
						}
					}),
				),
			),
			cel.Function("has_field",
				cel.Overload("has_field_map_str",
					[]*cel.Type{mapDynType, cel.StringType}, cel.BoolType,
					cel.BinaryBinding(func(mVal, kVal ref.Val) ref.Val {
						m, ok := extractStringMap(mVal.Value())
						if !ok {
							return types.Bool(false)
						}
						key := anyToString(kVal.Value())
						raw, exists := m[key]
						if !exists || raw == nil {
							return types.Bool(false)
						}
						if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
							return types.Bool(false)
						}
						return types.Bool(true)
					}),
				),
			),
			cel.Function("get_num",
				cel.Overload("get_num_map_str",
					[]*cel.Type{mapDynType, cel.StringType}, cel.DoubleType,
					cel.BinaryBinding(func(mVal, kVal ref.Val) ref.Val {
						m, ok := extractStringMap(mVal.Value())
						if !ok {
							return types.Double(0)
						}
						return types.Double(anyToFloat(m[anyToString(kVal.Value())]))
					}),
				),
			),
			cel.Function("get_str",
				cel.Overload("get_str_map_str",
					[]*cel.Type{mapDynType, cel.StringType}, cel.StringType,
					cel.BinaryBinding(func(mVal, kVal ref.Val) ref.Val {
						m, ok := extractStringMap(mVal.Value())
						if !ok {
							return types.String("")
						}
						return types.String(anyToString(m[anyToString(kVal.Value())]))
					}),
				),
			),
			cel.Function("get_bool",
				cel.Overload("get_bool_map_str",
					[]*cel.Type{mapDynType, cel.StringType}, cel.BoolType,
					cel.BinaryBinding(func(mVal, kVal ref.Val) ref.Val {
						m, ok := extractStringMap(mVal.Value())
						if !ok {
							return types.Bool(false)
						}
						return types.Bool(anyToBool(m[anyToString(kVal.Value())]))
					}),
				),
			),
			cel.Function("sum_by",
				cel.Overload("sum_by_dyn_str",
					[]*cel.Type{cel.DynType, cel.StringType}, cel.DoubleType,
					cel.BinaryBinding(func(listVal, fieldVal ref.Val) ref.Val {
						items := extractMapSlice(listVal.Value())
						field := anyToString(fieldVal.Value())
						total := 0.0
						for _, item := range items {
							total += anyToFloat(item[field])
						}
						return types.Double(total)
					}),
				),
			),
			cel.Function("sum_product",
				cel.Overload("sum_product_dyn_str_str",
					[]*cel.Type{cel.DynType, cel.StringType, cel.StringType}, cel.DoubleType,
					cel.FunctionBinding(func(args ...ref.Val) ref.Val {
						if len(args) != 3 {
							return types.NewErr("sum_product expects 3 arguments")
						}
						items := extractMapSlice(args[0].Value())
						fA := anyToString(args[1].Value())
						fB := anyToString(args[2].Value())
						total := 0.0
						for _, item := range items {
							total += anyToFloat(item[fA]) * anyToFloat(item[fB])
						}
						return types.Double(total)
					}),
				),
			),
			cel.Function("iban_valid",
				cel.Overload("iban_valid_str",
					[]*cel.Type{cel.StringType}, cel.BoolType,
					cel.UnaryBinding(func(v ref.Val) ref.Val {
						return types.Bool(ValidateIBAN(anyToString(v.Value())))
					}),
				),
			),
			cel.Function("luhn_valid",
				cel.Overload("luhn_valid_str",
					[]*cel.Type{cel.StringType}, cel.BoolType,
					cel.UnaryBinding(func(v ref.Val) ref.Val {
						return types.Bool(ValidateLuhn(anyToString(v.Value())))
					}),
				),
			),
			cel.Function("qr_contains",
				cel.Overload("qr_contains_map_str",
					[]*cel.Type{mapDynType, cel.StringType}, cel.BoolType,
					cel.BinaryBinding(func(mVal, subVal ref.Val) ref.Val {
						m, ok := extractStringMap(mVal.Value())
						if !ok {
							return types.Bool(false)
						}
						needle := strings.ToLower(strings.TrimSpace(anyToString(subVal.Value())))
						if needle == "" {
							return types.Bool(false)
						}
						rawCodes := m["_qr_codes"]
						for _, code := range extractStringSlice(rawCodes) {
							if strings.Contains(strings.ToLower(code), needle) {
								return types.Bool(true)
							}
						}
						return types.Bool(false)
					}),
				),
			),
			cel.Function("digit_at",
				cel.Overload("digit_at_str_int",
					[]*cel.Type{cel.StringType, cel.IntType}, cel.IntType,
					cel.BinaryBinding(func(sVal, idxVal ref.Val) ref.Val {
						digits := textnorm.DigitsOnly(anyToString(sVal.Value()))
						idx, ok := idxVal.Value().(int64)
						if !ok || idx < 0 || int(idx) >= len(digits) {
							return types.Int(-1)
						}
						return types.Int(digits[idx] - '0')
					}),
				),
			),
			cel.Function("digits_only",
				cel.Overload("digits_only_str",
					[]*cel.Type{cel.StringType}, cel.StringType,
					cel.UnaryBinding(func(sVal ref.Val) ref.Val {
						return types.String(textnorm.DigitsOnly(anyToString(sVal.Value())))
					}),
				),
			),
			cel.Function("weighted_sum",
				cel.Overload("weighted_sum_str_list_int",
					[]*cel.Type{cel.StringType, cel.ListType(cel.IntType)}, cel.IntType,
					cel.BinaryBinding(func(sVal, wVal ref.Val) ref.Val {
						digits := textnorm.DigitsOnly(anyToString(sVal.Value()))
						weights, ok := extractInt64Slice(wVal)
						if !ok || len(weights) == 0 || len(digits) < len(weights) {
							return types.Int(-1)
						}
						var sum int64
						for i, w := range weights {
							sum += int64(digits[i]-'0') * w
						}
						return types.Int(sum)
					}),
				),
			),
			cel.Function("distinct_chars",
				cel.Overload("distinct_chars_str",
					[]*cel.Type{cel.StringType}, cel.IntType,
					cel.UnaryBinding(func(sVal ref.Val) ref.Val {
						s := textnorm.FoldUnicodeText(anyToString(sVal.Value()))
						seen := make(map[rune]struct{}, len(s))
						for _, r := range s {
							seen[r] = struct{}{}
						}
						return types.Int(len(seen))
					}),
				),
			),
			cel.Function("char_at",
				cel.Overload("char_at_str_int",
					[]*cel.Type{cel.StringType, cel.IntType}, cel.StringType,
					cel.BinaryBinding(func(sVal, idxVal ref.Val) ref.Val {
						runes := []rune(textnorm.FoldUnicodeText(anyToString(sVal.Value())))
						idx, ok := idxVal.Value().(int64)
						if !ok || idx < 0 || int(idx) >= len(runes) {
							return types.String("")
						}
						return types.String(string(runes[idx]))
					}),
				),
			),
			cel.Function("weighted_sum_alphabet",
				cel.Overload("weighted_sum_alphabet_str_str_list_int",
					[]*cel.Type{cel.StringType, cel.StringType, cel.ListType(cel.IntType)}, cel.IntType,
					cel.FunctionBinding(func(args ...ref.Val) ref.Val {
						if len(args) != 3 {
							return types.Int(-1)
						}
						sRunes := []rune(strings.ToUpper(textnorm.FoldUnicodeText(anyToString(args[0].Value()))))
						alphaRunes := []rune(strings.ToUpper(textnorm.FoldUnicodeText(anyToString(args[1].Value()))))
						weights, ok := extractInt64Slice(args[2])
						if !ok || len(weights) == 0 || len(alphaRunes) == 0 || len(sRunes) < len(weights) {
							return types.Int(-1)
						}
						pos := make(map[rune]int64, len(alphaRunes))
						for i, r := range alphaRunes {
							pos[r] = int64(i)
						}
						var sum int64
						for i, w := range weights {
							v, exists := pos[sRunes[i]]
							if !exists {
								return types.Int(-1)
							}
							sum += v * w
						}
						return types.Int(sum)
					}),
				),
			),
			cel.Function("luhn_mod_n",
				cel.Overload("luhn_mod_n_str_str",
					[]*cel.Type{cel.StringType, cel.StringType}, cel.BoolType,
					cel.BinaryBinding(func(sVal, alphaVal ref.Val) ref.Val {
						return types.Bool(ValidateLuhnModN(anyToString(sVal.Value()), anyToString(alphaVal.Value())))
					}),
				),
			),
		)
	})
	return sharedEnv, sharedEnvErr
}

// Compile validates a CEL expression statically and returns a cost-bounded executable program.
func Compile(source string) (cel.Program, error) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return nil, fmt.Errorf("expression cannot be empty")
	}
	if len(trimmed) > maxCELExprBytes {
		return nil, fmt.Errorf("expression exceeds %d byte limit", maxCELExprBytes)
	}
	if cached, ok := programCache.Load(trimmed); ok {
		return cached.(cel.Program), nil
	}
	env, err := getEnv()
	if err != nil {
		return nil, fmt.Errorf("init cel environment: %w", err)
	}
	ast, issues := env.Compile(trimmed)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("compile cel expression: %w", issues.Err())
	}
	if ast.OutputType() != cel.BoolType && ast.OutputType() != cel.DynType {
		return nil, fmt.Errorf("cel expression must evaluate to bool, got %s", ast.OutputType())
	}
	prg, err := env.Program(ast, cel.CostLimit(defaultCostLimit))
	if err != nil {
		return nil, fmt.Errorf("build cel program: %w", err)
	}
	if programCacheCount.Load() < maxProgramCacheEntries {
		if _, loaded := programCache.LoadOrStore(trimmed, prg); !loaded {
			programCacheCount.Add(1)
		}
	}
	return prg, nil
}

// EvalBool evaluates a sandboxed CEL boolean expression against an extracted document payload.
func EvalBool(source string, data map[string]any) (bool, error) {
	prg, err := Compile(source)
	if err != nil {
		return false, err
	}
	safeDoc := data
	if safeDoc == nil {
		safeDoc = map[string]any{}
	}
	out, _, err := prg.Eval(map[string]any{"doc": safeDoc})
	if err != nil {
		return false, fmt.Errorf("evaluate cel expression: %w", err)
	}
	b, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("cel expression returned non-bool value %T", out.Value())
	}
	return b, nil
}

// ValidateIBAN checks ISO 13616 IBAN structure and Mod-97-10 check digits.
func ValidateIBAN(raw string) bool {
	cleaned := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(textnorm.FoldUnicodeText(raw))))
	if len(cleaned) < 15 || len(cleaned) > 34 {
		return false
	}
	// First two characters must be ASCII letters, next two must be digits.
	if cleaned[0] < 'A' || cleaned[0] > 'Z' || cleaned[1] < 'A' || cleaned[1] > 'Z' {
		return false
	}
	if cleaned[2] < '0' || cleaned[2] > '9' || cleaned[3] < '0' || cleaned[3] > '9' {
		return false
	}
	rearranged := cleaned[4:] + cleaned[:4]
	rem := 0
	for i := 0; i < len(rearranged); i++ {
		ch := rearranged[i]
		switch {
		case ch >= '0' && ch <= '9':
			rem = (rem*10 + int(ch-'0')) % 97
		case ch >= 'A' && ch <= 'Z':
			val := int(ch-'A') + 10
			rem = (rem*100 + val) % 97
		default:
			return false
		}
	}
	return rem == 1
}

// ValidateLuhn verifies ISO/IEC 7812 Luhn check digits on numeric strings
// and rejects trivial all-identical-digit placeholders (e.g. "0000000000").
func ValidateLuhn(raw string) bool {
	cleaned := strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(textnorm.FoldUnicodeText(raw)))
	if len(cleaned) < 2 {
		return false
	}
	allSame := true
	first := cleaned[0]
	sum := 0
	double := false
	for i := len(cleaned) - 1; i >= 0; i-- {
		ch := cleaned[i]
		if ch < '0' || ch > '9' {
			return false
		}
		if ch != first {
			allSame = false
		}
		d := int(ch - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return !allSame && sum%10 == 0
}

// ValidateLuhnModN verifies ISO/IEC 7064 Luhn Mod N check characters over any alphabet
// (e.g. Base-36 "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ" for India 15-char GSTIN).
func ValidateLuhnModN(raw, alphabet string) bool {
	sRunes := []rune(strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(textnorm.FoldUnicodeText(raw)))))
	alphaRunes := []rune(strings.ToUpper(textnorm.FoldUnicodeText(alphabet)))
	n := len(alphaRunes)
	if len(sRunes) < 2 || n < 2 {
		return false
	}
	pos := make(map[rune]int, n)
	for i, r := range alphaRunes {
		pos[r] = i
	}
	allSame := true
	first := sRunes[0]
	sum := 0
	factor := 1
	for i := len(sRunes) - 1; i >= 0; i-- {
		r := sRunes[i]
		if r != first {
			allSame = false
		}
		codePoint, ok := pos[r]
		if !ok {
			return false
		}
		addend := factor * codePoint
		if factor == 2 {
			factor = 1
		} else {
			factor = 2
		}
		addend = (addend / n) + (addend % n)
		sum += addend
	}
	return !allSame && sum%n == 0
}

func isNullValue(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case structpb.NullValue, types.Null:
		return true
	case ref.Val:
		return x == types.NullValue || isNullValue(x.Value())
	default:
		return false
	}
}

func anyToFloat(v any) float64 {
	if isNullValue(v) {
		return 0
	}
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0
		}
		return x
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0
		}
		return f
	case int:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	case json.Number:
		f, err := x.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0
		}
		return f
	case string:
		if f, ok := textnorm.CleanNumber(x); ok {
			return f
		}
		return 0
	case ref.Val:
		return anyToFloat(x.Value())
	default:
		return 0
	}
}

func anyToString(v any) string {
	if isNullValue(v) {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case ref.Val:
		return anyToString(x.Value())
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func anyToBool(v any) bool {
	if isNullValue(v) {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "true" || s == "1" || s == "yes"
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return !math.IsNaN(x) && x != 0
	case ref.Val:
		return anyToBool(x.Value())
	default:
		return false
	}
}

func extractStringMap(v any) (map[string]any, bool) {
	if isNullValue(v) {
		return nil, false
	}
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case map[ref.Val]ref.Val:
		out := make(map[string]any, len(m))
		for k, val := range m {
			if val == types.NullValue || isNullValue(val) {
				out[anyToString(k.Value())] = nil
			} else {
				out[anyToString(k.Value())] = val.Value()
			}
		}
		return out, true
	default:
		return nil, false
	}
}

func extractStringSlice(v any) []string {
	if v == nil {
		return nil
	}
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, elem := range s {
			out = append(out, anyToString(elem))
		}
		return out
	case []ref.Val:
		out := make([]string, 0, len(s))
		for _, elem := range s {
			out = append(out, anyToString(elem.Value()))
		}
		return out
	default:
		return nil
	}
}

func extractMapSlice(v any) []map[string]any {
	if v == nil {
		return nil
	}
	switch s := v.(type) {
	case []map[string]any:
		return s
	case []any:
		out := make([]map[string]any, 0, len(s))
		for _, elem := range s {
			if m, ok := extractStringMap(elem); ok {
				out = append(out, m)
			}
		}
		return out
	case []ref.Val:
		out := make([]map[string]any, 0, len(s))
		for _, elem := range s {
			if m, ok := extractStringMap(elem.Value()); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func extractInt64Slice(v ref.Val) ([]int64, bool) {
	if v == nil || isNullValue(v) {
		return nil, false
	}
	if lister, ok := v.(traits.Lister); ok {
		sz, ok := lister.Size().Value().(int64)
		if !ok || sz < 0 {
			return nil, false
		}
		out := make([]int64, 0, sz)
		for i := int64(0); i < sz; i++ {
			elem := lister.Get(types.Int(i))
			n, ok := toInt64(elem.Value())
			if !ok {
				return nil, false
			}
			out = append(out, n)
		}
		return out, true
	}
	switch s := v.Value().(type) {
	case []int64:
		return s, true
	case []ref.Val:
		out := make([]int64, 0, len(s))
		for _, elem := range s {
			n, ok := toInt64(elem.Value())
			if !ok {
				return nil, false
			}
			out = append(out, n)
		}
		return out, true
	case []any:
		out := make([]int64, 0, len(s))
		for _, elem := range s {
			n, ok := toInt64(elem)
			if !ok {
				return nil, false
			}
			out = append(out, n)
		}
		return out, true
	default:
		return nil, false
	}
}

func toInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case int32:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return int64(x), true
	case ref.Val:
		return toInt64(x.Value())
	default:
		return 0, false
	}
}
