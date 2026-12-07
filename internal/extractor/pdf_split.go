package extractor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

const (
	// MaxSplitPages caps PDF batch splitting to defend against PDF page-bomb DoS and runaway AI spend.
	MaxSplitPages = 50
	// MaxTotalSplitBytes caps cumulative split PDF bytes kept in memory.
	MaxTotalSplitBytes = 100 << 20 // 100 MiB
)

var splitPageNumRe = regexp.MustCompile(`_(\d+)(?:-\d+)?\.pdf$`)

// SplitPDFPages splits a multi-page PDF batch (e.g. a copier scan of invoices)
// into standalone PDF byte slices of `pagesPerDoc` pages each using pure-Go pdfcpu.
// Non-PDFs or single-document PDFs are returned unchanged as a 1-element slice.
func SplitPDFPages(ctx context.Context, raw []byte, pagesPerDoc int) ([][]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(raw) == 0 || !bytes.HasPrefix(raw, []byte("%PDF-")) {
		return [][]byte{raw}, nil
	}
	if pagesPerDoc <= 0 {
		pagesPerDoc = 1
	}

	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed

	pageCount, err := pdfapi.PageCount(ctx, bytes.NewReader(raw), conf)
	if err != nil {
		return nil, fmt.Errorf("inspect pdf page count: %w", err)
	}
	if pageCount <= pagesPerDoc {
		return [][]byte{raw}, nil
	}
	if pageCount > MaxSplitPages {
		return nil, fmt.Errorf("pdf has %d pages which exceeds max split limit of %d pages", pageCount, MaxSplitPages)
	}

	tmpDir, err := os.MkdirTemp("", "tapis-split-*")
	if err != nil {
		return nil, fmt.Errorf("create split temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "batch.pdf")
	outDir := filepath.Join(tmpDir, "out")
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(inPath, raw, 0o600); err != nil {
		return nil, err
	}

	if err := pdfapi.SplitFile(ctx, inPath, outDir, pagesPerDoc, conf); err != nil {
		return nil, fmt.Errorf("pdfcpu split: %w", err)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".pdf") {
			paths = append(paths, filepath.Join(outDir, e.Name()))
		}
	}
	// Sort numerically by extracted start page number so batch_10.pdf follows batch_9.pdf (never batch_1.pdf).
	sort.Slice(paths, func(i, j int) bool {
		ni := extractSplitPageIndex(paths[i])
		nj := extractSplitPageIndex(paths[j])
		if ni != nj {
			return ni < nj
		}
		return paths[i] < paths[j]
	})
	if len(paths) == 0 {
		return [][]byte{raw}, nil
	}

	pages := make([][]byte, 0, len(paths))
	totalBytes := 0
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		totalBytes += len(b)
		if totalBytes > MaxTotalSplitBytes {
			return nil, fmt.Errorf("split pdf output exceeds %d MiB safety limit", MaxTotalSplitBytes>>20)
		}
		pages = append(pages, b)
	}
	return pages, nil
}

func extractSplitPageIndex(path string) int {
	base := strings.ToLower(filepath.Base(path))
	m := splitPageNumRe.FindStringSubmatch(base)
	if len(m) >= 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}
	return 0
}
