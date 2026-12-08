package extractor

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/plugin"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

func buildTestZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestDocBridgeXLSX(t *testing.T) {
	xlsxBytes := buildTestZip(t, map[string]string{
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>Item Code</t></si>
  <si><t>Description</t></si>
  <si><t>Amount</t></si>
  <si><t>ME-101</t></si>
  <si><t>Chilled Water Piping</t></si>
</sst>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="BOQ Summary" sheetId="1" r:id="rId1"/></sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
</Relationships>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
      <c r="C1" t="s"><v>2</v></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>3</v></c>
      <c r="B2" t="s"><v>4</v></c>
      <c r="C2"><v>120000.50</v></c>
    </row>
  </sheetData>
</worksheet>`,
	})

	// Verify OOXML zip sniffing works even without .xlsx filename extension.
	if got := DetectContentType("upload.bin", xlsxBytes); got != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("expected xlsx MIME via zip sniffing, got %q", got)
	}

	prep, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename:    "claim_boq.xlsx",
		ContentType: "application/octet-stream",
		Bytes:       xlsxBytes,
	})
	if err != nil {
		t.Fatalf("PrepareDocumentForModel xlsx: %v", err)
	}
	if prep.Kind != "text" {
		t.Fatalf("expected kind=text, got %q", prep.Kind)
	}
	for _, want := range []string{"### Sheet: BOQ Summary", "Item Code", "Chilled Water Piping", "120000.50"} {
		if !strings.Contains(prep.Text, want) {
			t.Fatalf("expected %q in converted xlsx output:\n%s", want, prep.Text)
		}
	}
}

func TestDocBridgeDOCXAndPPTX(t *testing.T) {
	docxBytes := buildTestZip(t, map[string]string{
		"word/header1.xml": `<w:hdr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:p><w:r><w:t>COMMERCIAL TENANCY AGREEMENT</w:t></w:r></w:p></w:hdr>`,
		"word/document.xml": `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
  <w:p><w:r><w:t>Tenant: Harbor Tech Pte Ltd</w:t></w:r></w:p>
  <w:tbl>
    <w:tr><w:tc><w:p><w:r><w:t>Base Rent</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>SGD 11,600</w:t></w:r></w:p></w:tc></w:tr>
  </w:tbl>
</w:body></w:document>`,
	})
	prepDocx, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename: "lease.docx",
		Bytes:    docxBytes,
	})
	if err != nil {
		t.Fatalf("PrepareDocumentForModel docx: %v", err)
	}
	for _, want := range []string{"COMMERCIAL TENANCY AGREEMENT", "Tenant: Harbor Tech Pte Ltd", "| Base Rent | SGD 11,600 |"} {
		if !strings.Contains(prepDocx.Text, want) {
			t.Fatalf("expected %q in docx output:\n%s", want, prepDocx.Text)
		}
	}

	pptxBytes := buildTestZip(t, map[string]string{
		"ppt/presentation.xml":  `<p:presentation/>`,
		"ppt/slides/slide1.xml": `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Q4 Lab Quality Summary</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
		"ppt/slides/slide2.xml": `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Batch Purity 99.98%</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
	})
	prepPptx, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename: "deck.pptx",
		Bytes:    pptxBytes,
	})
	if err != nil {
		t.Fatalf("PrepareDocumentForModel pptx: %v", err)
	}
	if !strings.Contains(prepPptx.Text, "### Slide 1") || !strings.Contains(prepPptx.Text, "Batch Purity 99.98%") {
		t.Fatalf("unexpected pptx output:\n%s", prepPptx.Text)
	}
}

func TestDocBridgeEMLHTMLCSVXML(t *testing.T) {
	eml := "From: billing@cloud.example\r\nTo: ap@acme.com\r\nSubject: Invoice INV-9901\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=\"b1\"\r\n\r\n--b1\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<html><head><script>alert(1)</script></head><body><table><tr><td>Invoice</td><td>INV-9901</td></tr><tr><td>Total</td><td>USD 420.00</td></tr></table></body></html>\r\n--b1--\r\n"
	prepEML, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename: "receipt.eml",
		Bytes:    []byte(eml),
	})
	if err != nil {
		t.Fatalf("PrepareDocumentForModel eml: %v", err)
	}
	if strings.Contains(prepEML.Text, "alert(1)") {
		t.Fatalf("script tag must be stripped from eml html body: %s", prepEML.Text)
	}
	if !strings.Contains(prepEML.Text, "Invoice | INV-9901") || !strings.Contains(prepEML.Text, "USD 420.00") {
		t.Fatalf("expected table text in eml output:\n%s", prepEML.Text)
	}

	csvRaw := "\xEF\xBB\xBFDate,Description,Amount\n2026-12-01,Wire Transfer,12500.00\n"
	prepCSV, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename: "bank_export.csv",
		Bytes:    []byte(csvRaw),
	})
	if err != nil {
		t.Fatalf("PrepareDocumentForModel csv: %v", err)
	}
	if !strings.Contains(prepCSV.Text, "| Date | Description | Amount |") || !strings.Contains(prepCSV.Text, "12500.00") {
		t.Fatalf("unexpected csv markdown:\n%s", prepCSV.Text)
	}

	xmlRaw := `<?xml version="1.0"?><Invoice><ID>MY-2026-001</ID><TaxAmount>80.00</TaxAmount></Invoice>`
	prepXML, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename: "myinvois.xml",
		Bytes:    []byte(xmlRaw),
	})
	if err != nil {
		t.Fatalf("PrepareDocumentForModel xml: %v", err)
	}
	if !strings.Contains(prepXML.Text, "<ID>MY-2026-001</ID>") {
		t.Fatalf("unexpected xml output:\n%s", prepXML.Text)
	}
}

func TestDocBridgeTIFFAndBMPTranscodeToPNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}

	var tiffBuf bytes.Buffer
	if err := tiff.Encode(&tiffBuf, img, nil); err != nil {
		t.Fatalf("tiff.Encode: %v", err)
	}
	prepTIFF, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename: "scanner_fax.tiff",
		Bytes:    tiffBuf.Bytes(),
	})
	if err != nil {
		t.Fatalf("PrepareDocumentForModel tiff: %v", err)
	}
	if prepTIFF.Kind != "image" || prepTIFF.ContentType != "image/png" {
		t.Fatalf("expected transcoded image/png for tiff, got kind=%q ct=%q", prepTIFF.Kind, prepTIFF.ContentType)
	}
	if _, err := png.Decode(bytes.NewReader(prepTIFF.Bytes)); err != nil {
		t.Fatalf("transcoded tiff is not valid png: %v", err)
	}

	var bmpBuf bytes.Buffer
	if err := bmp.Encode(&bmpBuf, img); err != nil {
		t.Fatalf("bmp.Encode: %v", err)
	}
	prepBMP, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename: "scan.bmp",
		Bytes:    bmpBuf.Bytes(),
	})
	if err != nil {
		t.Fatalf("PrepareDocumentForModel bmp: %v", err)
	}
	if prepBMP.Kind != "image" || prepBMP.ContentType != "image/png" {
		t.Fatalf("expected transcoded image/png for bmp, got kind=%q ct=%q", prepBMP.Kind, prepBMP.ContentType)
	}
}

func TestDocBridgeZipBombRejected(t *testing.T) {
	// Highly compressible 17 MiB payload inside a tiny valid xlsx zip must hit maxArchiveInflateBytes.
	huge := strings.Repeat("A", (17<<20)+1024)
	bomb := buildTestZip(t, map[string]string{
		"xl/workbook.xml":      `<workbook/>`,
		"xl/sharedStrings.xml": huge,
	})
	if _, err := PrepareDocumentForModel(context.Background(), plugin.RawDocument{
		Filename: "bomb.xlsx",
		Bytes:    bomb,
	}); err == nil || !strings.Contains(err.Error(), "safety limit") {
		t.Fatalf("expected zip-bomb safety limit error, got %v", err)
	}
}
