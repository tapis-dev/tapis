package extractor

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"html"
	"image"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

const (
	maxArchiveEntries      = 256
	maxArchiveInflateBytes = 16 << 20 // 16 MiB cumulative decompressed zip budget
	maxConvertedTextBytes  = 48000    // safe UTF-8 text cap sent to models and previews
	maxTranscodePixels     = 25_000_000
	maxTranscodePNGBytes   = 16 << 20
	maxCSVTableRows        = 400
)

// PreparedDocument is the model-ready representation produced by PrepareDocumentForModel.
// Kind is one of "pdf", "image", or "text".
type PreparedDocument struct {
	Kind        string
	ContentType string
	Bytes       []byte
	Text        string
	FormatLabel string
	Truncated   bool
}

// DetectContentType returns a canonical MIME type for any supported unstructured document format
// using filename extension, magic-byte inspection (including OOXML zip sniffing), and stdlib detection.
func DetectContentType(filename string, raw []byte) string {
	lower := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasSuffix(lower, ".pdf"):
		return "application/pdf"
	case strings.HasSuffix(lower, ".png"):
		return "image/png"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	case strings.HasSuffix(lower, ".gif"):
		return "image/gif"
	case strings.HasSuffix(lower, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(lower, ".tif"), strings.HasSuffix(lower, ".tiff"):
		return "image/tiff"
	case strings.HasSuffix(lower, ".bmp"):
		return "image/bmp"
	case strings.HasSuffix(lower, ".heic"):
		return "image/heic"
	case strings.HasSuffix(lower, ".heif"):
		return "image/heif"
	case strings.HasSuffix(lower, ".xlsx"):
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case strings.HasSuffix(lower, ".docx"):
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case strings.HasSuffix(lower, ".pptx"):
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case strings.HasSuffix(lower, ".eml"):
		return "message/rfc822"
	case strings.HasSuffix(lower, ".html"), strings.HasSuffix(lower, ".htm"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(lower, ".csv"):
		return "text/csv; charset=utf-8"
	case strings.HasSuffix(lower, ".tsv"):
		return "text/tab-separated-values; charset=utf-8"
	case strings.HasSuffix(lower, ".xml"):
		return "application/xml"
	case strings.HasSuffix(lower, ".json"), strings.HasSuffix(lower, ".jsonl"):
		return "application/json"
	case strings.HasSuffix(lower, ".md"), strings.HasSuffix(lower, ".markdown"):
		return "text/markdown; charset=utf-8"
	case strings.HasSuffix(lower, ".txt"):
		return "text/plain; charset=utf-8"
	}

	// Magic-byte fallbacks when filename has no recognizable extension.
	if bytes.HasPrefix(raw, []byte("%PDF-")) {
		return "application/pdf"
	}
	if len(raw) >= 4 && ((raw[0] == 'I' && raw[1] == 'I' && raw[2] == 42 && raw[3] == 0) ||
		(raw[0] == 'M' && raw[1] == 'M' && raw[2] == 0 && raw[3] == 42)) {
		return "image/tiff"
	}
	if len(raw) >= 2 && raw[0] == 'B' && raw[1] == 'M' {
		return "image/bmp"
	}
	if len(raw) >= 12 && bytes.Equal(raw[4:8], []byte("ftyp")) {
		brand := string(raw[8:12])
		if brand == "heic" || brand == "heix" || brand == "hevc" || brand == "hevx" || brand == "mif1" || brand == "msf1" {
			return "image/heic"
		}
	}
	if bytes.HasPrefix(raw, []byte("PK\x03\x04")) {
		if ct := sniffOOXMLType(raw); ct != "" {
			return ct
		}
	}
	if len(raw) > 0 {
		detected := http.DetectContentType(raw)
		if detected != "" {
			return detected
		}
	}
	return "application/octet-stream"
}

func sniffOOXMLType(raw []byte) string {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return ""
	}
	for i, f := range zr.File {
		if i >= maxArchiveEntries {
			break
		}
		switch f.Name {
		case "xl/workbook.xml":
			return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		case "word/document.xml":
			return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		case "ppt/presentation.xml":
			return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
		}
	}
	return ""
}

