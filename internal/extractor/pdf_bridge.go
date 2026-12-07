package extractor

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

const maxPDFRasterPages = 4

// rasterizePDFWithPoppler converts up to maxPDFRasterPages pages of a PDF into PNG data URLs
// using pdftoppm when poppler-utils is installed on the host/container.
func rasterizePDFWithPoppler(ctx context.Context, pdfBytes []byte) ([]string, error) {
	bin, err := exec.LookPath("pdftoppm")
	if err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "tapis-pdf-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "input.pdf")
	if err := os.WriteFile(inPath, pdfBytes, 0o600); err != nil {
		return nil, err
	}
	outPrefix := filepath.Join(tmpDir, "page")

	rCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(rCtx, bin,
		"-png",
		"-r", "150",
		"-f", "1",
		"-l", fmt.Sprintf("%d", maxPDFRasterPages),
		inPath,
		outPrefix,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("pdftoppm failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	matches, err := filepath.Glob(filepath.Join(tmpDir, "page-*.png"))
	if err != nil || len(matches) == 0 {
		return nil, fmt.Errorf("pdftoppm produced no png pages")
	}
	sort.Strings(matches)

	urls := make([]string, 0, len(matches))
	for _, p := range matches {
		imgBytes, err := os.ReadFile(p)
		if err != nil || len(imgBytes) == 0 {
			continue
		}
		urls = append(urls, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(imgBytes))
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("no readable rasterized png pages")
	}
	return urls, nil
}

// ExtractPDFText performs a pure-Go scan of PDF content streams to recover readable text.
func ExtractPDFText(pdfBytes []byte) string {
	return extractPDFText(pdfBytes)
}

// extractPDFText performs a dependency-free pure-Go scan of PDF content streams
// (supporting both uncompressed and FlateDecode/zlib streams) to recover readable text
// when pdftoppm is unavailable for OpenAI-compatible endpoints.
func extractPDFText(pdfBytes []byte) string {
	var out strings.Builder
	collectFromStream := func(stream []byte) {
		text := extractPDFTextOperators(stream)
		if text != "" {
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			out.WriteString(text)
		}
	}

	// Scan stream ... endstream blocks.
	cursor := 0
	for cursor < len(pdfBytes) && out.Len() < 32000 {
		idx := bytes.Index(pdfBytes[cursor:], []byte("stream"))
		if idx < 0 {
			break
		}
		start := cursor + idx + len("stream")
		// PDF streams start after \r\n or \n.
		if start < len(pdfBytes) && pdfBytes[start] == '\r' {
			start++
		}
		if start < len(pdfBytes) && pdfBytes[start] == '\n' {
			start++
		}
		endRel := bytes.Index(pdfBytes[start:], []byte("endstream"))
		if endRel < 0 {
			break
		}
		block := bytes.TrimSpace(pdfBytes[start : start+endRel])
		cursor = start + endRel + len("endstream")

		if len(block) == 0 {
			continue
		}
		// Attempt zlib inflate first (FlateDecode is the most common PDF filter).
		if zr, err := zlib.NewReader(bytes.NewReader(block)); err == nil {
			inflated, rErr := io.ReadAll(io.LimitReader(zr, 2<<20))
			_ = zr.Close()
			if rErr == nil && len(inflated) > 0 {
				collectFromStream(inflated)
				continue
			}
		}
		collectFromStream(block)
	}

	// Fallback if PDF had inline text outside stream markers.
	if out.Len() == 0 {
		collectFromStream(pdfBytes)
	}

	res := strings.TrimSpace(out.String())
	if len(res) > 32000 {
		res = res[:32000]
	}
	return res
}

// extractPDFTextOperators extracts literal strings (...) inside BT..ET text blocks or Tj/TJ operators.
func extractPDFTextOperators(content []byte) string {
	var b strings.Builder
	n := len(content)
	i := 0
	inTextBlock := false
	hasBT := bytes.Contains(content, []byte("BT"))

	for i < n {
		if hasBT && !inTextBlock {
			if i+2 <= n && content[i] == 'B' && content[i+1] == 'T' &&
				(i == 0 || isPDFDelimiter(content[i-1])) &&
				(i+2 == n || isPDFDelimiter(content[i+2])) {
				inTextBlock = true
				i += 2
				continue
			}
			i++
			continue
		}
		if inTextBlock && i+2 <= n && content[i] == 'E' && content[i+1] == 'T' &&
			(i == 0 || isPDFDelimiter(content[i-1])) &&
			(i+2 == n || isPDFDelimiter(content[i+2])) {
			inTextBlock = false
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			i += 2
			continue
		}

		if content[i] == '(' {
			str, next := readPDFLiteralString(content, i)
			if cleaned := sanitizePDFString(str); cleaned != "" {
				if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") && !strings.HasSuffix(b.String(), " ") {
					b.WriteByte(' ')
				}
				b.WriteString(cleaned)
			}
			i = next
			continue
		}
		i++
	}
	return strings.TrimSpace(b.String())
}

func readPDFLiteralString(data []byte, start int) (string, int) {
	var buf bytes.Buffer
	depth := 0
	i := start
	for i < len(data) {
		ch := data[i]
		if ch == '\\' && i+1 < len(data) {
			next := data[i+1]
			switch next {
			case 'n':
				buf.WriteByte('\n')
			case 'r':
				buf.WriteByte('\r')
			case 't':
				buf.WriteByte('\t')
			case '(', ')', '\\':
				buf.WriteByte(next)
			default:
				buf.WriteByte(next)
			}
			i += 2
			continue
		}
		if ch == '(' {
			depth++
			if depth > 1 {
				buf.WriteByte(ch)
			}
			i++
			continue
		}
		if ch == ')' {
			depth--
			i++
			if depth == 0 {
				return buf.String(), i
			}
			buf.WriteByte(ch)
			continue
		}
		buf.WriteByte(ch)
		i++
	}
	return buf.String(), i
}

func sanitizePDFString(s string) string {
	var out strings.Builder
	for _, r := range s {
		if unicode.IsPrint(r) || r == '\t' || r == '\n' {
			out.WriteRune(r)
		}
	}
	return strings.TrimSpace(out.String())
}

func isPDFDelimiter(b byte) bool {
	return b == ' ' || b == '\n' || b == '\r' || b == '\t' || b == '/' || b == '[' || b == ']' || b == '(' || b == ')'
}
