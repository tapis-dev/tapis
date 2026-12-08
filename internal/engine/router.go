package engine

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/textnorm"
)

// RouteResult describes an auto-classified and ingested document (or split batch).
type RouteResult struct {
	RoutedPipeline string            `json:"routed_pipeline"`
	Confidence     float64           `json:"confidence"`
	Reason         string            `json:"reason"`
	SplitCount     int               `json:"split_count"`
	Documents      []*DocumentDetail `json:"documents"`
	Document       *DocumentDetail   `json:"document,omitempty"`
}

// IngestWithSplit optionally splits a multi-page PDF batch into standalone pages
// when forceSplit is true or pipeline.source.split_pdf_pages is enabled.
func (e *Engine) IngestWithSplit(ctx context.Context, pipelineName, filename, contentType string, raw []byte, sourceMeta map[string]string, forceSplit bool) ([]*DocumentDetail, error) {
	cfg, ok := e.GetPipeline(pipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not found", pipelineName)
	}
	shouldSplit := forceSplit || cfg.Source.SplitPDFPages
	if !shouldSplit {
		d, err := e.Ingest(ctx, pipelineName, filename, contentType, raw, sourceMeta)
		if err != nil {
			return nil, err
		}
		return []*DocumentDetail{d}, nil
	}

	pagesPerDoc := cfg.Source.SplitPagesPerDoc
	if pagesPerDoc <= 0 {
		pagesPerDoc = 1
	}
	parts, err := extractor.SplitPDFPages(ctx, raw, pagesPerDoc)
	if err != nil {
		return nil, err
	}
	if len(parts) <= 1 {
		d, iErr := e.Ingest(ctx, pipelineName, filename, contentType, raw, sourceMeta)
		if iErr != nil {
			return nil, iErr
		}
		return []*DocumentDetail{d}, nil
	}

	cleanName := sanitizeFilename(filename)
	base := strings.TrimSuffix(cleanName, filepath.Ext(cleanName))
	if base == "" {
		base = "document"
	}
	out := make([]*DocumentDetail, 0, len(parts))
	for i, pageBytes := range parts {
		pageName := fmt.Sprintf("%s_page_%02d.pdf", base, i+1)
		meta := make(map[string]string, len(sourceMeta)+2)
		for k, v := range sourceMeta {
			meta[k] = v
		}
		meta["split_from"] = cleanName
		meta["split_page"] = fmt.Sprintf("%d/%d", i+1, len(parts))
		d, err := e.Ingest(ctx, pipelineName, pageName, "application/pdf", pageBytes, meta)
		if err != nil {
			return out, fmt.Errorf("page %d/%d: %w", i+1, len(parts), err)
		}
		out = append(out, d)
	}
	return out, nil
}

// ClassifyPipeline selects the best registered pipeline purely from declarative YAML metadata:
// 1. `routing.match_keywords` declared in each pipeline YAML (+3 per match)
// 2. Pipeline name and description tokens (+1 per match)
// 3. Declared schema field names (+1 per match)
// Zero region- or industry-specific keywords are hardcoded in the core engine.
func (e *Engine) ClassifyPipeline(ctx context.Context, filename, contentType string, raw []byte) (string, float64, string, error) {
	pipelines := e.ListPipelines()
	if len(pipelines) == 0 {
		return "", 0, "", fmt.Errorf("no pipelines registered")
	}
	if len(pipelines) == 1 {
		return pipelines[0].Pipeline, 1.0, "only registered pipeline", nil
	}

	var corpus strings.Builder
	corpus.WriteString(strings.ToLower(filename))
	corpus.WriteByte(' ')
	for _, qr := range extractor.DecodeQRCodes(ctx, contentType, raw) {
		corpus.WriteString(strings.ToLower(qr))
		corpus.WriteByte(' ')
	}
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "text") || strings.Contains(ct, "svg") || strings.Contains(ct, "json") || strings.Contains(ct, "xml") {
		corpus.WriteString(strings.ToLower(truncateUTF8Bytes(string(raw), 8000)))
	} else if ct == "application/pdf" || bytes.HasPrefix(raw, []byte("%PDF-")) {
		pdfText := extractor.ExtractPDFText(raw)
		corpus.WriteString(strings.ToLower(truncateUTF8Bytes(pdfText, 8000)))
	}
	haystack := strings.ToLower(textnorm.FoldUnicodeText(corpus.String()))

	bestPipe := ""
	bestScore := 0
	tieCount := 0
	bestMatched := make([]string, 0)

	for _, p := range pipelines {
		score := 0
		matched := make([]string, 0, 4)

		for _, kw := range p.Routing.MatchKeywords {
			k := strings.ToLower(strings.TrimSpace(textnorm.FoldUnicodeText(kw)))
			if k != "" && strings.Contains(haystack, k) {
				score += 3
				matched = append(matched, kw)
			}
		}

		metaRaw := strings.ToLower(textnorm.FoldUnicodeText(
			p.Pipeline + " " + p.Description + " " + p.Meta.Title + " " + strings.Join(p.Meta.Tags, " "),
		))
		metaTokens := strings.FieldsFunc(metaRaw, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		seenTok := make(map[string]bool)
		for _, tok := range metaTokens {
			runes := utf8.RuneCountInString(tok)
			minRunes := 3
			if len(tok) > runes { // non-ASCII CJK / Arabic / Hangul / Cyrillic token
				minRunes = 2
			}
			if runes < minRunes || seenTok[tok] {
				continue
			}
			seenTok[tok] = true
			if strings.Contains(haystack, tok) {
				score++
				if len(matched) < 4 {
					matched = append(matched, tok)
				}
			}
		}

		schemaKeys := make([]string, 0, len(p.Schema))
		for field := range p.Schema {
			schemaKeys = append(schemaKeys, field)
		}
		sort.Strings(schemaKeys)
		for _, field := range schemaKeys {
			normalizedField := strings.ReplaceAll(strings.ToLower(field), "_", " ")
			if len(normalizedField) >= 5 && strings.Contains(haystack, normalizedField) {
				score++
				if len(matched) < 4 {
					matched = append(matched, field)
				}
			}
		}

		if score > bestScore {
			bestScore = score
			bestPipe = p.Pipeline
			bestMatched = matched
			tieCount = 1
		} else if score > 0 && score == bestScore {
			tieCount++
		}
	}

	if bestPipe != "" {
		if tieCount > 1 {
			return bestPipe, 0.70, fmt.Sprintf("ambiguous tie across %d workflows (clues: %s)", tieCount, strings.Join(bestMatched, ", ")), nil
		}
		conf := 0.80
		if bestScore >= 6 {
			conf = 0.96
		} else if bestScore >= 3 {
			conf = 0.90
		}
		return bestPipe, conf, fmt.Sprintf("matched declarative clues: %s", strings.Join(bestMatched, ", ")), nil
	}

	return pipelines[0].Pipeline, 0.60, "fallback to first registered pipeline (no declarative keyword clues matched)", nil
}