// PrepareDocumentForModel converts any supported unstructured document into a clean
// model-ready representation: native PDF, standard PNG/JPEG/WebP/GIF image (transcoding
// TIFF/BMP/HEIC automatically), or structured Markdown/text (converting XLSX/DOCX/PPTX/EML/HTML/CSV/XML/JSON).
func PrepareDocumentForModel(ctx context.Context, doc plugin.RawDocument) (PreparedDocument, error) {
	ct := normalizeMIME(doc.ContentType, doc.Bytes)
	if ct == "" || ct == "application/octet-stream" || ct == "application/zip" {
		ct = normalizeMIME(DetectContentType(doc.Filename, doc.Bytes), doc.Bytes)
	}

	switch ct {
	case "application/pdf":
		return PreparedDocument{
			Kind:        "pdf",
			ContentType: "application/pdf",
			Bytes:       doc.Bytes,
			FormatLabel: "PDF",
		}, nil
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return PreparedDocument{
			Kind:        "image",
			ContentType: ct,
			Bytes:       doc.Bytes,
			FormatLabel: strings.ToUpper(strings.TrimPrefix(ct, "image/")),
		}, nil
	case "image/tiff":
		pngBytes, err := transcodeImageToPNG(doc.Bytes, "tiff")
		if err != nil {
			return PreparedDocument{}, err
		}
		return PreparedDocument{
			Kind:        "image",
			ContentType: "image/png",
			Bytes:       pngBytes,
			FormatLabel: "TIFF (transcoded to PNG)",
		}, nil
	case "image/bmp":
		pngBytes, err := transcodeImageToPNG(doc.Bytes, "bmp")
		if err != nil {
			return PreparedDocument{}, err
		}
		return PreparedDocument{
			Kind:        "image",
			ContentType: "image/png",
			Bytes:       pngBytes,
			FormatLabel: "BMP (transcoded to PNG)",
		}, nil
	case "image/heic", "image/heif":
		pngBytes, err := transcodeHEICToPNG(ctx, doc.Bytes)
		if err != nil {
			return PreparedDocument{}, err
		}
		return PreparedDocument{
			Kind:        "image",
			ContentType: "image/png",
			Bytes:       pngBytes,
			FormatLabel: "HEIC (transcoded to PNG)",
		}, nil
	}

	text, label, truncated, err := convertToReadableText(doc.Filename, ct, doc.Bytes)
	if err != nil {
		return PreparedDocument{}, err
	}
	return PreparedDocument{
		Kind:        "text",
		ContentType: ct,
		Bytes:       doc.Bytes,
		Text:        text,
		FormatLabel: label,
		Truncated:   truncated,
	}, nil
}

// ExtractReadableText converts text-bearing documents (XLSX, DOCX, PPTX, EML, HTML, CSV, TSV,
// XML, JSON, Markdown, plain text, SVG, and PDF text streams) into clean UTF-8 text suitable for
// auto-routing keyword matching and the Review Inbox document preview pane.
func ExtractReadableText(filename, contentType string, raw []byte) (text string, formatLabel string, truncated bool, ok bool) {
	ct := normalizeMIME(contentType, raw)
	if ct == "" || ct == "application/octet-stream" || ct == "application/zip" {
		ct = normalizeMIME(DetectContentType(filename, raw), raw)
	}
	if ct == "application/pdf" {
		txt := extractPDFText(raw)
		if txt == "" {
			return "", "PDF", false, false
		}
		tr := len(txt) > maxConvertedTextBytes
		return truncateUTF8(txt, maxConvertedTextBytes), "PDF", tr, true
	}
	if strings.HasPrefix(ct, "image/") && ct != "image/svg+xml" {
		return "", strings.ToUpper(strings.TrimPrefix(ct, "image/")), false, false
	}
	txt, label, tr, err := convertToReadableText(filename, ct, raw)
	if err != nil || strings.TrimSpace(txt) == "" {
		return "", label, false, false
	}
	return txt, label, tr, true
}

