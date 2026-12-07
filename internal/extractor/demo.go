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
	switch doc.Pipeline {
	case "delivery_orders":
		return d.extractDeliveryOrder(start, doc, hints), nil
	case "expense_receipts":
		return d.extractReceipt(start, doc, hints), nil
	default:
		return d.extractInvoice(start, doc, hints), nil
	}
}

func (d *DemoExtractor) extractDeliveryOrder(start time.Time, doc plugin.RawDocument, hints []plugin.CorrectionHint) plugin.ExtractionResult {
	learned := false
	for _, h := range hints {
		if strings.Contains(strings.ToLower(h.VendorKey), "penang_fast") {
			learned = true
			break
		}
	}
	totalQty := 22.0 // Intentional mismatch: 15 + 10 = 25 vs 22
	conf := 0.71
	if learned {
		totalQty = 25.0
		conf = 0.96
	}
	doNo := "DO-2026-4410"
	if learned {
		doNo = "DO-2026-4411"
	}
	data := map[string]any{
		"vendor_name":   "Penang Fast Logistics Sdn Bhd",
		"do_number":     doNo,
		"po_number":     "PO-88301",
		"delivery_date": time.Now().UTC().Format("2006-01-02"),
		"line_items": []any{
			map[string]any{"description": "Silicon Wafer Tray 200mm", "qty": 15.0, "unit_price": 0.0, "amount": 0.0},
			map[string]any{"description": "Anti-Static Reel Pack", "qty": 10.0, "unit_price": 0.0, "amount": 0.0},
		},
		"total_qty": totalQty,
	}
	return plugin.ExtractionResult{
		Model: "tapis-demo-v1",
		Data:  data,
		Confidences: map[string]float64{
			"vendor_name": 0.98, "do_number": 0.95, "po_number": 0.94,
			"delivery_date": 0.97, "line_items": 0.93, "total_qty": conf,
		},
		BoundingBoxes: map[string]plugin.BoundingBox{
			"vendor_name":   {Page: 1, X: 0.07, Y: 0.08, Width: 0.50, Height: 0.055},
			"do_number":     {Page: 1, X: 0.60, Y: 0.145, Width: 0.34, Height: 0.042},
			"po_number":     {Page: 1, X: 0.60, Y: 0.205, Width: 0.34, Height: 0.042},
			"delivery_date": {Page: 1, X: 0.60, Y: 0.265, Width: 0.34, Height: 0.042},
			"line_items":    {Page: 1, X: 0.06, Y: 0.365, Width: 0.88, Height: 0.21},
			"total_qty":     {Page: 1, X: 0.55, Y: 0.825, Width: 0.39, Height: 0.055},
		},
		MinConfidence: conf,
		TokenCostUSD:  0.0003,
		LatencyMS:     time.Since(start).Milliseconds() + 36,
	}
}

func (d *DemoExtractor) extractReceipt(start time.Time, doc plugin.RawDocument, hints []plugin.CorrectionHint) plugin.ExtractionResult {
	learned := false
	for _, h := range hints {
		if strings.Contains(strings.ToLower(h.VendorKey), "kopi_sentral") {
			learned = true
			break
		}
	}
	taxVal := 0.0
	conf := 0.66
	if learned {
		taxVal = 3.60
		conf = 0.97
	}
	recNo := "RCP-9012"
	if learned {
		recNo = "RCP-9013"
	}
	data := map[string]any{
		"vendor_name":  "Kopi Sentral KL",
		"receipt_no":   recNo,
		"receipt_date": time.Now().UTC().Format("2006-01-02"),
		"currency":     "MYR",
		"subtotal":     60.00,
		"tax":          taxVal,
		"total":        63.60,
	}
	return plugin.ExtractionResult{
		Model: "tapis-demo-v1",
		Data:  data,
		Confidences: map[string]float64{
			"vendor_name": 0.98, "receipt_no": 0.96, "receipt_date": 0.98,
			"currency": 0.99, "subtotal": 0.95, "tax": conf, "total": 0.95,
		},
		BoundingBoxes: map[string]plugin.BoundingBox{
			"vendor_name":  {Page: 1, X: 0.07, Y: 0.08, Width: 0.48, Height: 0.06},
			"receipt_no":   {Page: 1, X: 0.62, Y: 0.14, Width: 0.30, Height: 0.05},
			"receipt_date": {Page: 1, X: 0.62, Y: 0.20, Width: 0.30, Height: 0.05},
			"currency":     {Page: 1, X: 0.62, Y: 0.26, Width: 0.30, Height: 0.05},
			"subtotal":     {Page: 1, X: 0.56, Y: 0.67, Width: 0.37, Height: 0.06},
			"tax":          {Page: 1, X: 0.56, Y: 0.74, Width: 0.37, Height: 0.06},
			"total":        {Page: 1, X: 0.56, Y: 0.82, Width: 0.37, Height: 0.07},
		},
		MinConfidence: conf,
		TokenCostUSD:  0.0002,
		LatencyMS:     time.Since(start).Milliseconds() + 28,
	}
}

