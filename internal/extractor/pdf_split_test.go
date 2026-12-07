package extractor

import (
	"bytes"
	"context"
	"testing"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// minimal2PagePDF builds a valid 2-page PDF in memory for deterministic split testing.
func minimal2PagePDF() []byte {
	return []byte(`%PDF-1.4
1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj
2 0 obj << /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >> endobj
3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 5 0 R >> endobj
4 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 6 0 R >> endobj
5 0 obj << /Length 26 >> stream
BT (Page 1 Invoice) Tj ET
endstream endobj
6 0 obj << /Length 26 >> stream
BT (Page 2 Invoice) Tj ET
endstream endobj
xref
0 7
0000000000 65535 f 
0000000009 00000 n 
0000000058 00000 n 
0000000123 00000 n 
0000000209 00000 n 
0000000295 00000 n 
0000000371 00000 n 
trailer << /Size 7 /Root 1 0 R >>
startxref
447
%%EOF
`)
}

func TestSplitPDFPagesSplitsBatchIntoStandalonePDFs(t *testing.T) {
	raw := minimal2PagePDF()
	pages, err := SplitPDFPages(context.Background(), raw, 1)
	if err != nil {
		t.Fatalf("SplitPDFPages failed: %v", err)
	}
	if len(pages) != 2 {
		t.Fatalf("expected 2 split PDF pages, got %d", len(pages))
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	for i, p := range pages {
		cnt, err := pdfapi.PageCount(context.Background(), bytes.NewReader(p), conf)
		if err != nil || cnt != 1 {
			t.Fatalf("split page %d expected 1-page valid PDF, got count=%d err=%v", i+1, cnt, err)
		}
	}
}
