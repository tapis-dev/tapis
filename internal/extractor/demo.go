package extractor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
)

// DemoExtractor provides a zero-API-key experience out of the box so developers
// can immediately test deterministic validation, visual bbox review, and the
// Vendor Correction Flywheel before plugging in a real BYOK vision model.
type DemoExtractor struct{}

func NewDemo() *DemoExtractor {
	return &DemoExtractor{}
}

func (d *DemoExtractor) Name() string { return "demo" }

func (d *DemoExtractor) Extract(_ context.Context, doc plugin.RawDocument, _ map[string]any, hints []plugin.CorrectionHint) (plugin.ExtractionResult, error) {
	start := time.Now()
	lowerName := strings.ToLower(doc.Filename)

	// Determine whether this is a "clean" invoice or a "messy" one with a tax/total discrepancy.
	isClean := strings.Contains(lowerName, "clean") || strings.Contains(lowerName, "ok")

	// Check if the Vendor Correction Flywheel has already learned the tax rule for ABC Trading!
	learnedTaxFix := false
	for _, h := range hints {
		if strings.Contains(strings.ToLower(h.VendorKey), "abc_trading") && (h.Field == "tax" || h.Field == "total") {
			learnedTaxFix = true
			break
		}
	}

	invoiceNo := "INV-2026-0891"
	if strings.Contains(lowerName, "0892") || learnedTaxFix && !strings.Contains(lowerName, "0891") {
		invoiceNo = "INV-2026-0892"
	} else if len(doc.SHA256) >= 4 && !strings.Contains(lowerName, "sample_messy") {
		invoiceNo = fmt.Sprintf("INV-2026-%s", strings.ToUpper(doc.SHA256[:4]))
	}

	taxVal := 0.0
	taxConf := 0.62
	if isClean || learnedTaxFix {
		taxVal = 74.40
		taxConf = 0.96
	}

	totalVal := 1314.40
	if isClean {
		taxVal = 74.40
		taxConf = 0.98
	}

	data := map[string]any{
		"vendor_name":  "ABC Trading Sdn Bhd",
		"invoice_no":   invoiceNo,
		"invoice_date": time.Now().UTC().Format("2006-01-02"),
		"currency":     "MYR",
		"line_items": []any{
			map[string]any{"description": "Industrial Bearing Kit A (10x)", "qty": 10.0, "unit_price": 100.0, "amount": 1000.0},
			map[string]any{"description": "Express Logistics & Handling", "qty": 1.0, "unit_price": 240.0, "amount": 240.0},
		},
		"subtotal": 1240.00,
		"tax":      taxVal,
		"total":    totalVal,
	}

	confidences := map[string]float64{
		"vendor_name":  0.98,
		"invoice_no":   0.95,
		"invoice_date": 0.97,
		"currency":     0.99,
		"line_items":   0.94,
		"subtotal":     0.96,
		"tax":          taxConf,
		"total":        0.95,
	}

	// Normalized bounding boxes aligned with our sample SVG invoice template.
	bboxes := map[string]plugin.BoundingBox{
		"vendor_name":  {Page: 1, X: 0.07, Y: 0.08, Width: 0.48, Height: 0.06},
		"invoice_no":   {Page: 1, X: 0.62, Y: 0.14, Width: 0.30, Height: 0.05},
		"invoice_date": {Page: 1, X: 0.62, Y: 0.20, Width: 0.30, Height: 0.05},
		"currency":     {Page: 1, X: 0.62, Y: 0.26, Width: 0.30, Height: 0.05},
		"line_items":   {Page: 1, X: 0.07, Y: 0.37, Width: 0.86, Height: 0.24},
		"subtotal":     {Page: 1, X: 0.56, Y: 0.67, Width: 0.37, Height: 0.06},
		"tax":          {Page: 1, X: 0.56, Y: 0.74, Width: 0.37, Height: 0.06},
		"total":        {Page: 1, X: 0.56, Y: 0.82, Width: 0.37, Height: 0.07},
	}

	minConf := 1.0
	for _, c := range confidences {
		if c < minConf {
			minConf = c
		}
	}

	return plugin.ExtractionResult{
		Model:         "tapis-demo-v1",
		Data:          data,
		Confidences:   confidences,
		BoundingBoxes: bboxes,
		MinConfidence: minConf,
		TokenCostUSD:  0.0004,
		LatencyMS:     time.Since(start).Milliseconds() + 42,
	}, nil
}

