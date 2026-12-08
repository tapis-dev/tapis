package textnorm

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// SupportedNormalizeOps lists all declarative normalizer operations allowed in schema.<field>.normalize.
var SupportedNormalizeOps = map[string]bool{
	"trim":            true,
	"uppercase":       true,
	"lowercase":       true,
	"nfkc":            true,
	"strip_spaces":    true,
	"strip_non_alnum": true,
	"digits_only":     true,
	"currency_code":   true,
	"date_to_iso":     true,
	"date_dmy_to_iso": true,
	"date_mdy_to_iso": true,
	"number_clean":    true,
	"number_clean_eu": true,
	"round2":          true,
	"round_5sen":      true,
}

// FoldUnicodeText normalizes Unicode fullwidth ASCII, non-breaking/ideographic spaces,
// regional decimal digits (Arabic-Indic, Eastern Arabic/Persian, Thai, Devanagari, Bengali),
// Arabic decimal/thousands marks, and mathematical minus signs into ASCII equivalents.
func FoldUnicodeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\u3000' || r == '\u00A0' || r == '\u202F' || r == '\u2009' || r == '\u2007':
			b.WriteByte(' ')
		case r >= 0xFF01 && r <= 0xFF5E: // Fullwidth ASCII variants
			b.WriteRune(r - 0xFEE0)
		case r == '\uFFE5': // Fullwidth Yen ￥
			b.WriteRune('¥')
		case r == '\uFFE6': // Fullwidth Won ￦
			b.WriteRune('₩')
		case r >= 0x0660 && r <= 0x0669: // Arabic-Indic digits ٠-٩
			b.WriteByte(byte('0' + (r - 0x0660)))
		case r >= 0x06F0 && r <= 0x06F9: // Extended Arabic-Indic / Persian digits ۰-۹
			b.WriteByte(byte('0' + (r - 0x06F0)))
		case r == '\u066B': // Arabic decimal separator ٫
			b.WriteByte('.')
		case r == '\u066C': // Arabic thousands separator ٬
			b.WriteByte(',')
		case r >= 0x0E50 && r <= 0x0E59: // Thai digits ๐-๙
			b.WriteByte(byte('0' + (r - 0x0E50)))
		case r >= 0x0966 && r <= 0x096F: // Devanagari digits ०-९
			b.WriteByte(byte('0' + (r - 0x0966)))
		case r >= 0x09E6 && r <= 0x09EF: // Bengali digits ০-৯
			b.WriteByte(byte('0' + (r - 0x09E6)))
		case r == '\u2212': // Unicode mathematical minus −
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DigitsOnly folds all regional Unicode numerals to ASCII and strips all non-digit characters.
func DigitsOnly(s string) string {
	folded := FoldUnicodeText(s)
	var b strings.Builder
	b.Grow(len(folded))
	for i := 0; i < len(folded); i++ {
		if folded[i] >= '0' && folded[i] <= '9' {
			b.WriteByte(folded[i])
		}
	}
	return b.String()
}

var rawCurrencyStripTokens = []string{
	// ISO 4217 codes
	"MYR", "SGD", "USD", "EUR", "GBP", "AUD", "CAD", "NZD", "JPY", "KRW", "CNY", "RMB",
	"HKD", "TWD", "NTD", "THB", "IDR", "VND", "PHP", "INR", "PKR", "BDT",
	"ARS", "BRL", "MXN", "CLP", "COP", "PEN", "UYU",
	"CHF", "PLN", "CZK", "SEK", "NOK", "DKK", "HUF", "RON", "TRY", "RUB", "UAH",
	"SAR", "AED", "QAR", "KWD", "BHD", "OMR", "EGP", "ILS", "NIS", "ZAR", "NGN", "KES",
	// Multi-character symbols & local abbreviations
	"SG$", "US$", "AU$", "CA$", "NZ$", "HK$", "NT$", "AR$", "MX$", "CL$", "CO$", "$AR", "$U",
	"SFR.", "SFR", "FR.", "S/.", "S/", "RP.", "RP", "RS.", "RS", "RM", "R$", "S$", "A$", "C$",
	"E£", "DHS", "DH", "SR", "TL", "KR.", "KR", "FT", "LEI", "KSH", "TK.",
	"ZŁ", "ZL", "KČ", "KC", "VNĐ",
	"РУБ.", "РУБ", "ГРН.", "ГРН",
	"ر.س.", "ر.س", "د.إ.", "د.إ", "ر.ق", "د.ك", "د.ب", "ر.ع", "ج.م",
	"ريال", "درهم", "บาท", "人民币",
	// Single-character currency symbols
	"$", "€", "£", "¥", "₩", "฿", "₫", "Đ", "₱", "₹", "₺", "₽", "₴", "₪", "₦", "৳", "﷼",
	"円", "원", "元",
}

var sortedCurrencyStripTokens []string

func init() {
	sortedCurrencyStripTokens = append([]string(nil), rawCurrencyStripTokens...)
	sort.Slice(sortedCurrencyStripTokens, func(i, j int) bool {
		if len(sortedCurrencyStripTokens[i]) != len(sortedCurrencyStripTokens[j]) {
			return len(sortedCurrencyStripTokens[i]) > len(sortedCurrencyStripTokens[j])
		}
		return sortedCurrencyStripTokens[i] < sortedCurrencyStripTokens[j]
	})
}

