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
	"github.com/tapis-dev/tapis/internal/textnorm"
)

var (
	dmyNumericRe   = regexp.MustCompile(`^(\d{1,2})[/.\-](\d{1,2})[/.\-](\d{2}|\d{4})$`)
	ymdSlashRe     = regexp.MustCompile(`^(\d{4})[/.\-](\d{1,2})[/.\-](\d{1,2})$`)
	isoDateRe      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	cjkDateRe      = regexp.MustCompile(`^(\d{2,4})\s*[년年]\s*(\d{1,2})\s*[월月]\s*(\d{1,2})\s*[일日]?$`)
	rocDateRe      = regexp.MustCompile(`^(?:中華民國|中華民国|民國|民国|(?i)ROC)\s*(\d{1,3})\s*(?:年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*日?|[/.\-](\d{1,2})[/.\-](\d{1,2}))$`)
	jpEraKanjiRe   = regexp.MustCompile(`^(令和|平成|昭和)\s*(元|\d{1,2})\s*年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*日?$`)
	jpEraShortRe   = regexp.MustCompile(`^(?i)([RHS])\s*(\d{1,2})[/.\-](\d{1,2})[/.\-](\d{1,2})$`)
	vnDateRe       = regexp.MustCompile(`(?i)^(?:ngày\s*)?(\d{1,2})\s*tháng\s*(\d{1,2})\s*năm\s*(\d{4})$`)
	dmyWordRe      = regexp.MustCompile(`(?i)^(\d{1,2})(?:st|nd|rd|th|er|º|°)?\.?(?:\s+(?:de|del|of))?[\s\-/.,]+([\p{L}\p{M}]+(?:\.[\p{L}\p{M}]+\.?|\.)?)(?:\s+(?:de|del|of))?[\s\-/.,]+(?:พ\.ศ\.?\s*)?(\d{2}|\d{4})$`)
	mdyWordRe      = regexp.MustCompile(`(?i)^([\p{L}\p{M}]+(?:\.[\p{L}\p{M}]+\.?|\.)?)[\s.\-]+(\d{1,2})(?:st|nd|rd|th|er|º|°)?[,\s]+(?:พ\.ศ\.?\s*)?(\d{2}|\d{4})$`)
	trailingTimeRe = regexp.MustCompile(`(?i)(?:T|\s+)\d{1,2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:\s*(?:AM|PM|UTC|GMT|Z|[+-]\d{2}:?\d{2}))?$`)
)

// levantineMonthReplacer folds two-word Arabic/Levantine month names into single-word tokens
// prior to word-date regex matching.
var levantineMonthReplacer = strings.NewReplacer(
	"كانون الثاني", "يناير",
	"تشرين الأول", "أكتوبر",
	"تشرين الثاني", "نوفمبر",
	"كانون الأول", "ديسمبر",
	"شباط", "فبراير",
	"آذار", "مارس",
	"نيسان", "أبريل",
	"أيار", "مايو",
	"حزيران", "يونيو",
	"تموز", "يوليو",
	"آب", "أغسطس",
	"أيلول", "سبتمبر",
)

