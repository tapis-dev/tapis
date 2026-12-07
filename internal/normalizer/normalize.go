package normalizer

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tapis-dev/tapis/internal/pipeline"
)

var (
	dmyNumericRe  = regexp.MustCompile(`^(\d{1,2})[/.\-](\d{1,2})[/.\-](\d{2}|\d{4})$`)
	ymdSlashRe    = regexp.MustCompile(`^(\d{4})[/.\-](\d{1,2})[/.\-](\d{1,2})$`)
	isoDateRe     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	dmyWordRe     = regexp.MustCompile(`(?i)^(\d{1,2})(?:st|nd|rd|th)?[\s\-/.]+([a-z]+)[\s\-/.,]+(\d{2}|\d{4})$`)
	mdyWordRe     = regexp.MustCompile(`(?i)^([a-z]+)[\s.\-]+(\d{1,2})(?:st|nd|rd|th)?[,\s]+(\d{2}|\d{4})$`)
	trailingTimeRe = regexp.MustCompile(`(?i)(?:T|\s+)\d{1,2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:\s*(?:AM|PM|UTC|GMT|Z|[+-]\d{2}:?\d{2}))?$`)
)

// Malay + English month abbreviations/names mapped to 1..12.
var monthLookup = map[string]time.Month{
	"jan": time.January, "january": time.January, "januari": time.January,
	"feb": time.February, "february": time.February, "februari": time.February,
	"mar": time.March, "march": time.March, "mac": time.March,
	"apr": time.April, "april": time.April,
	"may": time.May, "mei": time.May,
	"jun": time.June, "june": time.June,
	"jul": time.July, "july": time.July, "julai": time.July,
	"aug": time.August, "august": time.August, "ogos": time.August, "ogo": time.August,
	"sep": time.September, "sept": time.September, "september": time.September,
	"oct": time.October, "october": time.October, "okt": time.October, "oktober": time.October,
	"nov": time.November, "november": time.November,
	"dec": time.December, "december": time.December, "dis": time.December, "disember": time.December,
}

// SupportedOps lists all declarative normalizers allowed in schema.<field>.normalize.
var SupportedOps = map[string]bool{
	"trim":            true,
	"uppercase":       true,
	"lowercase":       true,
	"strip_spaces":    true,
	"strip_non_alnum": true,
	"currency_code":   true,
	"date_dmy_to_iso": true,
	"number_clean":    true,
	"round2":          true,
	"round_5sen":      true,
}

// Apply returns a shallow-cloned map with all schema-declared field normalizers applied.
func Apply(cfg *pipeline.Config, data map[string]any) map[string]any {
	if cfg == nil || data == nil {
		return data
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = v
	}
	for field, spec := range cfg.Schema {
		raw, exists := out[field]
		if !exists || raw == nil {
			continue
		}
		if spec.Type == "array" && len(spec.Items) > 0 {
			hasItemNorm := false
			for _, colSpec := range spec.Items {
				if len(colSpec.Normalize) > 0 {
					hasItemNorm = true
					break
				}
			}
			if !hasItemNorm {
				continue
			}
			if rows, ok := toRowSlice(raw); ok {
				normRows := make([]any, len(rows))
				for i, row := range rows {
					cloned := make(map[string]any, len(row))
					for ck, cv := range row {
						cloned[ck] = cv
					}
					for colName, colSpec := range spec.Items {
						if len(colSpec.Normalize) > 0 {
							if cv, ok := cloned[colName]; ok && cv != nil {
								cloned[colName] = applyOps(cv, colSpec.Type, colSpec.Normalize)
							}
						}
					}
					normRows[i] = cloned
				}
				out[field] = normRows
			}
			continue
		}
		if len(spec.Normalize) > 0 {
			out[field] = applyOps(raw, spec.Type, spec.Normalize)
		}
	}
	return out
}

func applyOps(val any, fieldType string, ops []string) any {
	cur := val
	for _, op := range ops {
		switch strings.ToLower(strings.TrimSpace(op)) {
		case "trim":
			cur = strings.TrimSpace(fmt.Sprint(cur))
		case "uppercase":
			cur = strings.ToUpper(strings.TrimSpace(fmt.Sprint(cur)))
		case "lowercase":
			cur = strings.ToLower(strings.TrimSpace(fmt.Sprint(cur)))
		case "strip_spaces":
			cur = strings.Join(strings.Fields(fmt.Sprint(cur)), "")
		case "strip_non_alnum":
			var b strings.Builder
			for _, r := range fmt.Sprint(cur) {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					b.WriteRune(r)
				}
			}
			cur = b.String()
		case "currency_code":
			cur = NormalizeCurrency(fmt.Sprint(cur))
		case "date_dmy_to_iso":
			cur = NormalizeDMYToISO(fmt.Sprint(cur))
		case "number_clean":
			if f, ok := CleanNumber(cur); ok {
				cur = f
			}
		case "round2":
			if f, ok := CleanNumber(cur); ok {
				cur = math.Round(f*100) / 100
			}
		case "round_5sen":
			if f, ok := CleanNumber(cur); ok {
				cur = Round5Sen(f)
			}
		}
	}
	if fieldType == "number" {
		if f, ok := CleanNumber(cur); ok {
			return f
		}
	}
	return cur
}