// CleanNumber parses formatted monetary strings across global locale conventions:
// Anglo ("$1,240.50"), EU/LATAM ("AR$ 1.240,50", "1.234.567,89 €"), French NBSP ("1 234,50 €"),
// Swiss apostrophe ("CHF 1'234'567.89"), multi-dot integer ("Rp 1.250.000"),
// Indian ("₹ 12,34,567.89"), Arabic-Indic ("١٬٢٥٠٫٥٠ ر.س"), parenthesized negatives ("(1.240,50)"),
// and SAP/German trailing minus ("1.240,50-").
func CleanNumber(v any) (float64, bool) {
	return cleanNumber(v, false)
}

// CleanNumberEU behaves like CleanNumber, except that an ambiguous single-dot 3-digit group
// such as "1.250" is treated as a European/LATAM thousands separator (1250) and a single comma
// is always treated as the decimal separator ("1,250" -> 1.25).
func CleanNumberEU(v any) (float64, bool) {
	return cleanNumber(v, true)
}

func cleanNumber(v any, preferEU bool) (float64, bool) {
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
	case json.Number:
		f, err := x.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case string:
		return parseLocaleNumber(x, preferEU)
	default:
		return 0, false
	}
}

func parseLocaleNumber(raw string, preferEU bool) (float64, bool) {
	s := strings.TrimSpace(FoldUnicodeText(raw))
	if s == "" {
		return 0, false
	}
	neg := false
	stripSigns := func(in string) string {
		cur := strings.TrimSpace(in)
		for {
			before := cur
			if strings.HasPrefix(cur, "(") && strings.HasSuffix(cur, ")") && len(cur) > 2 {
				neg = !neg
				cur = strings.TrimSpace(cur[1 : len(cur)-1])
			}
			if strings.HasPrefix(cur, "-") {
				neg = !neg
				cur = strings.TrimSpace(cur[1:])
			} else if strings.HasPrefix(cur, "+") {
				cur = strings.TrimSpace(cur[1:])
			}
			if strings.HasSuffix(cur, "-") {
				neg = !neg
				cur = strings.TrimSpace(cur[:len(cur)-1])
			}
			if cur == before {
				break
			}
		}
		return cur
	}

	s = stripSigns(s)
	upper := strings.ToUpper(s)
	for pass := 0; pass < 3; pass++ {
		changed := false
		for _, tok := range sortedCurrencyStripTokens {
			if strings.HasPrefix(upper, tok) {
				rest := upper[len(tok):]
				if tokenPrefixBoundaryOK(tok, rest) {
					upper = strings.TrimSpace(rest)
					changed = true
					break
				}
			}
			if strings.HasSuffix(upper, tok) {
				rest := upper[:len(upper)-len(tok)]
				if tokenSuffixBoundaryOK(tok, rest) {
					upper = strings.TrimSpace(rest)
					changed = true
					break
				}
			}
		}
		upper = stripSigns(upper)
		if !changed {
			break
		}
	}

	// Strip space and Swiss apostrophe thousands separators.
	upper = strings.NewReplacer(" ", "", "'", "", "\u2019", "").Replace(upper)
	if upper == "" {
		return 0, false
	}

	normalized := normalizeNumericSeparators(upper, preferEU)
	f, err := strconv.ParseFloat(normalized, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if neg {
		f = -f
	}
	return f, true
}

func isASCIILetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isNumericBoundaryByte(b byte) bool {
	return b == ' ' || b == '-' || b == '+' || b == '(' || b == ')' || b == '.' || b == ',' || (b >= '0' && b <= '9')
}

func tokenPrefixBoundaryOK(tok, rest string) bool {
	if rest == "" {
		return false
	}
	if !isASCIILetter(tok[len(tok)-1]) {
		return true
	}
	return isNumericBoundaryByte(rest[0])
}

func tokenSuffixBoundaryOK(tok, rest string) bool {
	if rest == "" {
		return false
	}
	if !isASCIILetter(tok[0]) {
		return true
	}
	return isNumericBoundaryByte(rest[len(rest)-1])
}

func normalizeNumericSeparators(s string, preferEU bool) string {
	dotCount := strings.Count(s, ".")
	commaCount := strings.Count(s, ",")

	switch {
	case dotCount > 0 && commaCount > 0:
		// Both separators present: whichever appears last is the decimal separator.
		if strings.LastIndexByte(s, ',') > strings.LastIndexByte(s, '.') {
			return strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
		}
		return strings.ReplaceAll(s, ",", "")

	case commaCount > 0:
		if commaCount > 1 {
			return strings.ReplaceAll(s, ",", "")
		}
		idx := strings.IndexByte(s, ',')
		intPart := s[:idx]
		fracPart := s[idx+1:]
		if !preferEU && len(fracPart) == 3 && len(intPart) > 0 && intPart != "0" && isAllDigits(intPart) && isAllDigits(fracPart) {
			return intPart + fracPart
		}
		return intPart + "." + fracPart

	case dotCount > 1:
		// Multi-dot thousands separator (e.g. "1.250.000" IDR/VND/CLP/ARS/EUR).
		parts := strings.Split(s, ".")
		if len(parts[0]) >= 1 && len(parts[0]) <= 3 && isAllDigits(parts[0]) {
			allThree := true
			for i := 1; i < len(parts); i++ {
				if len(parts[i]) != 3 || !isAllDigits(parts[i]) {
					allThree = false
					break
				}
			}
			if allThree {
				return strings.Join(parts, "")
			}
		}
		return s

	case dotCount == 1:
		if preferEU {
			idx := strings.IndexByte(s, '.')
			intPart := s[:idx]
			fracPart := s[idx+1:]
			if len(fracPart) == 3 && len(intPart) >= 1 && len(intPart) <= 3 && intPart != "0" && isAllDigits(intPart) && isAllDigits(fracPart) {
				return intPart + fracPart
			}
		}
		return s

	default:
		return s
	}
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
