package extractor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// SplitPDFPages splits a multi-page PDF batch (e.g. a 30-page copier scan of invoices)
// into standalone PDF byte slices of `pagesPerDoc` pages each using pure-Go pdfcpu.
// Non-PDFs or single-document PDFs are returned unchanged as a 1-element slice.
func SplitPDFPages(ctx context.Context, raw []byte, pagesPerDoc int) ([][]byte, error) {
	if ctx == nil {
		ctx = context.Background()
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
	if err != nil || pageCount <= pagesPerDoc {
		return [][]byte{raw}, nil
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
	sort.Strings(paths)
	if len(paths) == 0 {
		return [][]byte{raw}, nil
	}

	pages := make([][]byte, 0, len(paths))
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		pages = append(pages, b)
	}
	return pages, nil
}
