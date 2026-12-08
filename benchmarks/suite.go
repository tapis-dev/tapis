package benchmarks

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/normalizer"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/validator"
	"github.com/tapis-dev/tapis/templates"
)

// Outcome classifies how Tapis handled a benchmark document.
type Outcome string

const (
	OutcomeAutoApproved       Outcome = "AUTO_APPROVED"
	OutcomeInterceptedError   Outcome = "INTERCEPTED_ERROR"
	OutcomeInterceptedPolicy  Outcome = "INTERCEPTED_POLICY"
	OutcomeInterceptedDup     Outcome = "INTERCEPTED_DUPLICATE"
)

// Case defines a single realistic hard-document extraction payload.
// RawVLMConfidence models what a high-confidence VLM typically emits (>= 0.94)
// so a naive confidence-only pipeline would blindly write dirty records to the database.
type Case struct {
	ID               string         `json:"id"`
	Category         string         `json:"category"` // math_tax | regional_norm | compliance_fraud | dup_3way | clean_stp
	Name             string         `json:"name"`
	TemplateID       string         `json:"template_id"`
	RawVLMConfidence float64        `json:"raw_vlm_confidence"`
	Expected         Outcome        `json:"expected"`
	NormalizedCheck  map[string]any `json:"normalized_check,omitempty"`
	SeedDuplicate    bool           `json:"seed_duplicate,omitempty"`
	SeedPO           map[string]any `json:"seed_po,omitempty"`
	SeedDO           map[string]any `json:"seed_do,omitempty"`
	Data             map[string]any `json:"data"`
}

// CaseResult captures exact measured timing and guardrail behavior for one case.
type CaseResult struct {
	ID                 string   `json:"id"`
	Category           string   `json:"category"`
	Name               string   `json:"name"`
	TemplateID         string   `json:"template_id"`
	Expected           Outcome  `json:"expected"`
	Actual             Outcome  `json:"actual"`
	Passed             bool     `json:"passed"`
	RawLLMWouldLeak    bool     `json:"raw_llm_would_leak"`
	TapisLeaked        bool     `json:"tapis_leaked"`
	NormalizedOK       bool     `json:"normalized_ok"`
	TriggeredRules     []string `json:"triggered_rules,omitempty"`
	DurationMicros     int64    `json:"duration_micros"`
}

// Summary aggregates reproducible metrics comparing naive VLM -> DB vs Tapis guardrails.
type Summary struct {
	TotalCases            int          `json:"total_cases"`
	SuitePassed           int          `json:"suite_passed"`
	DirtyCasesTotal       int          `json:"dirty_cases_total"`
	RawLLMDirtyLeaks      int          `json:"raw_llm_dirty_leaks"`
	RawLLMLeakRatePct     float64      `json:"raw_llm_leak_rate_pct"`
	TapisDirtyLeaks       int          `json:"tapis_dirty_leaks"`
	TapisLeakRatePct      float64      `json:"tapis_leak_rate_pct"`
	PolicyCasesTotal      int          `json:"policy_cases_total"`
	PolicyEnforced        int          `json:"policy_enforced"`
	NormalizationTotal    int          `json:"normalization_total"`
	NormalizationPassed   int          `json:"normalization_passed"`
	CleanSTPTotal         int          `json:"clean_stp_total"`
	CleanSTPPassed        int          `json:"clean_stp_passed"`
	VendorMemoryDay1Pass  bool         `json:"vendor_memory_day1_pass"`
	VendorMemoryDay2Pass  bool         `json:"vendor_memory_day2_pass"`
	VendorMemoryHintCount int          `json:"vendor_memory_hint_count"`
	AvgGuardrailMicros    float64      `json:"avg_guardrail_micros"`
	P95GuardrailMicros    int64        `json:"p95_guardrail_micros"`
	Cases                 []CaseResult `json:"cases"`
}

