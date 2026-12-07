package extractor

import (
	"bytes"
	"compress/zlib"
	"strings"
	"testing"
)

func TestExtractPDFTextHandlesUncompressedAndFlateStreams(t *testing.T) {
	// 1. Uncompressed PDF text stream.
	plainPDF := []byte("%PDF-1.4\n1 0 obj\n<< /Length 48 >>\nstream\nBT /F1 12 Tf (Invoice INV-2026-009 Total 1250.00) Tj ET\nendstream\nendobj\n")
	got := extractPDFText(plainPDF)
	if !strings.Contains(got, "INV-2026-009") || !strings.Contains(got, "1250.00") {
		t.Fatalf("expected extracted text from uncompressed PDF stream, got %q", got)
	}

	// 2. Zlib-compressed (FlateDecode) PDF text stream.
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write([]byte("BT /F1 10 Tf (Vendor: Nordic Logistics AB) Tj (VAT: SE556012345601) Tj ET"))
	_ = zw.Close()

	var flatePDF bytes.Buffer
	flatePDF.WriteString("%PDF-1.7\n1 0 obj\n<< /Filter /FlateDecode >>\nstream\n")
	flatePDF.Write(compressed.Bytes())
	flatePDF.WriteString("\nendstream\nendobj\n")

	gotFlate := extractPDFText(flatePDF.Bytes())
	if !strings.Contains(gotFlate, "Nordic Logistics AB") || !strings.Contains(gotFlate, "SE556012345601") {
		t.Fatalf("expected extracted text from FlateDecode PDF stream, got %q", gotFlate)
	}
}