func convertToReadableText(filename, ct string, raw []byte) (string, string, bool, error) {
	var text, label string
	var err error

	switch ct {
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		label = "Excel (.xlsx)"
		text, err = parseXLSXToMarkdown(raw)
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		label = "Word (.docx)"
		text, err = parseDOCXToMarkdown(raw)
	case "application/vnd.openxmlformats-officedocument.presentationml.presentation":
		label = "PowerPoint (.pptx)"
		text, err = parsePPTXToMarkdown(raw)
	case "message/rfc822":
		label = "Email (.eml)"
		text, err = parseEMLToText(raw)
	case "text/html":
		label = "HTML"
		text = stripHTMLToText(string(stripUTF8BOM(raw)))
	case "text/csv":
		label = "CSV"
		text = parseDelimitedToMarkdown(raw, ',')
	case "text/tab-separated-values":
		label = "TSV"
		text = parseDelimitedToMarkdown(raw, '\t')
	case "application/xml", "text/xml":
		label = "XML"
		text = strings.TrimSpace(string(stripUTF8BOM(raw)))
	case "application/json":
		label = "JSON"
		text = strings.TrimSpace(string(stripUTF8BOM(raw)))
	case "text/markdown":
		label = "Markdown"
		text = strings.TrimSpace(string(stripUTF8BOM(raw)))
	case "image/svg+xml":
		label = "SVG"
		text = strings.TrimSpace(string(stripUTF8BOM(raw)))
	default:
		label = "Text"
		if ct != "" && ct != "text/plain" {
			label = ct
		}
		text = strings.TrimSpace(string(stripUTF8BOM(raw)))
	}
	if err != nil {
		return "", label, false, fmt.Errorf("convert %s (%s): %w", filename, label, err)
	}
	truncated := len(text) > maxConvertedTextBytes
	if truncated {
		text = truncateUTF8(text, maxConvertedTextBytes) + "\n\n[... content truncated for size limit ...]"
	}
	return text, label, truncated, nil
}

func stripUTF8BOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

// --- Pure-Go TIFF / BMP / HEIC Image Transcoding ---

