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
