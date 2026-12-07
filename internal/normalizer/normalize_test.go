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