func (d *DemoExtractor) extractInvoice(start time.Time, doc plugin.RawDocument, hints []plugin.CorrectionHint) plugin.ExtractionResult {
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
		"vendor_name":  {Page: 1, X: 0.07, Y: 0.08, Width: 0.46, Height: 0.055},
		"invoice_no":   {Page: 1, X: 0.60, Y: 0.145, Width: 0.34, Height: 0.042},
		"invoice_date": {Page: 1, X: 0.60, Y: 0.205, Width: 0.34, Height: 0.042},
		"currency":     {Page: 1, X: 0.60, Y: 0.265, Width: 0.34, Height: 0.042},
		"line_items":   {Page: 1, X: 0.06, Y: 0.365, Width: 0.88, Height: 0.21},
		"subtotal":     {Page: 1, X: 0.55, Y: 0.675, Width: 0.39, Height: 0.048},
		"tax":          {Page: 1, X: 0.55, Y: 0.745, Width: 0.39, Height: 0.048},
		"total":        {Page: 1, X: 0.55, Y: 0.825, Width: 0.39, Height: 0.055},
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
	}
}

// RenderSampleDocumentSVG builds a realistic sample document SVG tailored to each pipeline.
func RenderSampleDocumentSVG(pipelineName, refNo, dateStr string, messyStamp bool) []byte {
	switch pipelineName {
	case "delivery_orders":
		stamp := ""
		if messyStamp {
			stamp = `<g transform="translate(460, 770) rotate(-7)" opacity="0.76">
				<rect x="0" y="0" width="195" height="44" rx="6" fill="none" stroke="#d97706" stroke-width="3"/>
				<text x="97" y="28" text-anchor="middle" fill="#d97706" font-family="monospace" font-size="13" font-weight="bold">CHECK QTY / 点收数量</text>
			</g>`
		}
		return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 1000" width="800" height="1000">
  <rect width="800" height="1000" fill="#ffffff"/>
  <rect x="24" y="24" width="752" height="952" rx="8" fill="#fcfcfd" stroke="#e2e8f0" stroke-width="2"/>
  <text x="60" y="112" fill="#0f172a" font-family="system-ui, sans-serif" font-size="22" font-weight="700">Penang Fast Logistics Sdn Bhd</text>
  <text x="60" y="142" fill="#64748b" font-family="system-ui, sans-serif" font-size="14">Bayan Lepas Free Industrial Zone, 11900 Penang</text>
  <text x="744" y="112" text-anchor="end" fill="#0f172a" font-family="system-ui, sans-serif" font-size="16" font-weight="700">DELIVERY ORDER / NOTA SERAHAN</text>
  <text x="505" y="172" fill="#334155" font-family="monospace" font-size="16">DO Number : %s</text>
  <text x="505" y="232" fill="#334155" font-family="monospace" font-size="16">PO Ref    : PO-88301</text>
  <text x="505" y="292" fill="#334155" font-family="monospace" font-size="16">Date      : %s</text>
  <line x1="56" y1="340" x2="744" y2="340" stroke="#cbd5e1" stroke-width="2"/>
  <rect x="56" y="368" width="688" height="42" fill="#f1f5f9"/>
  <text x="72" y="394" fill="#0f172a" font-family="system-ui, sans-serif" font-size="14" font-weight="700">SKU / PERIHAL BARANG</text>
  <text x="615" y="394" fill="#0f172a" font-family="system-ui, sans-serif" font-size="14" font-weight="700">QTY (CTN)</text>
  <text x="72" y="458" fill="#1e293b" font-family="system-ui, sans-serif" font-size="16">1. Silicon Wafer Tray 200mm</text>
  <text x="640" y="458" fill="#1e293b" font-family="monospace" font-size="16">15</text>
  <line x1="56" y1="482" x2="744" y2="482" stroke="#e2e8f0" stroke-width="1"/>
  <text x="72" y="534" fill="#1e293b" font-family="system-ui, sans-serif" font-size="16">2. Anti-Static Reel Pack</text>
  <text x="640" y="534" fill="#1e293b" font-family="monospace" font-size="16">10</text>
  <line x1="450" y1="806" x2="744" y2="806" stroke="#0f172a" stroke-width="2"/>
  <text x="460" y="862" fill="#0f172a" font-family="system-ui, sans-serif" font-size="22" font-weight="700">TOTAL QTY:</text>
  <text x="640" y="862" fill="#0f172a" font-family="monospace" font-size="22" font-weight="700">25 CTN</text>
  %s
  <text x="60" y="936" fill="#94a3b8" font-family="system-ui, sans-serif" font-size="12">Generated sample Delivery Order for Tapis HITL Review Workbench (tapis.dev)</text>
</svg>`, refNo, dateStr, stamp))
	case "expense_receipts":
		stamp := ""
		if messyStamp {
			stamp = `<g transform="translate(475, 730) rotate(-6)" opacity="0.72">
				<rect x="0" y="0" width="165" height="40" rx="6" fill="none" stroke="#dc2626" stroke-width="3"/>
				<text x="82" y="25" text-anchor="middle" fill="#dc2626" font-family="monospace" font-size="13" font-weight="bold">SST 6% / RESIT</text>
			</g>`
		}
		return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 1000" width="800" height="1000">
  <rect width="800" height="1000" fill="#ffffff"/>
  <rect x="24" y="24" width="752" height="952" rx="8" fill="#fffdf7" stroke="#e2e8f0" stroke-width="2"/>
  <text x="60" y="112" fill="#0f172a" font-family="system-ui, sans-serif" font-size="28" font-weight="700">Kopi Sentral KL</text>
  <text x="60" y="142" fill="#64748b" font-family="system-ui, sans-serif" font-size="14">NU Sentral, Kuala Lumpur, Malaysia</text>
  <text x="505" y="112" fill="#0f172a" font-family="system-ui, sans-serif" font-size="22" font-weight="700">OFFICIAL RECEIPT / RESIT</text>
  <text x="505" y="172" fill="#334155" font-family="monospace" font-size="16">Receipt No: %s</text>
  <text x="505" y="232" fill="#334155" font-family="monospace" font-size="16">Date      : %s</text>
  <text x="505" y="292" fill="#334155" font-family="monospace" font-size="16">Currency  : MYR (RM)</text>
  <line x1="56" y1="340" x2="744" y2="340" stroke="#cbd5e1" stroke-width="2"/>
  <text x="72" y="430" fill="#1e293b" font-family="monospace" font-size="18">Team Client Coffee &amp; Pastries x4 ............... RM 60.00</text>
  <text x="460" y="706" fill="#475569" font-family="system-ui, sans-serif" font-size="18">Subtotal:</text>
  <text x="630" y="706" fill="#0f172a" font-family="monospace" font-size="18">RM 60.00</text>
  <text x="460" y="776" fill="#475569" font-family="system-ui, sans-serif" font-size="18">SST (6%%):</text>
  <text x="642" y="776" fill="#0f172a" font-family="monospace" font-size="18">RM 3.60</text>
  <line x1="450" y1="806" x2="744" y2="806" stroke="#0f172a" stroke-width="2"/>
  <text x="460" y="862" fill="#0f172a" font-family="system-ui, sans-serif" font-size="22" font-weight="700">TOTAL:</text>
  <text x="615" y="862" fill="#0f172a" font-family="monospace" font-size="22" font-weight="700">RM 63.60</text>
  %s
  <text x="60" y="936" fill="#94a3b8" font-family="system-ui, sans-serif" font-size="12">Generated sample Receipt for Tapis HITL Review Workbench (tapis.dev)</text>
</svg>`, refNo, dateStr, stamp))
	default:
		return RenderSampleInvoiceSVG(refNo, dateStr, messyStamp)
	}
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