// Global month abbreviations and names mapped to 1..12:
// English, Malay/Indonesian, Spanish, Portuguese, French, German, Italian, Dutch,
// Polish, Turkish, Thai, and Arabic Gregorian.
var monthLookup = map[string]time.Month{
	// January
	"jan": time.January, "january": time.January, "januari": time.January,
	"ene": time.January, "enero": time.January,
	"janeiro": time.January, "janvier": time.January, "janv": time.January,
	"januar": time.January, "gen": time.January, "gennaio": time.January,
	"sty": time.January, "styczeń": time.January, "stycznia": time.January,
	"oca": time.January, "ocak": time.January,
	"ม.ค": time.January, "มกราคม": time.January,
	"يناير": time.January,

	// February
	"feb": time.February, "february": time.February, "februari": time.February,
	"febrero": time.February, "fev": time.February, "fevereiro": time.February,
	"fév": time.February, "févr": time.February, "février": time.February, "fevrier": time.February,
	"februar": time.February, "febbraio": time.February,
	"lut": time.February, "luty": time.February, "lutego": time.February,
	"şub": time.February, "sub": time.February, "şubat": time.February, "subat": time.February,
	"ก.พ": time.February, "กุมภาพันธ์": time.February,
	"فبراير": time.February,

	// March
	"mar": time.March, "march": time.March, "mac": time.March, "maret": time.March,
	"marzo": time.March, "março": time.March, "marco": time.March, "mars": time.March,
	"mär": time.March, "märz": time.March, "marz": time.March, "mrz": time.March,
	"maart": time.March, "mrt": time.March,
	"marzec": time.March, "marca": time.March,
	"mart": time.March,
	"มี.ค": time.March, "มีนาคม": time.March,
	"مارس": time.March,

	// April
	"apr": time.April, "april": time.April,
	"abr": time.April, "abril": time.April,
	"avr": time.April, "avril": time.April,
	"aprile": time.April,
	"kwi": time.April, "kwiecień": time.April, "kwietnia": time.April,
	"nis": time.April, "nisan": time.April,
	"เม.ย": time.April, "เมษายน": time.April,
	"أبريل": time.April, "ابريل": time.April,

	// May
	"may": time.May, "mei": time.May, "mayo": time.May, "mai": time.May, "maio": time.May,
	"mag": time.May, "maggio": time.May,
	"maj": time.May, "maja": time.May,
	"mayıs": time.May, "mayis": time.May,
	"พ.ค": time.May, "พฤษภาคม": time.May,
	"مايو": time.May,

	// June
	"jun": time.June, "june": time.June, "juni": time.June, "junio": time.June, "junho": time.June,
	"juin": time.June, "giu": time.June, "giugno": time.June,
	"cze": time.June, "czerwiec": time.June, "czerwca": time.June,
	"haz": time.June, "haziran": time.June,
	"มิ.ย": time.June, "มิถุนายน": time.June,
	"يونيو": time.June,

	// July
	"jul": time.July, "july": time.July, "julai": time.July, "juli": time.July,
	"julio": time.July, "julho": time.July, "juil": time.July, "juillet": time.July,
	"lug": time.July, "luglio": time.July,
	"lip": time.July, "lipiec": time.July, "lipca": time.July,
	"tem": time.July, "temmuz": time.July,
	"ก.ค": time.July, "กรกฎาคม": time.July,
	"يوليو": time.July,

	// August
	"aug": time.August, "august": time.August, "ogos": time.August, "ogo": time.August,
	"agu": time.August, "agustus": time.August,
	"ago": time.August, "agosto": time.August,
	"aoû": time.August, "août": time.August, "aout": time.August,
	"augustus": time.August,
	"sie": time.August, "sierpień": time.August, "sierpnia": time.August,
	"ağu": time.August, "agu.": time.August, "ağustos": time.August, "agustos": time.August,
	"ส.ค": time.August, "สิงหาคม": time.August,
	"أغسطس": time.August, "اغسطس": time.August,

	// September
	"sep": time.September, "sept": time.September, "september": time.September,
	"set": time.September, "septiembre": time.September, "setembro": time.September,
	"septembre": time.September, "settembre": time.September,
	"wrz": time.September, "wrzesień": time.September, "września": time.September,
	"eyl": time.September, "eylül": time.September, "eylul": time.September,
	"ก.ย": time.September, "กันยายน": time.September,
	"سبتمبر": time.September,

	// October
	"oct": time.October, "october": time.October, "okt": time.October, "oktober": time.October,
	"octubre": time.October, "out": time.October, "outubro": time.October,
	"octobre": time.October, "ott": time.October, "ottobre": time.October,
	"paź": time.October, "paz": time.October, "październik": time.October, "października": time.October,
	"eki": time.October, "ekim": time.October,
	"ต.ค": time.October, "ตุลาคม": time.October,
	"أكتوبر": time.October, "اكتوبر": time.October,

	// November
	"nov": time.November, "november": time.November, "noviembre": time.November,
	"novembro": time.November, "novembre": time.November,
	"lis": time.November, "listopad": time.November, "listopada": time.November,
	"kas": time.November, "kasım": time.November, "kasim": time.November,
	"พ.ย": time.November, "พฤศจิกายน": time.November,
	"نوفمبر": time.November,

	// December
	"dec": time.December, "december": time.December, "dis": time.December, "disember": time.December,
	"des": time.December, "desember": time.December,
	"dic": time.December, "diciembre": time.December, "dez": time.December, "dezembro": time.December,
	"déc": time.December, "décembre": time.December, "decembre": time.December,
	"dezember": time.December, "dicembre": time.December,
	"gru": time.December, "grudzień": time.December, "grudnia": time.December,
	"ara": time.December, "aralık": time.December, "aralik": time.December,
	"ธ.ค": time.December, "ธันวาคม": time.December,
	"ديسمبر": time.December,
}

// SupportedOps lists all declarative normalizers allowed in schema.<field>.normalize.
var SupportedOps = textnorm.SupportedNormalizeOps

