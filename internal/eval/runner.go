package eval

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/normalizer"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/textnorm"
	"github.com/tapis-dev/tapis/internal/validator"
)

const evalPerDocTimeout = 90 * time.Second

// RunGolden evaluates a candidate ExtractorPlugin against all approved/delivered
// golden documents stored for a pipeline, computing exact field-level accuracy,
// deterministic validator pass rate, token spend, and average latency.
func RunGolden(ctx context.Context, st store.Repository, cfg *pipeline.Config, ext plugin.ExtractorPlugin, modelLabel string, limit int) (*store.EvalRunRecord, error) {
	docs, err := st.ListGoldenDocuments(ctx, cfg.Pipeline, limit)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, fmt.Errorf("no approved/delivered golden documents found for pipeline %q (approve at least 1 document first)", cfg.Pipeline)
	}

	var monthlyCap, baseSpend float64
	if ext.Name() != "demo" {
		if rt, err := st.GetSettings(ctx); err == nil && rt.MonthlyCapUSD > 0 {
			monthlyCap = rt.MonthlyCapUSD
			baseSpend, _ = st.MonthlySpendUSD(ctx)
		}
	}

	var (
		totalFields   int
		matchedFields int
		passedDocs    int
		succeededDocs int
		totalCost     float64
		totalLatency  int64
		results       = make([]map[string]any, 0, len(docs))
	)

	lookup := func(targetPipe, matchField, matchVal string) (map[string]any, bool, error) {
		return st.LookupApprovedField(ctx, targetPipe, matchField, matchVal)
	}

	countExpectedFields := func(doc store.DocumentRecord) int {
		n := 0
		for field, spec := range cfg.Schema {
			if spec.Type == "array" {
				continue
			}
			if _, ok := doc.FinalData[field]; ok {
				n++
			}
		}
		return n
	}

	for _, doc := range docs {
		if err := ctx.Err(); err != nil {
			break
		}
		if monthlyCap > 0 && baseSpend+totalCost >= monthlyCap {
			results = append(results, map[string]any{
				"document_id": doc.ID,
				"filename":    doc.Filename,
				"error":       fmt.Sprintf("stopped early: monthly spend cap reached ($%.4f / $%.4f)", baseSpend+totalCost, monthlyCap),
			})
			break
		}

		raw, err := os.ReadFile(doc.BlobPath)
		if err != nil {
			results = append(results, map[string]any{
				"document_id": doc.ID,
				"filename":    doc.Filename,
				"error":       "original document file unavailable: " + err.Error(),
			})
			totalFields += countExpectedFields(doc)
			continue
		}

		var hints []plugin.CorrectionHint
		if cfg.Extractor.UseVendorMemory && strings.TrimSpace(doc.VendorKey) != "" {
			hints, _ = st.ListVendorHints(ctx, cfg.Pipeline, doc.VendorKey, 3)
		}

		docCtx, cancel := context.WithTimeout(ctx, evalPerDocTimeout)
		res, err := ext.Extract(docCtx, plugin.RawDocument{
			ID:          doc.ID,
			Pipeline:    cfg.Pipeline,
			Filename:    doc.Filename,
			ContentType: doc.ContentType,
			SHA256:      doc.SHA256,
			BlobPath:    doc.BlobPath,
			Bytes:       raw,
		}, cfg.SchemaAsMap(), hints)
		cancel()
		if err != nil {
			results = append(results, map[string]any{
				"document_id": doc.ID,
				"filename":    doc.Filename,
				"error":       err.Error(),
			})
			totalFields += countExpectedFields(doc)
			continue
		}

		// Mirror production normalization & QR decoding before evaluating validators and field accuracy.
		res.Data = normalizer.Apply(cfg, res.Data)
		if qrCodes := extractor.DecodeQRCodes(ctx, doc.ContentType, raw); len(qrCodes) > 0 {
			res.Data["_qr_codes"] = qrCodes
			res.Data["_qr_first"] = qrCodes[0]
		}

		valErrs := validator.EvaluateWithOptions(ctx, cfg, res.Data, validator.Options{Lookup: lookup})
		if len(valErrs) == 0 {
			passedDocs++
		}
		succeededDocs++
		totalCost += res.TokenCostUSD
		totalLatency += res.LatencyMS

		docTotal := 0
		docMatched := 0
		mismatches := make([]map[string]any, 0)
		for field, spec := range cfg.Schema {
			if spec.Type == "array" {
				continue
			}
			expected, ok := doc.FinalData[field]
			if !ok {
				continue
			}
			docTotal++
			totalFields++
			got := res.Data[field]
			if valuesEqual(expected, got, spec.Type) {
				docMatched++
				matchedFields++
			} else {
				expOut := expected
				gotOut := got
				if isEvalPIIField(cfg, field) {
					expOut = maskEvalPII(expected)
					gotOut = maskEvalPII(got)
				}
				mismatches = append(mismatches, map[string]any{
					"field":    field,
					"expected": expOut,
					"got":      gotOut,
				})
			}
		}

		docAcc := 1.0
		if docTotal > 0 {
			docAcc = float64(docMatched) / float64(docTotal)
		}
		results = append(results, map[string]any{
			"document_id":     doc.ID,
			"filename":        doc.Filename,
			"field_accuracy":  docAcc,
			"validator_pass":  len(valErrs) == 0,
			"validation_errs": len(valErrs),
			"cost_usd":        res.TokenCostUSD,
			"latency_ms":      res.LatencyMS,
			"mismatches":      mismatches,
		})
	}

	if len(results) == 0 {
		return nil, fmt.Errorf("no readable golden documents found for pipeline %q", cfg.Pipeline)
	}

	fieldAcc := 0.0
	if totalFields > 0 {
		fieldAcc = float64(matchedFields) / float64(totalFields)
	}
	valPass := float64(passedDocs) / float64(len(results))
	avgLat := int64(0)
	if succeededDocs > 0 {
		avgLat = totalLatency / int64(succeededDocs)
	}

	var idBuf [8]byte
	_, _ = rand.Read(idBuf[:])
	rec := &store.EvalRunRecord{
		ID:            "eval_" + hex.EncodeToString(idBuf[:]),
		PipelineName:  cfg.Pipeline,
		Provider:      ext.Name(),
		Model:         modelLabel,
		SampleCount:   len(results),
		FieldAccuracy: fieldAcc,
		ValidatorPass: valPass,
		TotalCostUSD:  totalCost,
		AvgLatencyMS:  avgLat,
		Results:       results,
	}
	if err := st.SaveEvalRun(ctx, *rec); err != nil {
		return nil, err
	}
	return rec, nil
}

func valuesEqual(a, b any, fieldType string) bool {
	if fieldType == "number" {
		fa, ok1 := parseNum(a)
		fb, ok2 := parseNum(b)
		if ok1 && ok2 {
			return math.Abs(fa-fb) <= 0.01
		}
	}
	sa := strings.TrimSpace(textnorm.FoldUnicodeText(fmt.Sprint(a)))
	sb := strings.TrimSpace(textnorm.FoldUnicodeText(fmt.Sprint(b)))
	return strings.EqualFold(sa, sb)
}

func parseNum(v any) (float64, bool) {
	return textnorm.CleanNumber(v)
}

func isEvalPIIField(cfg *pipeline.Config, field string) bool {
	if cfg == nil {
		return false
	}
	for _, f := range cfg.Compliance.PIIFields {
		if strings.EqualFold(strings.TrimSpace(f), field) {
			return true
		}
	}
	return false
}

func maskEvalPII(v any) string {
	s := strings.TrimSpace(fmt.Sprint(v))
	runes := []rune(s)
	if len(runes) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(runes)-4) + string(runes[len(runes)-4:])
}
