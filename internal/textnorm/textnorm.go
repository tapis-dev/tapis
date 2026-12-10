package textnorm

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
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

// FoldUnicodeText strips invisible Unicode BiDi/BOM/NUL control characters, converts
// decomposed accents to NFC, and folds fullwidth ASCII, non-breaking/ideographic spaces,
// regional decimal digits (Arabic-Indic, Persian, Thai, Devanagari, Bengali),
// Arabic decimal/thousands marks, and mathematical minus signs into ASCII equivalents.
func FoldUnicodeText(s string) string {
	if s == "" {
		return ""
	}
	// Precompose NFD accents (common in macOS PDFKit / OCR) to NFC first.
	s = norm.NFC.String(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		// Strip invisible BiDi directional marks, BOM, zero-width spaces, soft hyphens, and NUL bytes.
		case r == 0 || r == '\uFEFF' || r == '\u00AD' || r == '\u061C' ||
			r == '\u200B' || r == '\u200E' || r == '\u200F' || r == '\u2060' ||
			(r >= '\u202A' && r <= '\u202E') || (r >= '\u2066' && r <= '\u2069'):
			continue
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

// FoldNFKC applies full Unicode NFKC compatibility normalization (halfwidth Katakana,
// ligatures, superscripts, compatibility CJK) followed by FoldUnicodeText.
func FoldNFKC(s string) string {
	if s == "" {
		return ""
	}
	return FoldUnicodeText(norm.NFKC.String(s))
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
	"SG$", "US$", "U$S", "AU$", "CA$", "NZ$", "HK$", "NT$", "AR$", "MX$", "CL$", "CO$", "$AR", "$U",
	"SFR.", "SFR", "FR.", "S/.", "S/", "RP.", "RP", "RS.", "RS", "RM", "R$", "S$", "A$", "C$",
	"E£", "DHS", "DH", "SR", "TL", "KR.", "KR", "FT", "LEI", "KSH", "TK.",
	"ZŁ", "ZL", "KČ", "KC", "VNĐ",
	"РУБ.", "РУБ", "ГРН.", "ГРН",
	"ر.س.", "ر.س", "د.إ.", "د.إ", "ر.ق", "د.ك", "د.ب", "ر.ع", "ج.م",
	"ريال", "درهم", "บาท", "人民币",
	// Single-character currency symbols
	"$", "€", "£", "¥", "₩", "฿", "₫", "Đ", "₱", "₹", "₺", "₽", "₴", "₪", "₦", "৳", "﷼", "⃀",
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
// Anglo ("$1,240.50"), EU/LATAM ("AR$ 1.240,50", "1.234.567,89 €"), DACH/Swiss dash-cents
// ("1.250,- €", "CHF 1'250.-"), French NBSP ("1 234,50 €"), Swiss apostrophe ("CHF 1'234'567.89"),
// multi-dot integer ("Rp 1.250.000"), Indian ("₹ 12,34,567.89"), Arabic-Indic ("١٬٢٥٠٫٥٠ ر.س"),
// parenthesized negatives ("(1.240,50)"), and SAP/German trailing minus ("1.240,50-").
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

// expandDashCents normalizes European/Swiss zero-cents dash notation ("1.250,-", "1.250,–",
// "CHF 1'250.-") into explicit ".00" / ",00" BEFORE trailing-minus sign detection, preserving
// whether comma or dot was the decimal separator.
func expandDashCents(cur string) string {
	for _, suf := range []struct{ tail, repl string }{
		{",-", ",00"},
		{",\u2013", ",00"},
		{",\u2014", ",00"},
		{".-", ".00"},
		{".\u2013", ".00"},
		{".\u2014", ".00"},
	} {
		if strings.HasSuffix(cur, suf.tail) {
			prefix := cur[:len(cur)-len(suf.tail)]
			if len(prefix) > 0 && prefix[len(prefix)-1] >= '0' && prefix[len(prefix)-1] <= '9' {
				return prefix + suf.repl
			}
		}
	}
	return cur
}

func parseLocaleNumber(raw string, preferEU bool) (float64, bool) {
	s := strings.TrimSpace(FoldUnicodeText(raw))
	if s == "" {
		return 0, false
	}
	neg := false
	stripSigns := func(in string) string {
		cur := expandDashCents(strings.TrimSpace(in))
		for {
			before := cur
			if strings.HasPrefix(cur, "(") && strings.HasSuffix(cur, ")") && len(cur) > 2 {
				neg = true
				cur = expandDashCents(strings.TrimSpace(cur[1 : len(cur)-1]))
			}
			if strings.HasPrefix(cur, "-") {
				neg = true
				cur = strings.TrimSpace(cur[1:])
			} else if strings.HasPrefix(cur, "+") {
				cur = strings.TrimSpace(cur[1:])
			}
			cur = expandDashCents(cur)
			// SAP/German trailing minus (e.g. "1.240,50-"): only treat as negative when preceded by a digit.
			if len(cur) >= 2 && strings.HasSuffix(cur, "-") && cur[len(cur)-2] >= '0' && cur[len(cur)-2] <= '9' {
				neg = true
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
		// Handle South African Rand "R " prefix only when followed by whitespace to avoid stripping arbitrary "R123" codes.
		if strings.HasPrefix(upper, "R ") {
			upper = strings.TrimSpace(upper[2:])
			changed = true
		}
		if !changed {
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
		}
		upper = stripSigns(upper)
		if !changed {
			break
		}
	}

	// Strip space and Swiss/French apostrophe thousands separators.
	upper = strings.NewReplacer(" ", "", "'", "", "\u2019", "", "\u2018", "", "\u02BC", "", "\u2032", "").Replace(upper)
	if upper == "" || len(upper) > 64 {
		return 0, false
	}
	// Reject Go strconv.ParseFloat non-decimal extensions (hex floats "0x1p4", digit underscores "2026_01", fractions "1/2").
	if strings.ContainsAny(upper, "_XP/") {
		return 0, false
	}

	normalized := normalizeNumericSeparators(upper, preferEU)
	if !isSafeDecimalLiteral(normalized) {
		return 0, false
	}
	f, err := strconv.ParseFloat(normalized, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if neg {
		f = -f
	}
	return f, true
}

// CleanDecimalString cleans a localized/currency-formatted numeric string into a canonical
// signed ASCII decimal string (e.g. "-1234.56") without losing precision through float64,
// rejecting non-decimal literals and extreme exponents (|exp| > 30) that could cause OOM in big.Rat.
func CleanDecimalString(raw string, preferEU bool) (string, bool) {
	s := strings.TrimSpace(FoldUnicodeText(raw))
	if s == "" || len(s) > 128 {
		return "", false
	}
	neg := false
	stripSigns := func(cur string) string {
		for {
			before := cur
			if strings.HasPrefix(cur, "(") && strings.HasSuffix(cur, ")") && len(cur) > 2 {
				neg = true
				cur = expandDashCents(strings.TrimSpace(cur[1 : len(cur)-1]))
			}
			if strings.HasPrefix(cur, "-") {
				neg = true
				cur = strings.TrimSpace(cur[1:])
			} else if strings.HasPrefix(cur, "+") {
				cur = strings.TrimSpace(cur[1:])
			}
			cur = expandDashCents(cur)
			if len(cur) >= 2 && strings.HasSuffix(cur, "-") && cur[len(cur)-2] >= '0' && cur[len(cur)-2] <= '9' {
				neg = true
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
		if strings.HasPrefix(upper, "R ") {
			upper = strings.TrimSpace(upper[2:])
			changed = true
		}
		if !changed {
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
		}
		upper = stripSigns(upper)
		if !changed {
			break
		}
	}

	upper = strings.NewReplacer(" ", "", "'", "", "\u2019", "", "\u2018", "", "\u02BC", "", "\u2032", "").Replace(upper)
	if upper == "" || len(upper) > 64 {
		return "", false
	}
	if strings.ContainsAny(upper, "_XP/") {
		return "", false
	}
	normalized := normalizeNumericSeparators(upper, preferEU)
	if !isSafeDecimalLiteral(normalized) {
		return "", false
	}
	if neg {
		return "-" + normalized, true
	}
	return normalized, true
}

func isSafeDecimalLiteral(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		digits++
		i++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			digits++
			i++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) {
		if s[i] != 'e' && s[i] != 'E' {
			return false
		}
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i != len(s) || i == expStart || i-expStart > 3 {
			return false
		}
		expVal, err := strconv.Atoi(s[expStart:i])
		if err != nil || expVal > 30 {
			return false
		}
	}
	return true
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
			// Validate Western (1,234,567) or Indian (12,34,567) thousands grouping so garbage like "1,2,3" is rejected.
			parts := strings.Split(s, ",")
			if isValidCommaGrouping(parts) {
				return strings.Join(parts, "")
			}
			return s
		}
		idx := strings.IndexByte(s, ',')
		intPart := s[:idx]
		fracPart := s[idx+1:]
		if !preferEU && len(fracPart) == 3 && len(intPart) >= 1 && len(intPart) <= 3 && intPart != "0" && isAllDigits(intPart) && isAllDigits(fracPart) {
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

func isValidCommaGrouping(parts []string) bool {
	if len(parts) < 3 {
		return false
	}
	if len(parts[0]) < 1 || len(parts[0]) > 3 || !isAllDigits(parts[0]) {
		return false
	}
	last := parts[len(parts)-1]
	if len(last) != 3 || !isAllDigits(last) {
		return false
	}
	allThree := true
	allTwo := true
	for i := 1; i < len(parts)-1; i++ {
		if !isAllDigits(parts[i]) {
			return false
		}
		if len(parts[i]) != 3 {
			allThree = false
		}
		if len(parts[i]) != 2 {
			allTwo = false
		}
	}
	return allThree || allTwo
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
