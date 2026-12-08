package extractor

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// DecodeQRCodes inspects PNG/JPEG/GIF images (and rasterized PDF pages if pdftoppm is available)
// using pure-Go gozxing to extract embedded LHDN MyInvois, PayNow, or InvoiceNow QR payloads.
func DecodeQRCodes(ctx context.Context, contentType string, raw []byte) []string {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	seen := make(map[string]bool)
	out := make([]string, 0)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}

	if strings.HasPrefix(ct, "image/") && ct != "image/svg+xml" {
		if text, ok := decodeQRImageBytes(raw); ok {
			add(text)
		}
		return out
	}

	if ct == "application/pdf" || bytes.HasPrefix(raw, []byte("%PDF-")) {
		if pageURLs, err := rasterizePDFWithPoppler(ctx, raw); err == nil {
			for _, dataURL := range pageURLs {
				idx := strings.Index(dataURL, ",")
				if idx < 0 {
					continue
				}
				imgBytes, err := base64.StdEncoding.DecodeString(dataURL[idx+1:])
				if err != nil {
					continue
				}
				if text, ok := decodeQRImageBytes(imgBytes); ok {
					add(text)
				}
			}
		}
	}
	return out
}

const maxQRImagePixels int64 = 25_000_000 // 25 MP cap to block PNG/JPEG decompression bombs

func decodeQRImageBytes(raw []byte) (string, bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxQRImagePixels {
		return "", false
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", false
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", false
	}
	reader := qrcode.NewQRCodeReader()
	res, err := reader.Decode(bmp, map[gozxing.DecodeHintType]any{
		gozxing.DecodeHintType_TRY_HARDER: true,
	})
	if err != nil || res == nil {
		return "", false
	}
	return res.GetText(), true
}