func transcodeImageToPNG(raw []byte, format string) ([]byte, error) {
	var cfg image.Config
	var err error
	switch format {
	case "tiff":
		cfg, err = tiff.DecodeConfig(bytes.NewReader(raw))
	case "bmp":
		cfg, err = bmp.DecodeConfig(bytes.NewReader(raw))
	default:
		return nil, fmt.Errorf("unsupported raster format %q", format)
	}
	if err != nil {
		return nil, fmt.Errorf("decode %s header: %w", format, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxTranscodePixels {
		return nil, fmt.Errorf("%s image dimensions (%dx%d) exceed %d pixel safety limit", format, cfg.Width, cfg.Height, maxTranscodePixels)
	}
	var img image.Image
	switch format {
	case "tiff":
		img, err = tiff.Decode(bytes.NewReader(raw))
	case "bmp":
		img, err = bmp.Decode(bytes.NewReader(raw))
	}
	if err != nil {
		return nil, fmt.Errorf("decode %s image: %w", format, err)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode %s as png: %w", format, err)
	}
	if out.Len() > maxTranscodePNGBytes {
		return nil, fmt.Errorf("transcoded %s png exceeds %d MiB limit", format, maxTranscodePNGBytes>>20)
	}
	return out.Bytes(), nil
}

func transcodeHEICToPNG(ctx context.Context, raw []byte) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "tapis-heic-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "input.heic")
	outPath := filepath.Join(tmpDir, "output.png")
	if err := os.WriteFile(inPath, raw, 0o600); err != nil {
		return nil, err
	}
	tCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if bin, err := exec.LookPath("heif-convert"); err == nil {
		cmd = exec.CommandContext(tCtx, bin, inPath, outPath)
	} else if bin, err := exec.LookPath("sips"); err == nil {
		cmd = exec.CommandContext(tCtx, bin, "-s", "format", "png", inPath, "--out", outPath)
	} else {
		return nil, fmt.Errorf("HEIC/HEIF conversion requires heif-convert (libheif) on host/container; convert to JPEG/PNG or install libheif")
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("HEIC transcode failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	pngBytes, err := os.ReadFile(outPath)
	if err != nil || len(pngBytes) == 0 {
		return nil, fmt.Errorf("HEIC transcode produced no PNG output")
	}
	if len(pngBytes) > maxTranscodePNGBytes {
		return nil, fmt.Errorf("transcoded HEIC png exceeds %d MiB limit", maxTranscodePNGBytes>>20)
	}
	return pngBytes, nil
}

// --- Pure-Go Zip-Bomb-Safe Archive Helper ---

func readZipEntryBounded(f *zip.File, remaining *int64) ([]byte, error) {
	if *remaining <= 0 {
		return nil, fmt.Errorf("archive decompressed size exceeds %d MiB safety limit", maxArchiveInflateBytes>>20)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, *remaining+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > *remaining {
		return nil, fmt.Errorf("archive decompressed size exceeds %d MiB safety limit", maxArchiveInflateBytes>>20)
	}
	*remaining -= int64(len(data))
	return data, nil
}

// --- Pure-Go Excel (.xlsx) Parser ---

type xlsxSheetRef struct {
	name string
	path string
}

func parseXLSXToMarkdown(raw []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("invalid xlsx zip: %w", err)
	}
	if len(zr.File) > maxArchiveEntries {
		return "", fmt.Errorf("xlsx contains %d entries (exceeds %d limit)", len(zr.File), maxArchiveEntries)
	}
	byName := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		byName[f.Name] = f
	}

	remaining := int64(maxArchiveInflateBytes)

	// 1. Parse shared strings table if present.
	var sharedStrings []string
	if sf, ok := byName["xl/sharedStrings.xml"]; ok {
		b, err := readZipEntryBounded(sf, &remaining)
		if err != nil {
			return "", err
		}
		sharedStrings = parseXLSXSharedStrings(b)
	}

	// 2. Resolve sheet names and paths via workbook.xml + workbook.xml.rels.
	var sheets []xlsxSheetRef
	if wf, ok := byName["xl/workbook.xml"]; ok {
		wbBytes, err := readZipEntryBounded(wf, &remaining)
		if err != nil {
			return "", err
		}
		rels := map[string]string{}
		if rf, ok := byName["xl/_rels/workbook.xml.rels"]; ok {
			if rb, rErr := readZipEntryBounded(rf, &remaining); rErr == nil {
				rels = parseOOXMLRels(rb)
			}
		}
		sheets = parseXLSXWorkbookSheets(wbBytes, rels)
	}
	if len(sheets) == 0 {
		// Fallback: walk xl/worksheets/sheet*.xml in numeric order.
		var names []string
		for name := range byName {
			if strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
				names = append(names, name)
			}
		}
		sortNumericStrings(names)
		for i, p := range names {
			sheets = append(sheets, xlsxSheetRef{name: fmt.Sprintf("Sheet%d", i+1), path: p})
		}
	}

	var out strings.Builder
	for _, sh := range sheets {
		f, ok := byName[sh.path]
		if !ok {
			continue
		}
		sb, err := readZipEntryBounded(f, &remaining)
		if err != nil {
			return "", err
		}
		rows := parseXLSXWorksheet(sb, sharedStrings)
		if len(rows) == 0 {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		fmt.Fprintf(&out, "### Sheet: %s\n", sh.name)
		writeMarkdownTable(&out, rows)
		if out.Len() >= maxConvertedTextBytes {
			break
		}
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", fmt.Errorf("no readable worksheet cells found in xlsx")
	}
	return out.String(), nil
}

func parseXLSXSharedStrings(data []byte) []string {
	var sst struct {
		Items []struct {
			Text string `xml:"t"`
			Runs []struct {
				Text string `xml:"t"`
			} `xml:"r"`
		} `xml:"si"`
	}
	_ = xml.Unmarshal(data, &sst)
	out := make([]string, 0, len(sst.Items))
	for _, si := range sst.Items {
		if len(si.Runs) > 0 {
			var sb strings.Builder
			for _, r := range si.Runs {
				sb.WriteString(r.Text)
			}
			out = append(out, sb.String())
		} else {
			out = append(out, si.Text)
		}
	}
	return out
}

func parseOOXMLRels(data []byte) map[string]string {
	var rels struct {
		Items []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	_ = xml.Unmarshal(data, &rels)
	out := make(map[string]string, len(rels.Items))
	for _, r := range rels.Items {
		target := strings.TrimPrefix(r.Target, "/")
		if !strings.HasPrefix(target, "xl/") {
			target = "xl/" + strings.TrimPrefix(target, "./")
		}
		out[r.ID] = target
	}
	return out
}

func parseXLSXWorkbookSheets(wbData []byte, rels map[string]string) []xlsxSheetRef {
	dec := xml.NewDecoder(bytes.NewReader(wbData))
	var out []xlsxSheetRef
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sheet" {
			continue
		}
		var name, rid string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "name":
				name = a.Value
			case "id":
				rid = a.Value
			}
		}
		if path, ok := rels[rid]; ok && path != "" {
			if name == "" {
				name = filepath.Base(path)
			}
			out = append(out, xlsxSheetRef{name: name, path: path})
		}
	}
	return out
}