// NormalizeCurrency maps common global symbols and names to ISO 4217 codes.
func NormalizeCurrency(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.Trim(s, ".:")
	if s == "MYR (RM)" || s == "RM (MYR)" {
		return "MYR"
	}
	s = strings.Trim(s, "()")
	s = strings.TrimSpace(s)
	switch s {
	case "RM", "MYR", "MYR (RM)", "RINGGIT", "MALAYSIAN RINGGIT":
		return "MYR"
	case "S$", "SG$", "SGD", "SINGAPORE DOLLAR":
		return "SGD"
	case "US$", "$", "USD", "US DOLLAR":
		return "USD"
	case "€", "EUR", "EURO":
		return "EUR"
	case "£", "GBP":
		return "GBP"
	case "A$", "AU$", "AUD":
		return "AUD"
	case "CA$", "CAD":
		return "CAD"
	case "¥", "JPY":
		return "JPY"
	case "RMB", "CNY":
		return "CNY"
	default:
		if strings.HasPrefix(s, "RM") && len(s) <= 4 {
			return "MYR"
		}
		if strings.HasPrefix(s, "S$") {
			return "SGD"
		}
		return s
	}
}

// NormalizeDMYToISO converts DD/MM/YYYY, YYYY/MM/DD, timestamps, and English/Malay month dates to YYYY-MM-DD.
func NormalizeDMYToISO(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return s
	}
	s = strings.TrimSpace(trailingTimeRe.ReplaceAllString(s, ""))
	if isoDateRe.MatchString(s) {
		if _, err := time.Parse("2006-01-02", s); err == nil {
			return s
		}
		return raw
	}
	if m := ymdSlashRe.FindStringSubmatch(s); len(m) == 4 {
		yr, _ := strconv.Atoi(m[1])
		mon, _ := strconv.Atoi(m[2])
		day, _ := strconv.Atoi(m[3])
		if day >= 1 && day <= 31 && mon >= 1 && mon <= 12 {
			t := time.Date(yr, time.Month(mon), day, 0, 0, 0, 0, time.UTC)
			if t.Day() == day && int(t.Month()) == mon {
				return t.Format("2006-01-02")
			}
		}
	}
	if m := dmyNumericRe.FindStringSubmatch(s); len(m) == 4 {
		day, _ := strconv.Atoi(m[1])
		mon, _ := strconv.Atoi(m[2])
		yr, _ := strconv.Atoi(m[3])
		if yr < 100 {
			yr += 2000
		}
		if day >= 1 && day <= 31 && mon >= 1 && mon <= 12 {
			t := time.Date(yr, time.Month(mon), day, 0, 0, 0, 0, time.UTC)
			if t.Day() == day && int(t.Month()) == mon {
				return t.Format("2006-01-02")
			}
		}
	}
	if m := dmyWordRe.FindStringSubmatch(s); len(m) == 4 {
		day, _ := strconv.Atoi(m[1])
		mon, ok := monthLookup[strings.ToLower(m[2])]
		yr, _ := strconv.Atoi(m[3])
		if yr < 100 {
			yr += 2000
		}
		if ok && day >= 1 && day <= 31 {
			t := time.Date(yr, mon, day, 0, 0, 0, 0, time.UTC)
			if t.Day() == day && t.Month() == mon {
				return t.Format("2006-01-02")
			}
		}
	}
	if m := mdyWordRe.FindStringSubmatch(s); len(m) == 4 {
		mon, ok := monthLookup[strings.ToLower(m[1])]
		day, _ := strconv.Atoi(m[2])
		yr, _ := strconv.Atoi(m[3])
		if yr < 100 {
			yr += 2000
		}
		if ok && day >= 1 && day <= 31 {
			t := time.Date(yr, mon, day, 0, 0, 0, 0, time.UTC)
			if t.Day() == day && t.Month() == mon {
				return t.Format("2006-01-02")
			}
		}
	}
	return s
}

var currencyTokens = []string{
	"MYR", "SGD", "USD", "EUR", "GBP", "AUD", "CAD", "JPY", "CNY", "RMB",
	"SG$", "US$", "AU$", "CA$", "RM", "S$", "A$", "$", "€", "£", "¥",
}

// CleanNumber parses formatted monetary strings like "RM 1,240.50", "-RM 50.00", "(1,240.50)", or "500.00 MYR".
func CleanNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		neg := false
		if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
			neg = true
			s = strings.TrimSpace(s[1 : len(s)-1])
		}
		if strings.HasPrefix(s, "-") {
			neg = !neg
			s = strings.TrimSpace(s[1:])
		} else if strings.HasPrefix(s, "+") {
			s = strings.TrimSpace(s[1:])
		}
		upper := strings.ToUpper(s)
		for _, tok := range currencyTokens {
			if strings.HasPrefix(upper, tok) {
				upper = strings.TrimSpace(strings.TrimPrefix(upper, tok))
			}
			if strings.HasSuffix(upper, tok) {
				upper = strings.TrimSpace(strings.TrimSuffix(upper, tok))
			}
		}
		if strings.HasPrefix(upper, "-") {
			neg = !neg
			upper = strings.TrimSpace(upper[1:])
		}
		upper = strings.ReplaceAll(upper, ",", "")
		upper = strings.ReplaceAll(upper, " ", "")
		f, err := strconv.ParseFloat(upper, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		if neg {
			f = -f
		}
		return f, true
	default:
		return 0, false
	}
}

// Round5Sen implements Bank Negara Malaysia 5-sen cash rounding.
func Round5Sen(v float64) float64 {
	return math.Round(v*20.0) / 20.0
}

func toRowSlice(v any) ([]map[string]any, bool) {
	switch s := v.(type) {
	case []map[string]any:
		return s, true
	case []any:
		out := make([]map[string]any, 0, len(s))
		for _, item := range s {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out, true
	default:
		return nil, false
	}
}