// RouteAndIngest auto-classifies an incoming document and ingests it (with optional PDF splitting).
// When forceSplit is enabled on a multi-page PDF, Tapis splits the PDF first and classifies each
// page independently so mixed copier batches (e.g. invoice + receipt + delivery order) route to
// their respective pipelines automatically.
func (e *Engine) RouteAndIngest(ctx context.Context, filename, contentType string, raw []byte, sourceMeta map[string]string, forceSplit bool) (*RouteResult, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty document payload")
	}
	if forceSplit && (strings.EqualFold(contentType, "application/pdf") || bytes.HasPrefix(raw, []byte("%PDF-"))) {
		parts, err := extractor.SplitPDFPages(ctx, raw, 1)
		if err != nil {
			return nil, err
		}
		if len(parts) > 1 {
			cleanName := sanitizeFilename(filename)
			base := strings.TrimSuffix(cleanName, filepath.Ext(cleanName))
			if base == "" {
				base = "document"
			}
			docs := make([]*DocumentDetail, 0, len(parts))
			firstPipe, firstReason := "", ""
			firstConf := 0.0
			for i, pageBytes := range parts {
				pageName := fmt.Sprintf("%s_page_%02d.pdf", base, i+1)
				pipeName, conf, reason, cErr := e.ClassifyPipeline(ctx, pageName, "application/pdf", pageBytes)
				if cErr != nil {
					return nil, cErr
				}
				if i == 0 {
					firstPipe, firstConf, firstReason = pipeName, conf, reason
				}
				meta := make(map[string]string, len(sourceMeta)+5)
				for k, v := range sourceMeta {
					meta[k] = v
				}
				meta["auto_routed"] = "true"
				meta["route_reason"] = reason
				meta["split_from"] = cleanName
				meta["split_page"] = fmt.Sprintf("%d/%d", i+1, len(parts))
				if conf < 0.80 {
					meta["_route_ambiguous"] = fmt.Sprintf("Auto-router confidence %.0f%% (%s); verify workflow before syncing", conf*100, reason)
				}
				d, iErr := e.Ingest(ctx, pipeName, pageName, "application/pdf", pageBytes, meta)
				if iErr != nil {
					return nil, fmt.Errorf("page %d/%d: %w", i+1, len(parts), iErr)
				}
				docs = append(docs, d)
			}
			res := &RouteResult{
				RoutedPipeline: firstPipe,
				Confidence:     firstConf,
				Reason:         firstReason,
				SplitCount:     len(docs),
				Documents:      docs,
			}
			if len(docs) > 0 {
				res.Document = docs[0]
			}
			return res, nil
		}
	}

	pipeName, conf, reason, err := e.ClassifyPipeline(ctx, filename, contentType, raw)
	if err != nil {
		return nil, err
	}
	meta := make(map[string]string, len(sourceMeta)+3)
	for k, v := range sourceMeta {
		meta[k] = v
	}
	meta["auto_routed"] = "true"
	meta["route_reason"] = reason
	if conf < 0.80 {
		meta["_route_ambiguous"] = fmt.Sprintf("Auto-router confidence %.0f%% (%s); verify workflow before syncing", conf*100, reason)
	}

	docs, err := e.IngestWithSplit(ctx, pipeName, filename, contentType, raw, meta, forceSplit)
	if err != nil {
		return nil, err
	}
	res := &RouteResult{
		RoutedPipeline: pipeName,
		Confidence:     conf,
		Reason:         reason,
		SplitCount:     len(docs),
		Documents:      docs,
	}
	if len(docs) > 0 {
		res.Document = docs[0]
	}
	return res, nil
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes || maxBytes <= 0 {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
