package normalizer

import (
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
