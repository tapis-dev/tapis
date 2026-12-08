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
	"strconv"
	"strings"
	"time"
	"unicode"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

const (
	defaultPDFRasterPages   = 12
	hardMaxPDFRasterPages   = 24
	maxPDFRasterTotalBytes  = 24 << 20 // 24 MiB cumulative PNG cap
	maxTotalPDFInflateBytes = 8 << 20  // 8 MiB cumulative zlib inflate budget
	maxPDFStreamCount       = 256
)

func configuredPDFMaxPages() int {
	if raw := strings.TrimSpace(os.Getenv("TAPIS_PDF_MAX_PAGES")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > hardMaxPDFRasterPages {
				return hardMaxPDFRasterPages
			}
			return n
		}
	}
	return defaultPDFRasterPages
}

func countPDFPages(ctx context.Context, pdfBytes []byte) int {
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		return 0
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	n, err := pdfapi.PageCount(ctx, bytes.NewReader(pdfBytes), conf)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// rasterizePDFWithPoppler converts up to configuredPDFMaxPages pages of a PDF into PNG data URLs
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

	rCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	maxPages := configuredPDFMaxPages()
	cmd := exec.CommandContext(rCtx, bin,
		"-png",
		"-r", "150",
		"-scale-to", "2048",
		"-f", "1",
		"-l", fmt.Sprintf("%d", maxPages),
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
	totalBytes := 0
	for _, p := range matches {
		imgBytes, err := os.ReadFile(p)
		if err != nil || len(imgBytes) == 0 {
			continue
		}
		totalBytes += len(imgBytes)
		if totalBytes > maxPDFRasterTotalBytes {
			break
		}
		urls = append(urls, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(imgBytes))
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("no readable rasterized png pages")
	}
	return urls, nil
}

// ExtractPDFText recovers readable text from PDF bytes, preferring Poppler's `pdftotext`
// when installed (for full CMap/Hex/CJK coverage) and falling back to the pure-Go content-stream scanner.
func ExtractPDFText(pdfBytes []byte) string {
	if txt := extractPDFTextWithPoppler(pdfBytes); txt != "" {
		return txt
	}
	return extractPDFText(pdfBytes)
}

func extractPDFTextWithPoppler(pdfBytes []byte) string {
	if len(pdfBytes) == 0 || len(pdfBytes) > 25<<20 {
		return ""
	}
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return ""
	}
	tmpDir, err := os.MkdirTemp("", "tapis-pdftotext-*")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "input.pdf")
	if err := os.WriteFile(inPath, pdfBytes, 0o600); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "-enc", "UTF-8", "-nopgbrk", "--", inPath, "-")
	var stdout bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &stdout, remaining: 512 << 10}
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(stdout.String())
}

type limitedWriter struct {
	w         *bytes.Buffer
	remaining int
}

func (lw *limitedWriter) Write(p []byte) (int, error) {
	if lw.remaining <= 0 {
		return len(p), nil
	}
	n := len(p)
	if len(p) > lw.remaining {
		p = p[:lw.remaining]
	}
	_, _ = lw.w.Write(p)
	lw.remaining -= len(p)
	return n, nil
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

	// Scan stream ... endstream blocks with cumulative zlib inflate & stream-count caps.
	cursor := 0
	streamsProcessed := 0
	totalInflated := 0
	for cursor < len(pdfBytes) && out.Len() < 32000 && streamsProcessed < maxPDFStreamCount && totalInflated < maxTotalPDFInflateBytes {
		idx := bytes.Index(pdfBytes[cursor:], []byte("stream"))
		if idx < 0 {
			break
		}
		absPos := cursor + idx
		// Avoid matching "endstream" or mid-word occurrences of "stream".
		if absPos > 0 && !isPDFDelimiter(pdfBytes[absPos-1]) {
			cursor = absPos + len("stream")
			continue
		}
		start := absPos + len("stream")
		// PDF streams must be followed by \r\n or \n.
		if start < len(pdfBytes) && pdfBytes[start] == '\r' && start+1 < len(pdfBytes) && pdfBytes[start+1] == '\n' {
			start += 2
		} else if start < len(pdfBytes) && pdfBytes[start] == '\n' {
			start++
		} else {
			cursor = start
			continue
		}
		endRel := bytes.Index(pdfBytes[start:], []byte("endstream"))
		if endRel < 0 {
			break
		}
		block := pdfBytes[start : start+endRel]
		// Strip only a single trailing PDF EOL before endstream so binary zlib trailers stay intact.
		if bytes.HasSuffix(block, []byte("\r\n")) {
			block = block[:len(block)-2]
		} else if bytes.HasSuffix(block, []byte("\n")) || bytes.HasSuffix(block, []byte("\r")) {
			block = block[:len(block)-1]
		}
		cursor = start + endRel + len("endstream")
		streamsProcessed++

		if len(block) == 0 {
			continue
		}
		// Attempt zlib inflate first (FlateDecode is the most common PDF filter).
		remaining := maxTotalPDFInflateBytes - totalInflated
		limit := int64(2 << 20)
		if int64(remaining) < limit {
			limit = int64(remaining)
		}
		if limit > 0 {
			if zr, err := zlib.NewReader(bytes.NewReader(block)); err == nil {
				inflated, rErr := io.ReadAll(io.LimitReader(zr, limit))
				_ = zr.Close()
				totalInflated += len(inflated)
				if rErr == nil && len(inflated) > 0 {
					collectFromStream(inflated)
					continue
				}
			}
		}
		collectFromStream(block)
	}

	res := strings.TrimSpace(out.String())
	res = truncateUTF8(res, 32000)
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
