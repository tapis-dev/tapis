package normalizer

import (
	"math"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
)

func TestMYSGNormalizers(t *testing.T) {
	cfg := &pipeline.Config{
		Schema: map[string]pipeline.FieldSpec{
			"invoice_date": {Type: "date", Normalize: []string{"date_dmy_to_iso"}},
			"malay_date":   {Type: "date", Normalize: []string{"date_dmy_to_iso"}},
			"currency":     {Type: "string", Normalize: []string{"currency_code"}},
			"supplier_tin": {Type: "string", Normalize: []string{"strip_spaces", "uppercase"}},
			"total":        {Type: "number", Normalize: []string{"number_clean", "round_5sen"}},
		},
	}

	raw := map[string]any{
		"invoice_date": "07/12/2026",
		"malay_date":   "15 Ogos 2026",
		"currency":     "RM",
		"supplier_tin": " c 2584563200 ",
		"total":        "RM 1,240.03",
	}

	got := Apply(cfg, raw)
	if got["invoice_date"] != "2026-12-07" {
		t.Fatalf("expected 2026-12-07, got %v", got["invoice_date"])
	}
	if got["malay_date"] != "2026-08-15" {
		t.Fatalf("expected 2026-08-15 for Malay Ogos date, got %v", got["malay_date"])
	}
	if got["currency"] != "MYR" {
		t.Fatalf("expected MYR, got %v", got["currency"])
	}
	if got["supplier_tin"] != "C2584563200" {
		t.Fatalf("expected C2584563200, got %v", got["supplier_tin"])
	}
	if got["total"] != 1240.05 {
		t.Fatalf("expected 5-sen rounded 1240.05, got %v", got["total"])
	}
	if NormalizeCurrency("S$") != "SGD" {
		t.Fatalf("expected SGD for S$")
	}
	if NormalizeDMYToISO("3 Dis 2026") != "2026-12-03" {
		t.Fatalf("expected 2026-12-03 for Dis")
	}
}

func TestCJKAndUnicodeNormalizers(t *testing.T) {
	cfg := &pipeline.Config{
		Schema: map[string]pipeline.FieldSpec{
			"jp_reg_no":   {Type: "string", Normalize: []string{"nfkc", "strip_spaces", "uppercase"}},
			"jp_date":     {Type: "date", Normalize: []string{"date_to_iso"}},
			"jp_era_date": {Type: "date", Normalize: []string{"date_to_iso"}},
			"jp_gannen":   {Type: "date", Normalize: []string{"date_to_iso"}},
			"kr_date":     {Type: "date", Normalize: []string{"date_to_iso"}},
			"jp_currency": {Type: "string", Normalize: []string{"currency_code"}},
			"kr_currency": {Type: "string", Normalize: []string{"currency_code"}},
			"jp_amount":   {Type: "number", Normalize: []string{"number_clean"}},
			"kr_amount":   {Type: "number", Normalize: []string{"number_clean"}},
		},
	}

	got := Apply(cfg, map[string]any{
		"jp_reg_no":   "Ｔ１２３４　５６７８９０１２３",
		"jp_date":     "２０２６年１２月８日",
		"jp_era_date": "令和8年12月8日",
		"jp_gannen":   "令和元年5月1日",
		"kr_date":     "2026년 12월 8일",
		"jp_currency": "円",
		"kr_currency": "원",
		"jp_amount":   "￥１２，３４０円",
		"kr_amount":   "₩1,250,000원",
	})

	checks := map[string]any{
		"jp_reg_no":   "T1234567890123",
		"jp_date":     "2026-12-08",
		"jp_era_date": "2026-12-08",
		"jp_gannen":   "2019-05-01",
		"kr_date":     "2026-12-08",
		"jp_currency": "JPY",
		"kr_currency": "KRW",
		"jp_amount":   12340.0,
		"kr_amount":   1250000.0,
	}
	for k, want := range checks {
		if got[k] != want {
			t.Errorf("%s: want %v (%T), got %v (%T)", k, want, want, got[k], got[k])
		}
	}
	if NormalizeDMYToISO("R8.12.8") != "2026-12-08" {
		t.Fatalf("expected R8.12.8 -> 2026-12-08, got %s", NormalizeDMYToISO("R8.12.8"))
	}
}