// RenderSampleInvoiceSVG builds a realistic, crisp SVG invoice image whose visual
// layout matches the DemoExtractor bounding boxes so visual HITL highlights align cleanly.
func RenderSampleInvoiceSVG(invoiceNo, dateStr string, messyStamp bool) []byte {
	stamp := ""
	if messyStamp {
		stamp = `<g transform="translate(470, 595) rotate(-8)" opacity="0.72">
			<rect x="0" y="0" width="165" height="44" rx="6" fill="none" stroke="#dc2626" stroke-width="3"/>
			<text x="82" y="28" text-anchor="middle" fill="#dc2626" font-family="monospace" font-size="14" font-weight="bold">STAMPED / SST 6%</text>
		</g>`
	}
	svg := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 1000" width="800" height="1000">
  <rect width="800" height="1000" fill="#ffffff"/>
  <rect x="24" y="24" width="752" height="952" rx="8" fill="#fcfcfd" stroke="#e2e8f0" stroke-width="2"/>
  <text x="60" y="112" fill="#0f172a" font-family="system-ui, sans-serif" font-size="28" font-weight="700">ABC Trading Sdn Bhd</text>
  <text x="60" y="142" fill="#64748b" font-family="system-ui, sans-serif" font-size="14">No. 18, Jalan Industri Perai, 13600 Penang, Malaysia</text>
  <text x="60" y="164" fill="#64748b" font-family="system-ui, sans-serif" font-size="14">SST Reg: W10-2026-32001842  |  Tel: +60 4-390 1188</text>

  <text x="505" y="112" fill="#0f172a" font-family="system-ui, sans-serif" font-size="24" font-weight="700">TAX INVOICE / INVOIS</text>
  <text x="505" y="172" fill="#334155" font-family="monospace" font-size="16">Invoice No: %s</text>
  <text x="505" y="232" fill="#334155" font-family="monospace" font-size="16">Issue Date: %s</text>
  <text x="505" y="292" fill="#334155" font-family="monospace" font-size="16">Currency  : MYR (RM)</text>

  <line x1="56" y1="340" x2="744" y2="340" stroke="#cbd5e1" stroke-width="2"/>
  <rect x="56" y="368" width="688" height="42" fill="#f1f5f9"/>
  <text x="72" y="394" fill="#0f172a" font-family="system-ui, sans-serif" font-size="14" font-weight="700">DESCRIPTION / PERIHAL</text>
  <text x="455" y="394" fill="#0f172a" font-family="system-ui, sans-serif" font-size="14" font-weight="700">QTY</text>
  <text x="530" y="394" fill="#0f172a" font-family="system-ui, sans-serif" font-size="14" font-weight="700">UNIT</text>
  <text x="640" y="394" fill="#0f172a" font-family="system-ui, sans-serif" font-size="14" font-weight="700">AMOUNT</text>

  <text x="72" y="458" fill="#1e293b" font-family="system-ui, sans-serif" font-size="16">1. Industrial Bearing Kit A (10x)</text>
  <text x="462" y="458" fill="#1e293b" font-family="monospace" font-size="16">10</text>
  <text x="528" y="458" fill="#1e293b" font-family="monospace" font-size="16">100.00</text>
  <text x="636" y="458" fill="#1e293b" font-family="monospace" font-size="16">1,000.00</text>
  <line x1="56" y1="482" x2="744" y2="482" stroke="#e2e8f0" stroke-width="1"/>

  <text x="72" y="534" fill="#1e293b" font-family="system-ui, sans-serif" font-size="16">2. Express Logistics &amp; Handling</text>
  <text x="468" y="534" fill="#1e293b" font-family="monospace" font-size="16">1</text>
  <text x="528" y="534" fill="#1e293b" font-family="monospace" font-size="16">240.00</text>
  <text x="654" y="534" fill="#1e293b" font-family="monospace" font-size="16">240.00</text>
  <line x1="56" y1="560" x2="744" y2="560" stroke="#e2e8f0" stroke-width="1"/>

  <text x="460" y="706" fill="#475569" font-family="system-ui, sans-serif" font-size="18">Subtotal:</text>
  <text x="620" y="706" fill="#0f172a" font-family="monospace" font-size="18">RM 1,240.00</text>

  <text x="460" y="776" fill="#475569" font-family="system-ui, sans-serif" font-size="18">SST (6%%):</text>
  <text x="642" y="776" fill="#0f172a" font-family="monospace" font-size="18">RM 74.40</text>

  <line x1="450" y1="806" x2="744" y2="806" stroke="#0f172a" stroke-width="2"/>
  <text x="460" y="862" fill="#0f172a" font-family="system-ui, sans-serif" font-size="22" font-weight="700">TOTAL:</text>
  <text x="598" y="862" fill="#0f172a" font-family="monospace" font-size="22" font-weight="700">RM 1,314.40</text>
  %s
  <text x="60" y="936" fill="#94a3b8" font-family="system-ui, sans-serif" font-size="12">Generated sample document for Tapis HITL Review Workbench (tapis.dev)</text>
</svg>`, invoiceNo, dateStr, stamp)
	return []byte(svg)
}