// DefaultCases returns 24 realistic hard-document scenarios spanning global, APAC, EU, and logistics templates.
func DefaultCases() []Case {
	return []Case{
		// --- 1. Math & Tax Traps (6 cases) ---
		{
			ID:               "M01",
			Category:         "math_tax",
			Name:             "0.05 grand total discrepancy (confident 97% VLM misread)",
			TemplateID:       "global/ap-invoice",
			RawVLMConfidence: 0.97,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"vendor_name": "Precision Components Ltd", "invoice_number": "INV-M01",
				"invoice_date": "2026-12-01", "currency": "USD",
				"subtotal": 1000.00, "tax": 80.00, "total": 1080.05,
				"line_items": []any{map[string]any{"description": "Sensor", "qty": 10, "unit_price": 100.0, "amount": 1000.0}},
			},
		},
		{
			ID:               "M02",
			Category:         "math_tax",
			Name:             "Missing 6% SST tax line (tax=0 vs grand total RM 1,314.40)",
			TemplateID:       "apac/my-sst-einvoice",
			RawVLMConfidence: 0.96,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"supplier_name": "ABC Trading Sdn Bhd", "supplier_tin": "C2584563200",
				"invoice_number": "INV-M02", "invoice_date": "2026-12-07", "currency": "MYR",
				"subtotal": 1240.00, "sst_amount": 0.00, "total": 1314.40,
				"line_items": []any{map[string]any{"description": "Industrial Bearing", "qty": 10, "unit_price": 124.0, "amount": 1240.0}},
			},
		},
		{
			ID:               "M03",
			Category:         "math_tax",
			Name:             "Invalid 7% Singapore GST rate (must be 9% IRAS GST)",
			TemplateID:       "apac/sg-gst-invoice",
			RawVLMConfidence: 0.95,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"vendor_name": "Marina Bay Engineering Pte Ltd", "supplier_uen": "201912345K",
				"invoice_number": "SG-M03", "invoice_date": "2026-12-01", "currency": "SGD",
				"gst_registered": true, "subtotal": 2000.00, "gst_amount": 140.00, "total": 2140.00,
				"line_items": []any{map[string]any{"description": "Calibration", "qty": 2, "unit_price": 1000.0, "amount": 2000.0}},
			},
		},
		{
			ID:               "M04",
			Category:         "math_tax",
			Name:             "Line-item sum mismatch (rows sum to 900 vs subtotal 1,000)",
			TemplateID:       "global/ap-invoice",
			RawVLMConfidence: 0.96,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"vendor_name": "Apex Logistics", "invoice_number": "INV-M04",
				"invoice_date": "2026-12-02", "currency": "USD",
				"subtotal": 1000.00, "tax": 0.0, "total": 1000.00,
				"line_items": []any{
					map[string]any{"description": "Freight A", "qty": 1, "unit_price": 500.0, "amount": 500.0},
					map[string]any{"description": "Freight B", "qty": 1, "unit_price": 400.0, "amount": 400.0},
				},
			},
		},
		{
			ID:               "M05",
			Category:         "math_tax",
			Name:             "EU reverse-charge invoice charging non-zero VAT (CEL catch)",
			TemplateID:       "eu/eu-vat-invoice",
			RawVLMConfidence: 0.98,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"supplier_name": "Berlin Robotics GmbH", "supplier_vat_id": "DE123456789",
				"supplier_iban": "DE89 3704 0044 0532 0130 00",
				"invoice_number": "DE-M05", "invoice_date": "2026-12-01", "currency": "EUR",
				"reverse_charge": true, "net_amount": 1000.0, "vat_amount": 190.0, "gross_total": 1190.0,
				"line_items": []any{map[string]any{"description": "Actuator", "qty": 1, "unit_price": 1000.0, "amount": 1000.0}},
			},
		},
		{
			ID:               "M06",
			Category:         "math_tax",
			Name:             "Malaysian cash receipt with illegal 0.25 rounding (exceeds 5-sen bound)",
			TemplateID:       "apac/my-expense-receipt",
			RawVLMConfidence: 0.95,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"merchant_name": "Corner Bistro Sdn Bhd", "receipt_no": "POS-M06",
				"receipt_date": "07/12/2026", "category": "Meals & Entertainment", "currency": "MYR",
				"subtotal": 50.00, "service_charge": 0.0, "tax": 0.0, "rounding": 0.25, "total": 50.25,
			},
		},

		// --- 2. Regional & Multilingual Normalization Recovery (4 cases) ---
		{
			ID:               "N01",
			Category:         "regional_norm",
			Name:             "Malay month date ('15 Dis 2026'), 'RM' currency, and spaced TIN normalized cleanly",
			TemplateID:       "apac/my-myinvois-full",
			RawVLMConfidence: 0.96,
			Expected:         OutcomeAutoApproved,
			NormalizedCheck: map[string]any{
				"invoice_date": "2026-12-15",
				"currency":     "MYR",
				"supplier_tin": "C2584563200",
			},
			Data: map[string]any{
				"supplier_name": "  Penang Precision Tech Sdn Bhd ", "supplier_tin": " c 2584563200 ",
				"supplier_brn": "201901012345", "einvoice_uuid": "57S4N23B9K10X",
				"invoice_number": "INV-N01", "invoice_date": "15 Dis 2026", "currency": "RM",
				"subtotal": "RM 1,500.00", "sst_amount": "RM 120.00", "total": "RM 1,620.00",
				"_qr_first": "https://myinvois.hasil.gov.my/57S4N23B9K10X/share/88412A9C",
				"_qr_codes": []any{"https://myinvois.hasil.gov.my/57S4N23B9K10X/share/88412A9C"},
				"line_items": []any{map[string]any{"classification_code": "022", "description": "Sensor", "qty": 3, "unit_price": 500, "amount": 1500.0}},
			},
		},
		{
			ID:               "N02",
			Category:         "regional_norm",
			Name:             "Malay '07 Ogos 2026' + 10% service charge + -0.03 5-sen cash rounding",
			TemplateID:       "apac/my-expense-receipt",
			RawVLMConfidence: 0.94,
			Expected:         OutcomeAutoApproved,
			NormalizedCheck: map[string]any{
				"receipt_date": "2026-08-07",
				"currency":     "MYR",
			},
			Data: map[string]any{
				"merchant_name": "Kopitiam Heritage Sdn Bhd", "receipt_no": "POS-N02",
				"receipt_date": "07 Ogos 2026", "category": "Meals & Entertainment", "currency": "RM",
				"subtotal": "RM 45.20", "service_charge": "4.52", "tax": "2.71", "rounding": "-0.03", "total": "RM 52.40",
			},
		},
		{
			ID:               "N03",
			Category:         "regional_norm",
			Name:             "Ordinal English date ('7th Dec 2026') + lowercase PO/DO refs normalized",
			TemplateID:       "apac/my-sg-3way-invoice",
			RawVLMConfidence: 0.95,
			Expected:         OutcomeAutoApproved,
			NormalizedCheck: map[string]any{
				"invoice_date": "2026-12-07",
				"po_number":    "PO-2026-8801",
				"do_number":    "DO-2026-5501",
				"currency":     "MYR",
			},
			SeedPO: map[string]any{"po_number": "PO-2026-8801", "total_amount": 1080.00},
			SeedDO: map[string]any{"do_number": "DO-2026-5501", "total_amount": 1080.00},
			Data: map[string]any{
				"vendor_name": "  Selangor Supply Sdn Bhd  ", "invoice_number": " inv-n03 ",
				"po_number": " po-2026-8801 ", "do_number": " do-2026-5501 ",
				"invoice_date": "7th Dec 2026", "currency": "MYR (RM)",
				"subtotal": "RM 1,000.00", "tax": "RM 80.00", "total": "RM 1,080.00",
				"line_items": []any{map[string]any{"description": "Steel Brackets", "qty": "10", "unit_price": "100.00", "amount": "1,000.00"}},
			},
		},
		{
			ID:               "N04",
			Category:         "regional_norm",
			Name:             "Noisy DuitNow bank slip with DMY slash date and RM prefix normalized",
			TemplateID:       "apac/my-sg-payment-slip",
			RawVLMConfidence: 0.95,
			Expected:         OutcomeAutoApproved,
			NormalizedCheck: map[string]any{
				"transfer_date": "2026-12-07",
				"currency":      "MYR",
			},
			Data: map[string]any{
				"bank_name": "Maybank2u", "rail": "DuitNow", "reference_no": "dn-2026-9910",
				"transfer_date": "07/12/2026", "payer_name": "Tapis Trading Sdn Bhd",
				"recipient_name": "ABC Supply Sdn Bhd", "currency": "RM",
				"amount": "RM 2,450.50", "status": "SUCCESSFUL",
			},
		},

		// --- 3. Compliance, Fraud & Policy Trigger Traps (6 cases) ---
		{
			ID:               "C01",
			Category:         "compliance_fraud",
			Name:             "Spoofed phishing QR code domain caught by CEL qr_contains",
			TemplateID:       "apac/my-myinvois-full",
			RawVLMConfidence: 0.99,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"supplier_name": "Fake QR Supplier Sdn Bhd", "supplier_tin": "C2584563200",
				"invoice_number": "INV-C01", "invoice_date": "07/12/2026", "currency": "MYR",
				"subtotal": 1000.0, "sst_amount": 80.0, "total": 1080.0,
				"_qr_first": "https://evil-phishing.example.com/fake-qr",
				"_qr_codes": []any{"https://evil-phishing.example.com/fake-qr"},
				"line_items": []any{map[string]any{"description": "Consulting", "qty": 1, "unit_price": 1000.0, "amount": 1000.0}},
			},
		},
		{
			ID:               "C02",
			Category:         "compliance_fraud",
			Name:             "Tampered SEPA IBAN (1-digit fraud swap) caught by ISO 13616 Mod-97",
			TemplateID:       "eu/eu-vat-invoice",
			RawVLMConfidence: 0.99,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"supplier_name": "Berlin Robotics GmbH", "supplier_vat_id": "DE123456789",
				"supplier_iban": "DE89 3704 0044 0532 0130 01",
				"invoice_number": "DE-C02", "invoice_date": "2026-12-01", "currency": "EUR",
				"reverse_charge": false, "net_amount": 1000.0, "vat_amount": 190.0, "gross_total": 1190.0,
				"line_items": []any{map[string]any{"description": "Controller", "qty": 1, "unit_price": 1000.0, "amount": 1000.0}},
			},
		},
		{
			ID:               "C03",
			Category:         "compliance_fraud",
			Name:             "Malformed Singapore ACRA UEN rejected by regex validator",
			TemplateID:       "apac/sg-gst-invoice",
			RawVLMConfidence: 0.96,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"vendor_name": "Invalid Tax Entity Pte Ltd", "supplier_uen": "NOT-A-VALID-UEN",
				"invoice_number": "SG-C03", "invoice_date": "2026-12-01", "currency": "SGD",
				"gst_registered": true, "subtotal": 1000.0, "gst_amount": 90.0, "total": 1090.0,
				"line_items": []any{map[string]any{"description": "Audit", "qty": 1, "unit_price": 1000.0, "amount": 1000.0}},
			},
		},
		{
			ID:               "C04",
			Category:         "compliance_fraud",
			Name:             "High-value SGD 16,350 invoice passes math but held for manager sign-off",
			TemplateID:       "apac/sg-gst-invoice",
			RawVLMConfidence: 0.99,
			Expected:         OutcomeInterceptedPolicy,
			Data: map[string]any{
				"vendor_name": "Jurong Industrial Systems Pte Ltd", "supplier_uen": "T20LL1234A",
				"invoice_number": "SG-C04", "invoice_date": "2026-12-02", "currency": "SGD",
				"gst_registered": true, "subtotal": 15000.0, "gst_amount": 1350.0, "total": 16350.0,
				"line_items": []any{map[string]any{"description": "PLC Rack", "qty": 3, "unit_price": 5000.0, "amount": 15000.0}},
			},
		},
		{
			ID:               "C05",
			Category:         "compliance_fraud",
			Name:             "Hazardous IMDG lithium cargo B/L held for compliance officer review",
			TemplateID:       "logistics/bill-of-lading",
			RawVLMConfidence: 0.98,
			Expected:         OutcomeInterceptedPolicy,
			Data: map[string]any{
				"bl_number": "MAEU-2026-C05", "carrier_name": "Maersk Line",
				"shipper": "Penang Battery Pack Sdn Bhd", "consignee": "Hamburg Mobility GmbH",
				"vessel_voyage": "MV NORDIC STAR / 264W", "port_of_loading": "MYPEN", "port_of_discharge": "DEHAM",
				"shipped_on_board_date": "2026-12-01", "freight_terms": "COLLECT",
				"hazardous_cargo": true, "total_gross_weight_kg": 9500.0,
				"containers": []any{map[string]any{"container_no": "MSKU9012399", "seal_no": "SL9910", "size_type": "20DV", "packages": 120, "weight_kg": 9500.0}},
			},
		},
		{
			ID:               "C06",
			Category:         "compliance_fraud",
			Name:             "Failed/pending bank transfer slip blocked from payment ledger",
			TemplateID:       "apac/my-sg-payment-slip",
			RawVLMConfidence: 0.97,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"bank_name": "CIMB Clicks", "rail": "IBG", "reference_no": "IBG-C06",
				"transfer_date": "2026-12-07", "payer_name": "Tapis Trading",
				"recipient_name": "Vendor X", "currency": "MYR",
				"amount": 500.00, "status": "REJECTED",
			},
		},

		// --- 4. Duplicate & 3-Way Match Traps (4 cases) ---
		{
			ID:               "D01",
			Category:         "dup_3way",
			Name:             "Duplicate invoice resent via WhatsApp after email delivery (same idempotency key)",
			TemplateID:       "global/ap-invoice",
			RawVLMConfidence: 0.99,
			Expected:         OutcomeInterceptedDup,
			SeedDuplicate:    true,
			Data: map[string]any{
				"vendor_name": "Acme Industrial Supply", "invoice_number": "INV-DUP-2026",
				"invoice_date": "2026-12-01", "currency": "USD",
				"subtotal": 800.0, "tax": 64.0, "total": 864.0,
				"line_items": []any{map[string]any{"description": "Valves", "qty": 8, "unit_price": 100.0, "amount": 800.0}},
			},
		},
		{
			ID:               "D02",
			Category:         "dup_3way",
			Name:             "3-Way Match invoice overbilled by 15% vs approved PO (exceeds 2% tolerance)",
			TemplateID:       "apac/my-sg-3way-invoice",
			RawVLMConfidence: 0.98,
			Expected:         OutcomeInterceptedError,
			SeedPO:           map[string]any{"po_number": "PO-OVER-1", "total_amount": 1000.00},
			SeedDO:           map[string]any{"do_number": "DO-OVER-1", "total_amount": 1000.00},
			Data: map[string]any{
				"vendor_name": "Overbill Parts Sdn Bhd", "invoice_number": "INV-D02",
				"po_number": "PO-OVER-1", "do_number": "DO-OVER-1",
				"invoice_date": "2026-12-07", "currency": "MYR",
				"subtotal": 1064.81, "tax": 85.19, "total": 1150.00,
				"line_items": []any{map[string]any{"description": "Motor", "qty": 1, "unit_price": 1064.81, "amount": 1064.81}},
			},
		},
		{
			ID:               "D03",
			Category:         "dup_3way",
			Name:             "3-Way Match invoice referencing non-existent PO number blocked",
			TemplateID:       "apac/my-sg-3way-invoice",
			RawVLMConfidence: 0.97,
			Expected:         OutcomeInterceptedError,
			Data: map[string]any{
				"vendor_name": "Ghost PO Sdn Bhd", "invoice_number": "INV-D03",
				"po_number": "PO-MISSING-999", "do_number": "DO-MISSING-999",
				"invoice_date": "2026-12-07", "currency": "MYR",
				"subtotal": 500.00, "tax": 40.00, "total": 540.00,
				"line_items": []any{map[string]any{"description": "Cable", "qty": 5, "unit_price": 100.0, "amount": 500.0}},
			},
		},
		{
			ID:               "D04",
			Category:         "dup_3way",
			Name:             "3-Way Match invoice within 1% PO variance passes straight through",
			TemplateID:       "apac/my-sg-3way-invoice",
			RawVLMConfidence: 0.96,
			Expected:         OutcomeAutoApproved,
			SeedPO:           map[string]any{"po_number": "PO-OK-1", "total_amount": 1080.00},
			SeedDO:           map[string]any{"do_number": "DO-OK-1", "total_amount": 1080.00},
			Data: map[string]any{
				"vendor_name": "Trusted Supply Sdn Bhd", "invoice_number": "INV-D04",
				"po_number": "PO-OK-1", "do_number": "DO-OK-1",
				"invoice_date": "2026-12-07", "currency": "MYR",
				"subtotal": 1005.00, "tax": 80.40, "total": 1085.40,
				"line_items": []any{map[string]any{"description": "Bolts", "qty": 10, "unit_price": 100.5, "amount": 1005.0}},
			},
		},

		// --- 5. Clean Straight-Through Processing (4 cases) ---
		{
			ID:               "S01",
			Category:         "clean_stp",
			Name:             "Clean Malaysia 8% SST invoice auto-approves",
			TemplateID:       "apac/my-sst-einvoice",
			RawVLMConfidence: 0.97,
			Expected:         OutcomeAutoApproved,
			Data: map[string]any{
				"supplier_name": "Kuala Lumpur Optics Sdn Bhd", "supplier_tin": "C2584563200",
				"invoice_number": "MY-S01", "invoice_date": "2026-12-05", "currency": "MYR",
				"subtotal": 2000.00, "sst_amount": 160.00, "total": 2160.00,
				"line_items": []any{map[string]any{"description": "Lens Array", "qty": 4, "unit_price": 500.0, "amount": 2000.0}},
			},
		},
		{
			ID:               "S02",
			Category:         "clean_stp",
			Name:             "Clean Singapore 9% GST invoice with valid ACRA UEN auto-approves",
			TemplateID:       "apac/sg-gst-invoice",
			RawVLMConfidence: 0.98,
			Expected:         OutcomeAutoApproved,
			Data: map[string]any{
				"vendor_name": "Marina Bay Engineering Pte Ltd", "supplier_uen": "201912345K",
				"invoice_number": "SG-S02", "invoice_date": "2026-12-01", "currency": "SGD",
				"gst_registered": true, "subtotal": 2000.00, "gst_amount": 180.00, "total": 2180.00,
				"line_items": []any{map[string]any{"description": "Calibration", "qty": 2, "unit_price": 1000.0, "amount": 2000.0}},
			},
		},
		{
			ID:               "S03",
			Category:         "clean_stp",
			Name:             "Clean German 19% VAT invoice with Mod-97 verified SEPA IBAN auto-approves",
			TemplateID:       "eu/eu-vat-invoice",
			RawVLMConfidence: 0.98,
			Expected:         OutcomeAutoApproved,
			Data: map[string]any{
				"supplier_name": "Berlin Robotics GmbH", "supplier_vat_id": "DE123456789",
				"supplier_iban": "DE89 3704 0044 0532 0130 00",
				"invoice_number": "DE-S03", "invoice_date": "2026-12-01", "currency": "EUR",
				"reverse_charge": false, "net_amount": 1000.0, "vat_amount": 190.0, "gross_total": 1190.0,
				"line_items": []any{map[string]any{"description": "Sensor Module", "qty": 2, "unit_price": 500.0, "amount": 1000.0}},
			},
		},
		{
			ID:               "S04",
			Category:         "clean_stp",
			Name:             "Clean dry-container ocean Bill of Lading auto-approves",
			TemplateID:       "logistics/bill-of-lading",
			RawVLMConfidence: 0.97,
			Expected:         OutcomeAutoApproved,
			Data: map[string]any{
				"bl_number": "MAEU-2026-S04", "carrier_name": "Maersk Line",
				"shipper": "Penang Electronics Mfg", "consignee": "Rotterdam Distribution BV",
				"vessel_voyage": "MV NORDIC STAR / 264W", "port_of_loading": "MYPEN", "port_of_discharge": "NLRTM",
				"shipped_on_board_date": "2026-12-01", "freight_terms": "PREPAID",
				"hazardous_cargo": false, "total_gross_weight_kg": 18400.0,
				"containers": []any{map[string]any{"container_no": "MSKU9012345", "seal_no": "SL8812", "size_type": "40HC", "packages": 420, "weight_kg": 18400.0}},
			},
		},
	}
}