func parseXLSXWorksheet(data []byte, sharedStrings []string) [][]string {
	var ws struct {
		Rows []struct {
			Cells []struct {
				Ref    string `xml:"r,attr"`
				Type   string `xml:"t,attr"`
				Value  string `xml:"v"`
				Inline struct {
					Text string `xml:"t"`
					Runs []struct {
						Text string `xml:"t"`
					} `xml:"r"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	_ = xml.Unmarshal(data, &ws)

	var rows [][]string
	maxCols := 0
	for _, r := range ws.Rows {
		if len(rows) >= maxCSVTableRows {
			break
		}
		rowMap := make(map[int]string, len(r.Cells))
		rowMaxCol := -1
		for idx, c := range r.Cells {
			colIdx := excelColIndex(c.Ref)
			if colIdx < 0 {
				colIdx = idx
			}
			// Guard against malicious/sparse XLSX cell refs (e.g., r="ZZZZZZ1") BEFORE allocating row slices.
			if colIdx >= 40 {
				continue
			}
			var val string
			switch c.Type {
			case "s":
				if si, err := strconv.Atoi(strings.TrimSpace(c.Value)); err == nil && si >= 0 && si < len(sharedStrings) {
					val = sharedStrings[si]
				}
			case "inlineStr":
				if len(c.Inline.Runs) > 0 {
					var sb strings.Builder
					for _, run := range c.Inline.Runs {
						sb.WriteString(run.Text)
					}
					val = sb.String()
				} else {
					val = c.Inline.Text
				}
			case "b":
				if strings.TrimSpace(c.Value) == "1" {
					val = "true"
				} else {
					val = "false"
				}
			default:
				val = c.Value
			}
			val = cleanTableCell(val)
			if val != "" {
				rowMap[colIdx] = val
				if colIdx > rowMaxCol {
					rowMaxCol = colIdx
				}
			}
		}
		if rowMaxCol < 0 {
			continue
		}
		if rowMaxCol+1 > maxCols {
			maxCols = rowMaxCol + 1
		}
		row := make([]string, rowMaxCol+1)
		for ci, v := range rowMap {
			row[ci] = v
		}
		rows = append(rows, row)
	}
	// Pad rows uniformly up to maxCols (capped at 40 columns to prevent runaway sparse sheets).
	if maxCols > 40 {
		maxCols = 40
	}
	for i := range rows {
		if len(rows[i]) > maxCols {
			rows[i] = rows[i][:maxCols]
		}
		for len(rows[i]) < maxCols {
			rows[i] = append(rows[i], "")
		}
	}
	return rows
}

func excelColIndex(cellRef string) int {
	col := 0
	found := false
	for _, r := range cellRef {
		if r >= 'A' && r <= 'Z' {
			col = col*26 + int(r-'A'+1)
			found = true
		} else if r >= 'a' && r <= 'z' {
			col = col*26 + int(r-'a'+1)
			found = true
		} else {
			break
		}
	}
	if !found {
		return -1
	}
	return col - 1
}

// --- Pure-Go Word (.docx) Parser ---

func parseDOCXToMarkdown(raw []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("invalid docx zip: %w", err)
	}
	if len(zr.File) > maxArchiveEntries {
		return "", fmt.Errorf("docx contains %d entries (exceeds %d limit)", len(zr.File), maxArchiveEntries)
	}
	remaining := int64(maxArchiveInflateBytes)

	var headers, footers []string
	var docFile *zip.File
	byName := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		byName[f.Name] = f
		if f.Name == "word/document.xml" {
			docFile = f
		} else if strings.HasPrefix(f.Name, "word/header") && strings.HasSuffix(f.Name, ".xml") {
			headers = append(headers, f.Name)
		} else if strings.HasPrefix(f.Name, "word/footer") && strings.HasSuffix(f.Name, ".xml") {
			footers = append(footers, f.Name)
		}
	}
	if docFile == nil {
		return "", fmt.Errorf("docx missing word/document.xml")
	}
	sortNumericStrings(headers)
	sortNumericStrings(footers)

	var sections []string
	for _, h := range headers {
		if b, err := readZipEntryBounded(byName[h], &remaining); err == nil {
			if txt := extractWordXML(b); txt != "" {
				sections = append(sections, txt)
			}
		}
	}
	bodyBytes, err := readZipEntryBounded(docFile, &remaining)
	if err != nil {
		return "", err
	}
	if bodyTxt := extractWordXML(bodyBytes); bodyTxt != "" {
		sections = append(sections, bodyTxt)
	}
	for _, ft := range footers {
		if b, err := readZipEntryBounded(byName[ft], &remaining); err == nil {
			if txt := extractWordXML(b); txt != "" {
				sections = append(sections, txt)
			}
		}
	}
	joined := strings.TrimSpace(strings.Join(sections, "\n\n"))
	if joined == "" {
		return "", fmt.Errorf("no readable text found in docx")
	}
	return joined, nil
}

func extractWordXML(data []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out strings.Builder

	inTable := false
	inCell := false
	var tableRows [][]string
	var curRow []string
	var curBuf strings.Builder

	flushParagraph := func() {
		txt := strings.TrimSpace(curBuf.String())
		curBuf.Reset()
		if txt == "" {
			return
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(txt)
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				flushParagraph()
				inTable = true
				tableRows = nil
			case "tr":
				if inTable {
					curRow = nil
				}
			case "tc":
				if inTable {
					inCell = true
					curBuf.Reset()
				}
			case "tab":
				curBuf.WriteByte(' ')
			case "br":
				if inCell {
					curBuf.WriteByte(' ')
				} else {
					curBuf.WriteByte('\n')
				}
			case "t":
				var s string
				if err := dec.DecodeElement(&s, &t); err == nil {
					curBuf.WriteString(s)
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p":
				if inCell {
					if curBuf.Len() > 0 && !strings.HasSuffix(curBuf.String(), " ") {
						curBuf.WriteByte(' ')
					}
				} else if !inTable {
					flushParagraph()
				}
			case "tc":
				if inTable {
					curRow = append(curRow, cleanTableCell(curBuf.String()))
					curBuf.Reset()
					inCell = false
				}
			case "tr":
				if inTable && len(curRow) > 0 {
					tableRows = append(tableRows, curRow)
					curRow = nil
				}
			case "tbl":
				if inTable && len(tableRows) > 0 {
					if out.Len() > 0 {
						out.WriteString("\n\n")
					}
					writeMarkdownTable(&out, tableRows)
					out.WriteByte('\n')
				}
				tableRows = nil
				inTable = false
			}
		}
	}
	flushParagraph()
	return strings.TrimSpace(out.String())
}

// --- Pure-Go PowerPoint (.pptx) Parser ---

func parsePPTXToMarkdown(raw []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("invalid pptx zip: %w", err)
	}
	if len(zr.File) > maxArchiveEntries {
		return "", fmt.Errorf("pptx contains %d entries (exceeds %d limit)", len(zr.File), maxArchiveEntries)
	}
	byName := make(map[string]*zip.File, len(zr.File))
	var slidePaths []string
	for _, f := range zr.File {
		byName[f.Name] = f
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slidePaths = append(slidePaths, f.Name)
		}
	}
	sortNumericStrings(slidePaths)
	remaining := int64(maxArchiveInflateBytes)

	var out strings.Builder
	for i, sp := range slidePaths {
		b, err := readZipEntryBounded(byName[sp], &remaining)
		if err != nil {
			return "", err
		}
		txt := extractDrawingMLText(b)
		if txt == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		fmt.Fprintf(&out, "### Slide %d\n%s", i+1, txt)
		if out.Len() >= maxConvertedTextBytes {
			break
		}
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", fmt.Errorf("no readable slide text found in pptx")
	}
	return out.String(), nil
}

func extractDrawingMLText(data []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out strings.Builder
	var cur strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				var s string
				if err := dec.DecodeElement(&s, &t); err == nil {
					cur.WriteString(s)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "p" {
				line := strings.TrimSpace(cur.String())
				cur.Reset()
				if line != "" {
					if out.Len() > 0 {
						out.WriteByte('\n')
					}
					out.WriteString(line)
				}
			}
		}
	}
	if line := strings.TrimSpace(cur.String()); line != "" {
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(line)
	}
	return strings.TrimSpace(out.String())
}

// --- Pure-Go Email (.eml) & HTML Parser ---

func parseEMLToText(raw []byte) (string, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("invalid RFC 5322 email: %w", err)
	}
	var out strings.Builder
	for _, hdr := range []string{"From", "To", "Date", "Subject"} {
		if v := strings.TrimSpace(msg.Header.Get(hdr)); v != "" {
			fmt.Fprintf(&out, "%s: %s\n", hdr, decodeMIMEHeader(v))
		}
	}
	out.WriteByte('\n')

	bodyBytes, err := io.ReadAll(io.LimitReader(msg.Body, maxArchiveInflateBytes))
	if err != nil {
		return "", err
	}
	plain, htmlBody, attachments := extractEMLParts(msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), bodyBytes, 0)
	if strings.TrimSpace(plain) != "" {
		out.WriteString(strings.TrimSpace(plain))
	} else if strings.TrimSpace(htmlBody) != "" {
		out.WriteString(stripHTMLToText(htmlBody))
	}
	if len(attachments) > 0 {
		out.WriteString("\n\nAttachments: ")
		out.WriteString(strings.Join(attachments, ", "))
	}
	res := strings.TrimSpace(out.String())
	if res == "" {
		return "", fmt.Errorf("email has no readable headers or body")
	}
	return res, nil
}

func extractEMLParts(contentType, encoding string, body []byte, depth int) (plain, htmlBody string, attachments []string) {
	if depth > 4 {
		return "", "", nil
	}
	mt, params, err := mime.ParseMediaType(contentType)
	if err != nil || mt == "" {
		mt = "text/plain"
	}
	mt = strings.ToLower(mt)
	if strings.HasPrefix(mt, "multipart/") && params["boundary"] != "" {
		mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		for i := 0; i < 64; i++ {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			pb, _ := io.ReadAll(io.LimitReader(p, 4<<20))
			_ = p.Close()
			if fn := p.FileName(); fn != "" {
				attachments = append(attachments, fn)
				continue
			}
			sp, sh, sa := extractEMLParts(p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), pb, depth+1)
			if sp != "" && plain == "" {
				plain = sp
			}
			if sh != "" && htmlBody == "" {
				htmlBody = sh
			}
			attachments = append(attachments, sa...)
		}
		return plain, htmlBody, attachments
	}
	decoded := decodeTransferEncoding(encoding, body)
	switch mt {
	case "text/plain":
		return string(decoded), "", nil
	case "text/html":
		return "", string(decoded), nil
	default:
		return "", "", nil
	}
}

func decodeTransferEncoding(enc string, raw []byte) []byte {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		cleaned := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, raw)
		if out, err := base64.StdEncoding.DecodeString(string(cleaned)); err == nil {
			return out
		}
	case "quoted-printable":
		if out, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(raw))); err == nil {
			return out
		}
	}
	return raw
}

func decodeMIMEHeader(v string) string {
	dec := new(mime.WordDecoder)
	if s, err := dec.DecodeHeader(v); err == nil && s != "" {
		return s
	}
	return v
}

var (
	htmlStripBlockRe = regexp.MustCompile(`(?is)<(script|style|noscript|head|svg)\b[^>]*>.*?</(script|style|noscript|head|svg)>`)
	htmlCommentRe    = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlCellSepRe    = regexp.MustCompile(`(?i)</t[dh]\s*>\s*<t[dh]\b[^>]*>`)
	htmlBlockBreakRe = regexp.MustCompile(`(?i)</?(p|div|tr|li|br|hr|h[1-6]|section|article|header|footer|table|blockquote)\b[^>]*>`)
	htmlAnyTagRe     = regexp.MustCompile(`<[^>]+>`)
	multiSpaceRe     = regexp.MustCompile(`[ \t\f\v]+`)
	multiNewlineRe   = regexp.MustCompile(`\n{3,}`)
)

func stripHTMLToText(raw string) string {
	s := htmlStripBlockRe.ReplaceAllString(raw, " ")
	s = htmlCommentRe.ReplaceAllString(s, " ")
	s = htmlCellSepRe.ReplaceAllString(s, " | ")
	s = htmlBlockBreakRe.ReplaceAllString(s, "\n")
	s = htmlAnyTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(multiSpaceRe.ReplaceAllString(line, " "))
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}
	return strings.TrimSpace(multiNewlineRe.ReplaceAllString(strings.Join(cleaned, "\n"), "\n\n"))
}

// --- Pure-Go CSV / TSV Parser ---

func parseDelimitedToMarkdown(raw []byte, comma rune) string {
	cleaned := stripUTF8BOM(raw)
	r := csv.NewReader(bytes.NewReader(cleaned))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	var rows [][]string
	maxCols := 0
	for len(rows) < maxCSVTableRows {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			// Fallback to raw text if CSV syntax is severely broken.
			return strings.TrimSpace(string(cleaned))
		}
		nonEmpty := false
		for i := range rec {
			rec[i] = cleanTableCell(rec[i])
			if rec[i] != "" {
				nonEmpty = true
			}
		}
		if !nonEmpty {
			continue
		}
		if len(rec) > maxCols {
			maxCols = len(rec)
		}
		rows = append(rows, rec)
	}
	if len(rows) == 0 {
		return strings.TrimSpace(string(cleaned))
	}
	if maxCols > 40 {
		maxCols = 40
	}
	for i := range rows {
		if len(rows[i]) > maxCols {
			rows[i] = rows[i][:maxCols]
		}
		for len(rows[i]) < maxCols {
			rows[i] = append(rows[i], "")
		}
	}
	var out strings.Builder
	writeMarkdownTable(&out, rows)
	return out.String()
}

// --- Shared Table & Ordering Helpers ---

func cleanTableCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "|", "/")
	return strings.TrimSpace(s)
}

func writeMarkdownTable(out *strings.Builder, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	cols := len(rows[0])
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return
	}
	writeRow := func(r []string) {
		out.WriteString("| ")
		for i := 0; i < cols; i++ {
			if i > 0 {
				out.WriteString(" | ")
			}
			if i < len(r) {
				out.WriteString(r[i])
			}
		}
		out.WriteString(" |\n")
	}
	writeRow(rows[0])
	out.WriteString("|")
	for i := 0; i < cols; i++ {
		out.WriteString(" --- |")
	}
	out.WriteByte('\n')
	for _, r := range rows[1:] {
		writeRow(r)
	}
}

var trailingDigitsRe = regexp.MustCompile(`(\d+)\.[^.]+$`)

func sortNumericStrings(paths []string) {
	sort.Slice(paths, func(i, j int) bool {
		mi := trailingDigitsRe.FindStringSubmatch(paths[i])
		mj := trailingDigitsRe.FindStringSubmatch(paths[j])
		if len(mi) == 2 && len(mj) == 2 {
			ni, errI := strconv.Atoi(mi[1])
			nj, errJ := strconv.Atoi(mj[1])
			if errI == nil && errJ == nil && ni != nj {
				return ni < nj
			}
		}
		return paths[i] < paths[j]
	})
}
