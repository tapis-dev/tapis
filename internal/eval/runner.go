package eval

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/validator"
)

// RunGolden evaluates a candidate ExtractorPlugin against all approved/delivered
// golden documents stored for a pipeline, computing exact field-level accuracy,
// deterministic validator pass rate, token spend, and average latency.
func RunGolden(ctx context.Context, st *store.Store, cfg *pipeline.Config, ext plugin.ExtractorPlugin, modelLabel string, limit int) (*store.EvalRunRecord, error) {
	docs, err := st.ListGoldenDocuments(ctx, cfg.Pipeline, limit)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, fmt.Errorf("no approved/delivered golden documents found for pipeline %q (approve at least 1 document first)", cfg.Pipeline)
	}

	var (
		totalFields   int
		matchedFields int
		passedDocs    int
		totalCost     float64
		totalLatency  int64
		results       = make([]map[string]any, 0, len(docs))
	)

	lookup := func(targetPipe, matchField, matchVal string) (map[string]any, bool, error) {
		return st.LookupApprovedField(ctx, targetPipe, matchField, matchVal)
	}

	for _, doc := range docs {
		raw, err := os.ReadFile(doc.BlobPath)
		if err != nil {
			continue
		}
		hints, _ := st.ListVendorHints(ctx, cfg.Pipeline, doc.VendorKey, 3)
		res, err := ext.Extract(ctx, plugin.RawDocument{
			ID:          doc.ID,
			Pipeline:    cfg.Pipeline,
			Filename:    doc.Filename,
			ContentType: doc.ContentType,
			SHA256:      doc.SHA256,
			BlobPath:    doc.BlobPath,
			Bytes:       raw,
		}, cfg.SchemaAsMap(), hints)
		if err != nil {
			results = append(results, map[string]any{
				"document_id": doc.ID,
				"filename":    doc.Filename,
				"error":       err.Error(),
			})
			continue
		}

		valErrs := validator.EvaluateWithLookup(cfg, res.Data, lookup)
		if len(valErrs) == 0 {
			passedDocs++
		}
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
				mismatches = append(mismatches, map[string]any{
					"field":    field,
					"expected": expected,
					"got":      got,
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

	fieldAcc := 0.0
	if totalFields > 0 {
		fieldAcc = float64(matchedFields) / float64(totalFields)
	}
	valPass := 0.0
	avgLat := int64(0)
	if len(results) > 0 {
		valPass = float64(passedDocs) / float64(len(results))
		avgLat = totalLatency / int64(len(results))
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
	return strings.EqualFold(strings.TrimSpace(fmt.Sprint(a)), strings.TrimSpace(fmt.Sprint(b)))
}

func parseNum(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(t), ",", ""), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