func TestGlobalNumberFormats(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		euMode   bool
		want     float64
		wantFail bool
	}{
		{"US dollar", "$1,240.50", false, 1240.50, false},
		{"Argentina peso EU decimal", "AR$ 1.240,50", false, 1240.50, false},
		{"Brazil real EU decimal", "R$ 1.500,75", false, 1500.75, false},
		{"German Euro suffix", "1.234.567,89 €", false, 1234567.89, false},
		{"French NBSP thousands", "1\u00A0234\u202F567,89 €", false, 1234567.89, false},
		{"Swiss apostrophe thousands", "CHF 1'234'567.89", false, 1234567.89, false},
		{"Swiss curly apostrophe", "Fr. 1\u2019250.50", false, 1250.50, false},
		{"Indonesian multi-dot Rupiah", "Rp 1.250.000", false, 1250000, false},
		{"Vietnamese multi-dot Dong", "₫ 2.500.000", false, 2500000, false},
		{"Indian lakh/crore grouping", "₹ 12,34,567.89", false, 1234567.89, false},
		{"Saudi Arabic-Indic digits + Riyal", "١٬٢٥٠٫٥٠ ر.س", false, 1250.50, false},
		{"Persian digits", "۱۲٬۵۰۰٫۷۵", false, 12500.75, false},
		{"Thai digits + Baht", "฿ ๑,๒๕๐.๕๐ บาท", false, 1250.50, false},
		{"Bare EU comma decimal", "45,90", false, 45.90, false},
		{"EU zero-prefix weight", "0,500", false, 0.50, false},
		{"Anglo comma thousands", "1,250", false, 1250, false},
		{"EU explicit mode single-dot thousands", "1.250", true, 1250, false},
		{"EU explicit mode single-comma decimal", "1,250", true, 1.25, false},
		{"Parenthesized negative ARS", "(AR$ 1.240,50)", false, -1240.50, false},
		{"SAP/German trailing minus", "1.240,50-", false, -1240.50, false},
		{"SAP trailing minus with currency", "1.240,50- EUR", false, -1240.50, false},
		{"Unicode mathematical minus", "−120,50 €", false, -120.50, false},
		{"Polish Zloty", "1 499,99 zł", false, 1499.99, false},
		{"Turkish Lira", "₺ 3.450,25", false, 3450.25, false},
		{"Israeli Shekel", "₪ 890.00", false, 890.00, false},
		{"Peruvian Sol", "S/. 2,340.80", false, 2340.80, false},
		{"Invalid IP address rejected", "192.168.1.1", false, 0, true},
		{"Invalid non-numeric word rejected", "INVOICE", false, 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got float64
			var ok bool
			if tc.euMode {
				got, ok = CleanNumberEU(tc.input)
			} else {
				got, ok = CleanNumber(tc.input)
			}
			if tc.wantFail {
				if ok {
					t.Fatalf("expected failure for %q, got %v", tc.input, got)
				}
				return
			}
			if !ok {
				t.Fatalf("CleanNumber(%q, eu=%v) failed", tc.input, tc.euMode)
			}
			if math.Abs(got-tc.want) > 1e-6 {
				t.Fatalf("CleanNumber(%q, eu=%v) = %v, want %v", tc.input, tc.euMode, got, tc.want)
			}
		})
	}
}