// FoldFullwidth converts Unicode fullwidth ASCII, NBSP/ideographic spaces, regional
// decimal digits (Arabic-Indic, Persian, Thai, Devanagari, Bengali), and Unicode minus
// into standard halfwidth ASCII equivalents.
func FoldFullwidth(s string) string {
	return textnorm.FoldUnicodeText(s)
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
		case "nfkc":
			cur = strings.TrimSpace(FoldFullwidth(fmt.Sprint(cur)))
		case "strip_spaces":
			cur = strings.Join(strings.Fields(FoldFullwidth(fmt.Sprint(cur))), "")
		case "strip_non_alnum":
			var b strings.Builder
			for _, r := range FoldFullwidth(fmt.Sprint(cur)) {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					b.WriteRune(r)
				}
			}
			cur = b.String()
		case "digits_only":
			cur = textnorm.DigitsOnly(fmt.Sprint(cur))
		case "currency_code":
			cur = NormalizeCurrency(fmt.Sprint(cur))
		case "date_dmy_to_iso", "date_to_iso":
			cur = NormalizeDMYToISO(fmt.Sprint(cur))
		case "date_mdy_to_iso":
			cur = NormalizeMDYToISO(fmt.Sprint(cur))
		case "number_clean":
			if f, ok := CleanNumber(cur); ok {
				cur = f
			}
		case "number_clean_eu":
			if f, ok := CleanNumberEU(cur); ok {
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

// NormalizeCurrency maps common global symbols and names across Americas, Europe,
// Middle East & Africa, and Asia-Pacific to ISO 4217 codes.
func NormalizeCurrency(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(FoldFullwidth(raw)))
	s = strings.Trim(s, ".:")
	if s == "MYR (RM)" || s == "RM (MYR)" {
		return "MYR"
	}
	s = strings.Trim(s, "()")
	s = strings.TrimSpace(s)
	switch s {
	// Asia-Pacific
	case "RM", "MYR", "MYR (RM)", "RINGGIT", "MALAYSIAN RINGGIT":
		return "MYR"
	case "S$", "SG$", "SGD", "SINGAPORE DOLLAR":
		return "SGD"
	case "A$", "AU$", "AUD", "AUSTRALIAN DOLLAR":
		return "AUD"
	case "NZ$", "NZD", "NEW ZEALAND DOLLAR":
		return "NZD"
	case "¥", "円", "YEN", "JPY", "JAPANESE YEN":
		return "JPY"
	case "₩", "원", "WON", "KRW", "KOREAN WON":
		return "KRW"
	case "RMB", "CNY", "元", "人民币", "YUAN":
		return "CNY"
	case "HK$", "HKD":
		return "HKD"
	case "NT$", "NTD", "TWD":
		return "TWD"
	case "฿", "บาท", "BAHT", "THB":
		return "THB"
	case "RP", "RUPIAH", "IDR":
		return "IDR"
	case "₫", "Đ", "VNĐ", "DONG", "VND":
		return "VND"
	case "₱", "PHP", "PHILIPPINE PESO":
		return "PHP"
	case "₹", "RS", "INR", "RUPEE", "INDIAN RUPEE":
		return "INR"
	case "PKR":
		return "PKR"
	case "৳", "TK", "BDT", "TAKA":
		return "BDT"

	// Americas
	case "US$", "$", "USD", "US DOLLAR":
		return "USD"
	case "CA$", "C$", "CAD", "CANADIAN DOLLAR":
		return "CAD"
	case "AR$", "$AR", "ARS", "PESO ARGENTINO", "ARGENTINE PESO":
		return "ARS"
	case "R$", "BRL", "REAL", "REAIS", "BRAZILIAN REAL":
		return "BRL"
	case "MX$", "MXN", "PESO MEXICANO", "MEXICAN PESO":
		return "MXN"
	case "CL$", "CLP", "PESO CHILENO":
		return "CLP"
	case "CO$", "COP", "PESO COLOMBIANO":
		return "COP"
	case "S/", "S/.", "PEN", "SOL", "SOLES":
		return "PEN"
	case "$U", "UYU":
		return "UYU"

	// Europe
	case "€", "EUR", "EURO":
		return "EUR"
	case "£", "GBP", "POUND", "POUND STERLING":
		return "GBP"
	case "CHF", "SFR", "FR", "SWISS FRANC":
		return "CHF"
	case "ZŁ", "ZL", "PLN", "ZLOTY":
		return "PLN"
	case "KČ", "KC", "CZK", "KORUNA":
		return "CZK"
	case "SEK", "NOK", "DKK":
		return s
	case "FT", "HUF", "FORINT":
		return "HUF"
	case "LEI", "RON":
		return "RON"
	case "₺", "TL", "TRY", "TURKISH LIRA":
		return "TRY"
	case "₽", "РУБ", "RUB", "RUBLE":
		return "RUB"
	case "₴", "ГРН", "UAH", "HRYVNIA":
		return "UAH"

	// Middle East & Africa
	case "SAR", "SR", "ر.س", "ريال", "﷼", "SAUDI RIYAL":
		return "SAR"
	case "AED", "DHS", "DH", "د.إ", "درهم", "UAE DIRHAM":
		return "AED"
	case "QAR", "ر.ق":
		return "QAR"
	case "KWD", "د.ك":
		return "KWD"
	case "BHD", "د.ب":
		return "BHD"
	case "OMR", "ر.ع":
		return "OMR"
	case "EGP", "E£", "ج.م":
		return "EGP"
	case "₪", "ILS", "NIS", "SHEKEL":
		return "ILS"
	case "ZAR", "RAND", "SOUTH AFRICAN RAND":
		return "ZAR"
	case "₦", "NGN", "NAIRA":
		return "NGN"
	case "KES", "KSH":
		return "KES"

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

// NormalizeDMYToISO converts ISO, DD/MM/YYYY (with unambiguous MM/DD/YYYY fallback),
// YYYY/MM/DD, CJK, Japanese Imperial Era (令和/平成/昭和), Taiwan ROC Minguo (民國),
// Thai Buddhist Era (พ.ศ.), Vietnamese, Arabic, and multilingual word dates to YYYY-MM-DD.
func NormalizeDMYToISO(raw string) string {
	return normalizeDateToISO(raw, false)
}

// NormalizeMDYToISO converts US/North American MM/DD/YYYY (with unambiguous DD/MM/YYYY fallback),
// ISO, YYYY/MM/DD, CJK/regional calendars, and multilingual word dates to YYYY-MM-DD.
func NormalizeMDYToISO(raw string) string {
	return normalizeDateToISO(raw, true)
}

func normalizeDateToISO(raw string, preferMDY bool) string {
	s := strings.TrimSpace(FoldFullwidth(raw))
	if s == "" {
		return s
	}
	s = strings.TrimSpace(trailingTimeRe.ReplaceAllString(s, ""))
	if isoDateRe.MatchString(s) {
		parts := strings.Split(s, "-")
		yr, _ := strconv.Atoi(parts[0])
		mon, _ := strconv.Atoi(parts[1])
		day, _ := strconv.Atoi(parts[2])
		if iso, ok := validISODate(normalizeCalendarYear(yr), mon, day); ok {
			return iso
		}
		return raw
	}
	if m := rocDateRe.FindStringSubmatch(s); len(m) == 6 {
		rocYr, _ := strconv.Atoi(m[1])
		monStr, dayStr := m[2], m[3]
		if monStr == "" {
			monStr, dayStr = m[4], m[5]
		}
		mon, _ := strconv.Atoi(monStr)
		day, _ := strconv.Atoi(dayStr)
		if rocYr >= 1 && rocYr <= 250 {
			if iso, ok := validISODate(rocYr+1911, mon, day); ok {
				return iso
			}
		}
	}
	if m := cjkDateRe.FindStringSubmatch(s); len(m) == 4 {
		yr, _ := strconv.Atoi(m[1])
		mon, _ := strconv.Atoi(m[2])
		day, _ := strconv.Atoi(m[3])
		if yr >= 1 && yr <= 250 {
			// Bare 2-3 digit year in CJK format (e.g. "115年12月8日" Taiwan ROC Minguo).
			yr += 1911
		}
		if iso, ok := validISODate(normalizeCalendarYear(yr), mon, day); ok {
			return iso
		}
	}
	if m := jpEraKanjiRe.FindStringSubmatch(s); len(m) == 5 {
		eraYr := 1
		if m[2] != "元" {
			eraYr, _ = strconv.Atoi(m[2])
		}
		mon, _ := strconv.Atoi(m[3])
		day, _ := strconv.Atoi(m[4])
		if yr, ok := jpEraToGregorian(m[1], eraYr); ok {
			if iso, ok := validISODate(yr, mon, day); ok {
				return iso
			}
		}
	}
	if m := jpEraShortRe.FindStringSubmatch(s); len(m) == 5 {
		eraYr, _ := strconv.Atoi(m[2])
		mon, _ := strconv.Atoi(m[3])
		day, _ := strconv.Atoi(m[4])
		if yr, ok := jpEraToGregorian(strings.ToUpper(m[1]), eraYr); ok {
			if iso, ok := validISODate(yr, mon, day); ok {
				return iso
			}
		}
	}
	if m := vnDateRe.FindStringSubmatch(s); len(m) == 4 {
		day, _ := strconv.Atoi(m[1])
		mon, _ := strconv.Atoi(m[2])
		yr, _ := strconv.Atoi(m[3])
		if iso, ok := validISODate(normalizeCalendarYear(yr), mon, day); ok {
			return iso
		}
	}
	if m := ymdSlashRe.FindStringSubmatch(s); len(m) == 4 {
		yr, _ := strconv.Atoi(m[1])
		mon, _ := strconv.Atoi(m[2])
		day, _ := strconv.Atoi(m[3])
		if iso, ok := validISODate(normalizeCalendarYear(yr), mon, day); ok {
			return iso
		}
	}
	if m := dmyNumericRe.FindStringSubmatch(s); len(m) == 4 {
		first, _ := strconv.Atoi(m[1])
		second, _ := strconv.Atoi(m[2])
		yr, _ := strconv.Atoi(m[3])
		if yr < 100 {
			yr += 2000
		}
		yr = normalizeCalendarYear(yr)
		if preferMDY {
			// Try MM/DD/YYYY first, then unambiguous DD/MM/YYYY when first > 12.
			if iso, ok := validISODate(yr, first, second); ok {
				return iso
			}
			if first > 12 && second <= 12 {
				if iso, ok := validISODate(yr, second, first); ok {
					return iso
				}
			}
		} else {
			// Try DD/MM/YYYY first, then unambiguous MM/DD/YYYY when second > 12.
			if iso, ok := validISODate(yr, second, first); ok {
				return iso
			}
			if second > 12 && first <= 12 {
				if iso, ok := validISODate(yr, first, second); ok {
					return iso
				}
			}
		}
	}

	wordInput := levantineMonthReplacer.Replace(s)
	if m := dmyWordRe.FindStringSubmatch(wordInput); len(m) == 4 {
		day, _ := strconv.Atoi(m[1])
		mon, ok := lookupMonth(m[2])
		yr, _ := strconv.Atoi(m[3])
		if yr < 100 {
			yr += 2000
		}
		if ok {
			if iso, valid := validISODate(normalizeCalendarYear(yr), int(mon), day); valid {
				return iso
			}
		}
	}
	if m := mdyWordRe.FindStringSubmatch(wordInput); len(m) == 4 {
		mon, ok := lookupMonth(m[1])
		day, _ := strconv.Atoi(m[2])
		yr, _ := strconv.Atoi(m[3])
		if yr < 100 {
			yr += 2000
		}
		if ok {
			if iso, valid := validISODate(normalizeCalendarYear(yr), int(mon), day); valid {
				return iso
			}
		}
	}
	return s
}

func lookupMonth(raw string) (time.Month, bool) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if m, ok := monthLookup[key]; ok {
		return m, true
	}
	key = strings.TrimRight(key, ".")
	m, ok := monthLookup[key]
	return m, ok
}

// normalizeCalendarYear converts Thai Buddhist Era years (2443..2700, Gregorian + 543) to Gregorian.
func normalizeCalendarYear(yr int) int {
	if yr >= 2443 && yr <= 2700 {
		return yr - 543
	}
	return yr
}

func validISODate(yr, mon, day int) (string, bool) {
	if yr < 1900 || yr > 2200 || day < 1 || day > 31 || mon < 1 || mon > 12 {
		return "", false
	}
	t := time.Date(yr, time.Month(mon), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day || int(t.Month()) != mon {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

func jpEraToGregorian(era string, year int) (int, bool) {
	if year < 1 {
		return 0, false
	}
	switch era {
	case "令和", "R":
		return 2018 + year, true
	case "平成", "H":
		return 1988 + year, true
	case "昭和", "S":
		return 1925 + year, true
	default:
		return 0, false
	}
}

// CleanNumber parses formatted monetary strings across Anglo, EU/LATAM, French, Swiss,
// Indian, CJK, and Arabic-Indic conventions.
func CleanNumber(v any) (float64, bool) {
	return textnorm.CleanNumber(v)
}

// CleanNumberEU parses European/LATAM formatted monetary strings where ambiguous single-dot
// 3-digit groups ("1.250") are thousands separators and commas are decimal separators.
func CleanNumberEU(v any) (float64, bool) {
	return textnorm.CleanNumberEU(v)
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
