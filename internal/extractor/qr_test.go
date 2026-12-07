package extractor

import (
	"bytes"
	"context"
	"image/png"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

func TestDecodeQRCodesLHDNMyInvoisURL(t *testing.T) {
	want := "https://myinvois.hasil.gov.my/57S4N23B9K10X/share/88412A9C"
	writer := qrcode.NewQRCodeWriter()
	img, err := writer.Encode(want, gozxing.BarcodeFormat_QR_CODE, 256, 256, nil)
	if err != nil {
		t.Fatalf("encode qr: %v", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	codes := DecodeQRCodes(context.Background(), "image/png", buf.Bytes())
	if len(codes) != 1 || codes[0] != want {
		t.Fatalf("expected [%q], got %+v", want, codes)
	}
}