func TestGlobalDatesAndCalendars(t *testing.T) {
	dmyCases := []struct {
		name  string
		input string
		want  string
	}{
		{"Argentina Spanish de", "08 de diciembre de 2026", "2026-12-08"},
		{"Argentina abbreviated Spanish", "08 de dic. de 2026", "2026-12-08"},
		{"Brazil Portuguese de", "8 de dezembro de 2026", "2026-12-08"},
		{"French accented month", "08 décembre 2026", "2026-12-08"},
		{"French ordinal 1er", "1er janvier 2026", "2026-01-01"},
		{"German dotted day and month", "8. Dez. 2026", "2026-12-08"},
		{"German umlaut March", "15. März 2026", "2026-03-15"},
		{"Italian month", "08 dicembre 2026", "2026-12-08"},
		{"Dutch month", "08 maart 2026", "2026-03-08"},
		{"Polish genitive month", "8 grudnia 2026", "2026-12-08"},
		{"Turkish month", "8 Aralık 2026", "2026-12-08"},
		{"Vietnamese date", "ngày 08 tháng 12 năm 2026", "2026-12-08"},
		{"Taiwan ROC Minguo full", "民國115年12月8日", "2026-12-08"},
		{"Taiwan ROC slash", "民國115/12/08", "2026-12-08"},
		{"Taiwan bare 3-digit CJK", "115年12月8日", "2026-12-08"},
		{"Thai Buddhist Era numeric", "08/12/2569", "2026-12-08"},
		{"Thai Buddhist Era full Thai", "8 ธันวาคม พ.ศ. 2569", "2026-12-08"},
		{"Thai Buddhist Era short month", "08 ธ.ค. 2569", "2026-12-08"},
		{"Thai native digits", "๐๘/๑๒/๒๕๖๙", "2026-12-08"},
		{"Arabic Gregorian month + Arabic-Indic digits", "٠٨ ديسمبر ٢٠٢٦", "2026-12-08"},
		{"Arabic Levantine two-word month", "08 كانون الأول 2026", "2026-12-08"},
		{"Arabic slash YMD", "٢٠٢٦/١٢/٠٨", "2026-12-08"},
		{"Unambiguous US date fallback in DMY", "12/25/2026", "2026-12-25"},
		{"ISO timestamp stripped", "2026-12-08T14:30:00+03:00", "2026-12-08"},
		{"Invalid calendar date preserved raw", "2026-02-30", "2026-02-30"},
	}

	for _, tc := range dmyCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeDMYToISO(tc.input); got != tc.want {
				t.Fatalf("NormalizeDMYToISO(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}

	// US MDY explicit normalizer
	if got := NormalizeMDYToISO("07/08/2026"); got != "2026-07-08" {
		t.Fatalf("NormalizeMDYToISO(07/08/2026) = %q, want 2026-07-08", got)
	}
	if got := NormalizeMDYToISO("25/12/2026"); got != "2026-12-25" {
		t.Fatalf("NormalizeMDYToISO unambiguous DMY fallback = %q, want 2026-12-25", got)
	}
	if got := NormalizeMDYToISO("Dec 8, 2026"); got != "2026-12-08" {
		t.Fatalf("NormalizeMDYToISO word = %q, want 2026-12-08", got)
	}
}

func TestGlobalCurrencyNormalization(t *testing.T) {
	pairs := map[string]string{
		"AR$": "ARS", "$AR": "ARS", "R$": "BRL", "MX$": "MXN", "S/.": "PEN",
		"Fr.": "CHF", "CHF": "CHF", "zł": "PLN", "Kč": "CZK", "₺": "TRY", "TL": "TRY",
		"₽": "RUB", "₴": "UAH", "ر.س": "SAR", "﷼": "SAR", "د.إ": "AED",
		"₪": "ILS", "₦": "NGN", "ZAR": "ZAR", "NZ$": "NZD", "บาท": "THB",
		"Rs.": "INR", "৳": "BDT", "円": "JPY", "원": "KRW",
	}
	for raw, want := range pairs {
		if got := NormalizeCurrency(raw); got != want {
			t.Errorf("NormalizeCurrency(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestDigitsOnlyNormalizer(t *testing.T) {
	cfg := &pipeline.Config{
		Schema: map[string]pipeline.FieldSpec{
			"cuit": {Type: "string", Normalize: []string{"digits_only"}},
			"vat":  {Type: "string", Normalize: []string{"digits_only"}},
		},
	}
	got := Apply(cfg, map[string]any{
		"cuit": "30-71234567-9",
		"vat":  "٣٠٠٠١٢٣٤٥٦٠٠٠٠٣",
	})
	if got["cuit"] != "30712345679" {
		t.Fatalf("expected 30712345679, got %v", got["cuit"])
	}
	if got["vat"] != "300012345600003" {
		t.Fatalf("expected 300012345600003, got %v", got["vat"])
	}
}

func TestForensicAuditLocaleRegressions(t *testing.T) {
	// P0-3: DACH / Swiss dash-cents MUST stay positive, never flip to negative!
	numCases := []struct {
		name     string
		in       string
		eu       bool
		want     float64
		wantFail bool
	}{
		{"German dash-cents", "1.250,-", false, 1250.0, false},
		{"German dash-cents Euro suffix", "1.250,- €", false, 1250.0, false},
		{"German en-dash cents", "1.250,\u2013 €", false, 1250.0, false},
		{"Swiss dot-dash cents", "CHF 1'250.-", false, 1250.0, false},
		{"Bare dash-cents", "250,-", false, 250.0, false},
		{"Negative dash-cents", "-1.250,- €", false, -1250.0, false},
		{"Double negative (-100) stays negative", "(-100.00)", false, -100.0, false},
		{"BiDi RLM + Arabic-Indic + Riyal", "\u200F١٬٢٥٠٫٥٠\u200F ر.س", false, 1250.50, false},
		{"UTF-8 BOM + US number", "\uFEFF1,250.50", false, 1250.50, false},
		{"BiDi embedding + number", "\u202A1,250.50\u202C", false, 1250.50, false},
		{"4-digit EU comma decimal", "1234,567", false, 1234.567, false},
		{"Argentina USD U$S", "U$S 1.250,00", false, 1250.0, false},
		{"South African Rand R space", "R 1 250,00", false, 1250.0, false},
		{"Saudi 2025 Riyal symbol", "⃀ 1,250.50", false, 1250.50, false},
		{"Garbage multi-comma 1,2,3 rejected", "1,2,3", false, 0, true},
		{"Go hex float rejected", "0x1p4", false, 0, true},
		{"Go underscore float rejected", "2026_01", false, 0, true},
		{"Non-currency code R123 rejected", "R123", false, 0, true},
	}
	for _, tc := range numCases {
		t.Run(tc.name, func(t *testing.T) {
			var got float64
			var ok bool
			if tc.eu {
				got, ok = CleanNumberEU(tc.in)
			} else {
				got, ok = CleanNumber(tc.in)
			}
			if tc.wantFail {
				if ok {
					t.Fatalf("expected failure for %q, got %v", tc.in, got)
				}
				return
			}
			if !ok || math.Abs(got-tc.want) > 1e-6 {
				t.Fatalf("CleanNumber(%q) = (%v, %v), want (%v, true)", tc.in, got, ok, tc.want)
			}
		})
	}

	// P0-2/P0-3/P0-4/P0-5/P1-3: BiDi, NFD, trailing dots, CJK weekdays, Korean 2-digit year, Cyrillic/Hebrew/Greek/Thai BE 2-digit
	dateCases := []struct {
		name string
		in   string
		want string
	}{
		{"Arabic BiDi RLM wrapped", "\u200F٠٨ ديسمبر ٢٠٢٦\u200F", "2026-12-08"},
		{"Arabic hamza-less Levantine", "08 كانون الاول 2026", "2026-12-08"},
		{"Arabic hamza-below April", "15 إبريل 2026", "2026-04-15"},
		{"macOS NFD French", "08 de\u0301cembre 2026", "2026-12-08"},
		{"macOS NFD German", "15. Ma\u0308rz 2026", "2026-03-15"},
		{"macOS NFD Portuguese", "8 de marc\u0327o de 2026", "2026-03-08"},
		{"Korean trailing dot", "2026.12.08.", "2026-12-08"},
		{"Korean spaced trailing dot", "2026. 12. 8.", "2026-12-08"},
		{"Austrian/Croatian DMY trailing dot", "08.12.2026.", "2026-12-08"},
		{"Japanese weekday suffix", "2026年12月8日(火)", "2026-12-08"},
		{"Japanese Wareki dot", "R.8.12.8", "2026-12-08"},
		{"Japanese Wareki kanji slash", "令和8/12/8", "2026-12-08"},
		{"Japanese Wareki R-gannen", "R元.5.1", "2019-05-01"},
		{"Korean weekday suffix", "2026년 12월 8일 (화)", "2026-12-08"},
		{"Korean 2-digit Hangul NOT ROC 1937", "26년 12월 8일", "2026-12-08"},
		{"Compact YYYYMMDD", "20261208", "2026-12-08"},
		{"2-digit year 1999 pivot", "31/12/99", "1999-12-31"},
		{"Thai 2-digit BE year", "8 ธ.ค. 69", "2026-12-08"},
		{"Russian Cyrillic + г.", "08 декабря 2026 г.", "2026-12-08"},
		{"Ukrainian Cyrillic + р.", "8 грудня 2026 р.", "2026-12-08"},
		{"Hebrew with b-prefix", "08 בדצמבר 2026", "2026-12-08"},
		{"Greek genitive", "08 Δεκεμβρίου 2026", "2026-12-08"},
		{"Hungarian YMD word", "2026. december 8.", "2026-12-08"},
		{"Named TZ JST stripped", "2026-12-08 14:30:00 JST", "2026-12-08"},
	}
	for _, tc := range dateCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeDMYToISO(tc.in); got != tc.want {
				t.Fatalf("NormalizeDMYToISO(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	// Currency parenthetical & BiDi + NFKC halfwidth katakana + Schema default materialization
	if got := NormalizeCurrency("USD ($)"); got != "USD" {
		t.Fatalf("NormalizeCurrency(USD ($)) = %q, want USD", got)
	}
	if got := NormalizeCurrency("\u200Fر.س\u200F"); got != "SAR" {
		t.Fatalf("NormalizeCurrency(RLM SAR) = %q, want SAR", got)
	}
	if got := NormalizeCurrency("U$S"); got != "USD" {
		t.Fatalf("NormalizeCurrency(U$S) = %q, want USD", got)
	}
	cfg := &pipeline.Config{
		Schema: map[string]pipeline.FieldSpec{
			"name":     {Type: "string", Normalize: []string{"nfkc"}},
			"currency": {Type: "string", Default: "ARS", Normalize: []string{"currency_code"}},
			"amount":   {Type: "number", Normalize: []string{"round2", "number_clean_eu"}},
		},
	}
	got := Apply(cfg, map[string]any{
		"name":   "ｶﾀｶﾅ ﬁle",
		"amount": "1.250",
	})
	if got["name"] != "カタカナ file" {
		t.Fatalf("NFKC halfwidth katakana/ligature failed: got %q", got["name"])
	}
	if got["currency"] != "ARS" {
		t.Fatalf("expected default ARS to materialize, got %v", got["currency"])
	}
	if got["amount"] != 1250.0 {
		t.Fatalf("expected EU number_clean_eu + round2 = 1250.0, got %v", got["amount"])
	}
}