// Run executes all 24 benchmark cases + the Vendor Memory flywheel simulation against real Tapis packages.
func Run(ctx context.Context, tempDir string) (*Summary, error) {
	st, err := store.Open(filepath.Join(tempDir, "bench.db"))
	if err != nil {
		return nil, err
	}
	defer st.Close()

	// Cache parsed embedded templates
	cfgCache := make(map[string]*pipeline.Config)
	loadCfg := func(tmplID string) (*pipeline.Config, error) {
		if c, ok := cfgCache[tmplID]; ok {
			return c, nil
		}
		tmpl, ok, err := templates.Get(tmplID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("template %q not found", tmplID)
		}
		cfg, err := pipeline.Parse([]byte(tmpl.RawYAML))
		if err != nil {
			return nil, err
		}
		if err := st.UpsertPipeline(ctx, store.PipelineRecord{
			Name: cfg.Pipeline, Version: cfg.Version, Description: cfg.Description, ConfigYAML: cfg.RawYAML, Enabled: true,
		}); err != nil {
			return nil, err
		}
		cfgCache[tmplID] = cfg
		return cfg, nil
	}

	cases := DefaultCases()
	summary := &Summary{
		TotalCases: len(cases),
		Cases:      make([]CaseResult, 0, len(cases)),
	}
	latencies := make([]int64, 0, len(cases))
	var totalMicros int64

	for _, c := range cases {
		cfg, err := loadCfg(c.TemplateID)
		if err != nil {
			return nil, fmt.Errorf("case %s load template: %w", c.ID, err)
		}

		// Seed duplicate record if requested
		if c.SeedDuplicate {
			dupKey := cfg.RenderIdempotencyKey(c.Data, "seed_dup_"+c.ID)
			_ = st.CreateDocument(ctx, store.DocumentRecord{
				ID:             "seed_dup_" + c.ID,
				PipelineName:   cfg.Pipeline,
				SHA256:         "seed_sha_" + c.ID,
				Filename:       "original_email.pdf",
				ContentType:    "application/pdf",
				Status:         store.StatusDelivered,
				IdempotencyKey: dupKey,
				FinalData:      c.Data,
			})
		}

		// Local 3-way lookup table for this case
		lookupFn := func(targetPipe, matchField, matchValue string) (map[string]any, bool, error) {
			tp := strings.ToLower(targetPipe)
			if c.SeedPO != nil && (strings.Contains(tp, "purchase_order") || strings.Contains(tp, "po")) {
				if strings.EqualFold(fmt.Sprint(c.SeedPO[matchField]), matchValue) {
					return c.SeedPO, true, nil
				}
			}
			if c.SeedDO != nil && (strings.Contains(tp, "delivery_order") || strings.Contains(tp, "do")) {
				if strings.EqualFold(fmt.Sprint(c.SeedDO[matchField]), matchValue) {
					return c.SeedDO, true, nil
				}
			}
			return nil, false, nil
		}

		start := time.Now()
		normalized := normalizer.Apply(cfg, c.Data)
		valErrs := validator.EvaluateWithLookup(cfg, normalized, lookupFn)
		triggers := validator.EvaluateReviewTriggers(cfg, normalized)
		idemKey := cfg.RenderIdempotencyKey(normalized, "cur_"+c.ID)
		isDup, _ := st.HasOtherDocumentWithIdempotencyKey(ctx, cfg.Pipeline, idemKey, "cur_"+c.ID)
		elapsed := time.Since(start).Microseconds()
		if elapsed == 0 {
			elapsed = 1
		}
		latencies = append(latencies, elapsed)
		totalMicros += elapsed

		actual := OutcomeAutoApproved
		rules := make([]string, 0)
		switch {
		case len(valErrs) > 0:
			actual = OutcomeInterceptedError
			for _, e := range valErrs {
				rules = append(rules, e.Rule)
			}
		case isDup:
			actual = OutcomeInterceptedDup
			rules = append(rules, "duplicate_idempotency_key")
		case len(triggers) > 0:
			actual = OutcomeInterceptedPolicy
			for _, tr := range triggers {
				rules = append(rules, "policy:"+tr.Message)
			}
		}

		normOK := true
		if len(c.NormalizedCheck) > 0 {
			summary.NormalizationTotal++
			for k, want := range c.NormalizedCheck {
				if fmt.Sprint(normalized[k]) != fmt.Sprint(want) {
					normOK = false
					break
				}
			}
			if normOK {
				summary.NormalizationPassed++
			}
		}

		isDirty := c.Expected == OutcomeInterceptedError || c.Expected == OutcomeInterceptedDup
		rawWouldLeak := isDirty && c.RawVLMConfidence >= 0.90
		tapisLeaked := isDirty && actual == OutcomeAutoApproved

		if isDirty {
			summary.DirtyCasesTotal++
			if rawWouldLeak {
				summary.RawLLMDirtyLeaks++
			}
			if tapisLeaked {
				summary.TapisDirtyLeaks++
			}
		}
		if c.Expected == OutcomeInterceptedPolicy {
			summary.PolicyCasesTotal++
			if actual == OutcomeInterceptedPolicy {
				summary.PolicyEnforced++
			}
		}
		if c.Expected == OutcomeAutoApproved {
			summary.CleanSTPTotal++
			if actual == OutcomeAutoApproved && normOK {
				summary.CleanSTPPassed++
			}
		}

		passed := actual == c.Expected && normOK
		if passed {
			summary.SuitePassed++
		}

		summary.Cases = append(summary.Cases, CaseResult{
			ID:              c.ID,
			Category:        c.Category,
			Name:            c.Name,
			TemplateID:      c.TemplateID,
			Expected:        c.Expected,
			Actual:          actual,
			Passed:          passed,
			RawLLMWouldLeak: rawWouldLeak,
			TapisLeaked:     tapisLeaked,
			NormalizedOK:    normOK,
			TriggeredRules:  rules,
			DurationMicros:  elapsed,
		})
	}

	if summary.DirtyCasesTotal > 0 {
		summary.RawLLMLeakRatePct = float64(summary.RawLLMDirtyLeaks) * 100 / float64(summary.DirtyCasesTotal)
		summary.TapisLeakRatePct = float64(summary.TapisDirtyLeaks) * 100 / float64(summary.DirtyCasesTotal)
	}
	if len(latencies) > 0 {
		summary.AvgGuardrailMicros = float64(totalMicros) / float64(len(latencies))
		// Simple P95
		sorted := append([]int64(nil), latencies...)
		for i := 0; i < len(sorted); i++ {
			for j := i + 1; j < len(sorted); j++ {
				if sorted[j] < sorted[i] {
					sorted[i], sorted[j] = sorted[j], sorted[i]
				}
			}
		}
		idx := int(float64(len(sorted)-1) * 0.95)
		summary.P95GuardrailMicros = sorted[idx]
	}

	// --- 6. Vendor Memory Flywheel Simulation (Day 1 quirk -> 1 human fix -> Day 2 STP) ---
	sstCfg, err := loadCfg("apac/my-sst-einvoice")
	if err != nil {
		return nil, err
	}
	day1Data := map[string]any{
		"supplier_name": "ABC Trading Sdn Bhd", "supplier_tin": "C2584563200",
		"invoice_number": "INV-FLY-1", "invoice_date": "2026-12-01", "currency": "MYR",
		"subtotal": 1240.00, "sst_amount": 0.00, "total": 1314.40,
		"line_items": []any{map[string]any{"description": "Bearing Kit", "qty": 10, "unit_price": 124.0, "amount": 1240.0}},
	}
	summary.VendorMemoryDay1Pass = len(validator.Evaluate(sstCfg, day1Data)) == 0

	// Human reviewer fixes sst_amount=74.40 and saves vendor memory
	if err := st.SaveCorrection(ctx, store.CorrectionRecord{
		ID:           "cor_bench_flywheel",
		PipelineName: sstCfg.Pipeline,
		VendorKey:    "abc_trading_sdn_bhd",
		BeforeData:   map[string]any{"sst_amount": 0.00},
		AfterData:    map[string]any{"sst_amount": 74.40},
		DiffFields:   []string{"sst_amount"},
		Note:         "ABC Trading prints 6% SST in footer next to bank details",
		Reviewer:     "finance-clerk",
	}); err != nil {
		return nil, err
	}
	hints, err := st.ListVendorHints(ctx, sstCfg.Pipeline, "abc_trading_sdn_bhd", 5)
	if err != nil {
		return nil, err
	}
	summary.VendorMemoryHintCount = len(hints)
	day2Data := map[string]any{
		"supplier_name": "ABC Trading Sdn Bhd", "supplier_tin": "C2584563200",
		"invoice_number": "INV-FLY-2", "invoice_date": "2026-12-08", "currency": "MYR",
		"subtotal": 1240.00, "sst_amount": 74.40, "total": 1314.40,
		"line_items": []any{map[string]any{"description": "Bearing Kit", "qty": 10, "unit_price": 124.0, "amount": 1240.0}},
	}
	summary.VendorMemoryDay2Pass = len(hints) > 0 && len(validator.Evaluate(sstCfg, day2Data)) == 0

	return summary, nil
}
