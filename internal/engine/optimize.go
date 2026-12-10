package engine

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/store"
	"gopkg.in/yaml.v3"
)

const AutoSelfCorrectionReviewer = "auto-self-correction"

// FieldErrorInsight summarizes cross-vendor recurring extraction mistakes for a single schema field.
type FieldErrorInsight struct {
	Field           string   `json:"field"`
	CorrectionCount int      `json:"correction_count"`
	DistinctVendors int      `json:"distinct_vendors"`
	Recurring       bool     `json:"recurring"`
	SampleNotes     []string `json:"sample_notes,omitempty"`
	SuggestedAction string   `json:"suggested_action"`
}

// OptimizeInstructionsRequest controls optional model overrides for Eval-guided prompt optimization.
type OptimizeInstructionsRequest struct {
	Provider        string `json:"provider,omitempty"`
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

// OptimizeInstructionsResult returns a human-reviewable instruction improvement proposal derived
// from golden Eval mismatches and cross-vendor recurring corrections (never auto-applied).
type OptimizeInstructionsResult struct {
	Pipeline             string              `json:"pipeline"`
	AlreadyOptimal       bool                `json:"already_optimal"`
	CurrentInstructions  string              `json:"current_instructions"`
	ProposedInstructions string              `json:"proposed_instructions"`
	ProposedYAML         string              `json:"proposed_yaml,omitempty"`
	Rationale            string              `json:"rationale"`
	TargetedFields       []string            `json:"targeted_fields"`
	EvalRunID            string              `json:"eval_run_id,omitempty"`
	EvalAccuracyBefore   float64             `json:"eval_accuracy_before,omitempty"`
	Insights             []FieldErrorInsight `json:"insights,omitempty"`
	Model                string              `json:"model,omitempty"`
	TokenCostUSD         float64             `json:"token_cost_usd,omitempty"`
	LatencyMS            int64               `json:"latency_ms"`
}

// maybeRecordSelfCorrectionMemory promotes a deterministically verified self-correction pass
// (Attempt 1 failed validation -> Attempt 2 passed ALL validators & confidence with zero security flags)
// into a deduplicated, PII-masked, auditable vendor memory rule so future documents from the same
// vendor pass on Attempt 1 without paying double API cost.
func (e *Engine) maybeRecordSelfCorrectionMemory(
	ctx context.Context,
	cfg *pipeline.Config,
	docID, vendorKey string,
	attempt1Data, attempt2Data map[string]any,
	resolvedErrs []plugin.ValidationError,
) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TAPIS_DISABLE_AUTO_LEARNING")), "true") {
		return
	}
	vk := strings.TrimSpace(vendorKey)
	if cfg == nil || !cfg.Extractor.UseVendorMemory || vk == "" || vk == "default_vendor" || len(resolvedErrs) == 0 {
		return
	}
	// Never auto-learn from quarantined documents.
	if flags, ok := attempt2Data["_security_flags"]; ok && flags != nil {
		return
	}
	// Restrict auto-learned diffs strictly to scalar fields implicated by the resolved deterministic rules
	// so unverified free-text or arbitrary array edits are never promoted automatically.
	implicated := collectImplicatedFields(cfg, resolvedErrs)
	rawDiffs := computeDiffFields(attempt1Data, attempt2Data)
	diffFields := make([]string, 0, len(rawDiffs))
	for _, f := range rawDiffs {
		if strings.HasPrefix(f, "_") || !implicated[f] {
			continue
		}
		if spec, ok := cfg.Schema[f]; ok && spec.Type == "array" {
			continue
		}
		diffFields = append(diffFields, f)
	}
	if len(diffFields) == 0 {
		return
	}
	sort.Strings(diffFields)
	diffSig := strings.Join(diffFields, ",")

	// Deduplicate against existing auto-learned rules for the same vendor and fields.
	if existing, err := e.store.ListCorrectionsFiltered(ctx, cfg.Pipeline, vk, 20); err == nil {
		for _, rec := range existing {
			if rec.Reviewer != AutoSelfCorrectionReviewer {
				continue
			}
			cp := append([]string(nil), rec.DiffFields...)
			sort.Strings(cp)
			if strings.Join(cp, ",") == diffSig {
				return
			}
		}
	}

	ruleNames := make([]string, 0, len(resolvedErrs))
	seenRule := make(map[string]bool)
	for _, ve := range resolvedErrs {
		if ve.Rule != "" && !seenRule[ve.Rule] {
			seenRule[ve.Rule] = true
			ruleNames = append(ruleNames, ve.Rule)
		}
	}
	note := "Auto-learned after deterministic self-correction passed all checks"
	if len(ruleNames) > 0 {
		note = fmt.Sprintf("Auto-learned after deterministic self-correction resolved: %s", strings.Join(ruleNames, ", "))
	}

	cor := store.CorrectionRecord{
		ID:           newID("cor"),
		PipelineName: cfg.Pipeline,
		VendorKey:    vendorKey,
		DocumentID:   docID,
		BeforeData:   MaskPII(cfg, attempt1Data),
		AfterData:    MaskPII(cfg, attempt2Data),
		DiffFields:   diffFields,
		Note:         note,
		Reviewer:     AutoSelfCorrectionReviewer,
	}
	if err := e.store.SaveCorrection(ctx, cor); err == nil {
		e.recordAudit(ctx, cfg.Pipeline, docID, "self_correction_rule_learned", "system", "system", map[string]any{
			"correction_id": cor.ID,
			"vendor_key":    vendorKey,
			"diff_fields":   diffFields,
			"rules":         ruleNames,
		})
	}
}

// GetPipelineFieldInsights aggregates cross-vendor recurring extraction mistakes from saved
// corrections at zero LLM cost so operators can spot systemic field ambiguity early.
func (e *Engine) GetPipelineFieldInsights(ctx context.Context, pipelineName string) ([]FieldErrorInsight, error) {
	recs, err := e.store.ListCorrectionsFiltered(ctx, pipelineName, "", 500)
	if err != nil {
		return nil, err
	}
	type agg struct {
		count   int
		vendors map[string]bool
		notes   []string
		seen    map[string]bool
	}
	byField := make(map[string]*agg)
	for _, rec := range recs {
		vk := strings.TrimSpace(rec.VendorKey)
		if vk == "" || vk == "default_vendor" {
			vk = "unknown"
		} else if toks := EntityFingerprintTokens(vk); len(toks) > 0 {
			vk = strings.Join(toks, "_")
		}
		note := sanitizeInsightNote(rec.Note)
		if rec.Reviewer == AutoSelfCorrectionReviewer {
			note = ""
		}
		for _, f := range rec.DiffFields {
			f = strings.TrimSpace(f)
			if f == "" || strings.HasPrefix(f, "_") {
				continue
			}
			a, ok := byField[f]
			if !ok {
				a = &agg{vendors: map[string]bool{}, seen: map[string]bool{}}
				byField[f] = a
			}
			a.count++
			a.vendors[vk] = true
			if note != "" && !a.seen[note] && len(a.notes) < 3 {
				a.seen[note] = true
				a.notes = append(a.notes, note)
			}
		}
	}

	out := make([]FieldErrorInsight, 0, len(byField))
	for field, a := range byField {
		dv := len(a.vendors)
		recurring := dv >= 3 || (dv >= 2 && a.count >= 3)
		action := fmt.Sprintf("Monitored: corrected %d time(s) across %d vendor(s).", a.count, dv)
		if recurring {
			action = fmt.Sprintf("Recurring across %d vendors (%d fixes). Add an explicit rule for %q in pipeline extractor.instructions.", dv, a.count, field)
		}
		out = append(out, FieldErrorInsight{
			Field:           field,
			CorrectionCount: a.count,
			DistinctVendors: dv,
			Recurring:       recurring,
			SampleNotes:     a.notes,
			SuggestedAction: action,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DistinctVendors != out[j].DistinctVendors {
			return out[i].DistinctVendors > out[j].DistinctVendors
		}
		if out[i].CorrectionCount != out[j].CorrectionCount {
			return out[i].CorrectionCount > out[j].CorrectionCount
		}
		return out[i].Field < out[j].Field
	})
	return out, nil
}

// OptimizeInstructions analyzes the latest Eval run mismatches and cross-vendor recurring
// corrections to propose a surgical update to extractor.instructions (never auto-applied).
func (e *Engine) OptimizeInstructions(ctx context.Context, pipelineName string, req OptimizeInstructionsRequest) (*OptimizeInstructionsResult, error) {
	cfg, ok := e.GetPipeline(pipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not registered", pipelineName)
	}
	start := time.Now()
	insights, err := e.GetPipelineFieldInsights(ctx, pipelineName)
	if err != nil {
		return nil, fmt.Errorf("load field insights: %w", err)
	}
	evalRuns, err := e.store.ListEvalRuns(ctx, pipelineName, 1)
	if err != nil {
		return nil, fmt.Errorf("load latest eval run: %w", err)
	}

	type mismatchSample struct {
		Field    string
		Got      string
		Expected string
	}
	mismatchCounts := map[string]int{}
	mismatchSamples := make([]mismatchSample, 0, 12)
	evalRunID := ""
	evalAcc := 0.0
	if len(evalRuns) > 0 {
		latest := evalRuns[0]
		evalRunID = latest.ID
		evalAcc = latest.FieldAccuracy
		for _, dr := range latest.Results {
			rawMM, ok := dr["mismatches"].([]any)
			if !ok {
				continue
			}
			for _, item := range rawMM {
				mm, ok := item.(map[string]any)
				if !ok {
					continue
				}
				field := strings.TrimSpace(fmt.Sprint(mm["field"]))
				if field == "" || field == "<nil>" || strings.HasPrefix(field, "_") {
					continue
				}
				mismatchCounts[field]++
				if len(mismatchSamples) < 12 {
					gotVal := fmt.Sprint(mm["got"])
					expVal := fmt.Sprint(mm["expected"])
					if isPIIField(cfg, field) {
						gotVal = maskPIIValue(gotVal)
						expVal = maskPIIValue(expVal)
					}
					mismatchSamples = append(mismatchSamples, mismatchSample{
						Field:    field,
						Got:      gotVal,
						Expected: expVal,
					})
				}
			}
		}
	}

	targetSet := map[string]int{}
	for f, c := range mismatchCounts {
		targetSet[f] += c * 2
	}
	for _, ins := range insights {
		if ins.Recurring || ins.CorrectionCount >= 2 {
			targetSet[ins.Field] += ins.CorrectionCount
		}
	}
	targeted := make([]string, 0, len(targetSet))
	for f := range targetSet {
		targeted = append(targeted, f)
	}
	sort.Slice(targeted, func(i, j int) bool {
		if targetSet[targeted[i]] != targetSet[targeted[j]] {
			return targetSet[targeted[i]] > targetSet[targeted[j]]
		}
		return targeted[i] < targeted[j]
	})

	currentInst := strings.TrimSpace(cfg.Extractor.Instructions)
	if len(targeted) == 0 {
		return &OptimizeInstructionsResult{
			Pipeline:             pipelineName,
			AlreadyOptimal:       true,
			CurrentInstructions:  currentInst,
			ProposedInstructions: currentInst,
			Rationale:            "No eval mismatches or recurring multi-vendor field corrections found. Current instructions are already performing cleanly.",
			TargetedFields:       []string{},
			EvalRunID:            evalRunID,
			EvalAccuracyBefore:   evalAcc,
			Insights:             insights,
			LatencyMS:            time.Since(start).Milliseconds(),
		}, nil
	}

	extPlugin, resolvedModel, err := e.SelectExtractorCheckedWithOptions(ctx, cfg, ExtractorSelectOptions{
		Provider:        req.Provider,
		Model:           req.Model,
		ReasoningEffort: req.ReasoningEffort,
	})
	if err != nil {
		return nil, err
	}
	if err := e.CheckMonthlyCap(ctx, extPlugin); err != nil {
		return nil, err
	}

	// Build a concise diagnostic dossier for the model (or deterministic Demo synthesizer).
	var dossier strings.Builder
	fmt.Fprintf(&dossier, "Pipeline: %s (%s)\n", cfg.Pipeline, cfg.Description)
	if currentInst != "" {
		fmt.Fprintf(&dossier, "Current extractor.instructions:\n%s\n\n", currentInst)
	} else {
		dossier.WriteString("Current extractor.instructions: (empty)\n\n")
	}
	if len(mismatchSamples) > 0 {
		fmt.Fprintf(&dossier, "Latest Eval Run (%s, field_accuracy=%.1f%%) mismatches:\n", evalRunID, evalAcc*100)
		for _, s := range mismatchSamples {
			fmt.Fprintf(&dossier, "- Field %q: model extracted %q instead of expected %q\n", s.Field, s.Got, s.Expected)
		}
		dossier.WriteString("\n")
	}
	if len(insights) > 0 {
		dossier.WriteString("Cross-vendor recurring corrections:\n")
		for i, ins := range insights {
			if i >= 8 {
				break
			}
			fmt.Fprintf(&dossier, "- Field %q: corrected %d times across %d distinct vendors", ins.Field, ins.CorrectionCount, ins.DistinctVendors)
			if len(ins.SampleNotes) > 0 {
				fmt.Fprintf(&dossier, " (notes: %s)", strings.Join(ins.SampleNotes, "; "))
			}
			dossier.WriteString("\n")
		}
	}

	if extPlugin.Name() == "demo" {
		proposed := buildDeterministicInstructionsPatch(currentInst, targeted, insights)
		proposedYAML, yamlErr := applyInstructionsToYAML(cfg, proposed)
		if yamlErr != nil {
			return nil, fmt.Errorf("compile optimized pipeline YAML: %w", yamlErr)
		}
		return &OptimizeInstructionsResult{
			Pipeline:             pipelineName,
			CurrentInstructions:  currentInst,
			ProposedInstructions: proposed,
			ProposedYAML:         proposedYAML,
			Rationale:            fmt.Sprintf("Synthesized targeted guidance for %d recurring/mismatched field(s) (%s) in Demo mode. Review and re-run Accuracy Benchmark after saving.", len(targeted), strings.Join(targeted, ", ")),
			TargetedFields:       targeted,
			EvalRunID:            evalRunID,
			EvalAccuracyBefore:   evalAcc,
			Insights:             insights,
			Model:                "tapis-demo-v1",
			LatencyMS:            time.Since(start).Milliseconds(),
		}, nil
	}

	if e.ingestSem != nil {
		select {
		case e.ingestSem <- struct{}{}:
			defer func() { <-e.ingestSem }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	optSchema := map[string]any{
		"_instructions": `TASK: You are optimizing Tapis extractor.instructions for higher field extraction accuracy based on deterministic Eval mismatches and cross-vendor human corrections.
Return JSON with "data": { "proposed_instructions": "<concise plain-text bullet rules, max 12 lines>", "rationale": "<1-2 sentence explanation>" } and "confidences": { "proposed_instructions": 0.95, "rationale": 0.95 }.
RULES:
- Preserve all valid existing extractor.instructions rules.
- Add crisp, concrete, vendor-neutral extraction rules specifically fixing the listed failing fields (formatting, where to read on page, avoiding field swaps).
- NEVER invent fake values, NEVER weaken deterministic math/validation, and NEVER include sensitive PII.`,
		"proposed_instructions": map[string]any{"type": "string", "required": true},
		"rationale":             map[string]any{"type": "string", "required": true},
	}

	res, err := extPlugin.Extract(ctx, plugin.RawDocument{
		ID:          "optimize_" + pipelineName,
		Pipeline:    pipelineName,
		Filename:    "eval_mismatch_report.txt",
		ContentType: "text/plain",
		Bytes:       []byte(dossier.String()),
	}, optSchema, nil)
	if err != nil {
		return nil, fmt.Errorf("instruction optimizer extract: %w", err)
	}
	if res.TokenCostUSD > 0 {
		_ = e.store.RecordUsage(ctx, store.UsageRecord{
			Source:       "instruction_optimize",
			PipelineName: pipelineName,
			Model:        firstNonEmpty(res.Model, resolvedModel),
			TokenCostUSD: res.TokenCostUSD,
		})
	}

	proposed := strings.TrimSpace(fmt.Sprint(res.Data["proposed_instructions"]))
	if proposed == "" || proposed == "<nil>" || len(extractor.ScanPromptInjection("instructions.txt", "text/plain", nil, proposed)) > 0 {
		proposed = buildDeterministicInstructionsPatch(currentInst, targeted, insights)
	}
	if len(proposed) > 2000 {
		proposed = strings.TrimSpace(proposed[:2000])
	}
	rationale := strings.TrimSpace(fmt.Sprint(res.Data["rationale"]))
	if rationale == "" || rationale == "<nil>" {
		rationale = fmt.Sprintf("Generated targeted extraction rules for: %s.", strings.Join(targeted, ", "))
	}
	proposedYAML, yamlErr := applyInstructionsToYAML(cfg, proposed)
	if yamlErr != nil {
		return nil, fmt.Errorf("compile optimized pipeline YAML: %w", yamlErr)
	}

	return &OptimizeInstructionsResult{
		Pipeline:             pipelineName,
		CurrentInstructions:  currentInst,
		ProposedInstructions: proposed,
		ProposedYAML:         proposedYAML,
		Rationale:            rationale,
		TargetedFields:       targeted,
		EvalRunID:            evalRunID,
		EvalAccuracyBefore:   evalAcc,
		Insights:             insights,
		Model:                firstNonEmpty(res.Model, resolvedModel),
		TokenCostUSD:         res.TokenCostUSD,
		LatencyMS:            time.Since(start).Milliseconds(),
	}, nil
}

func isPIIField(cfg *pipeline.Config, field string) bool {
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

func collectImplicatedFields(cfg *pipeline.Config, errs []plugin.ValidationError) map[string]bool {
	out := make(map[string]bool, len(errs)*2)
	failedRules := make(map[string]bool, len(errs))
	for _, ve := range errs {
		if f := strings.TrimSpace(ve.Field); f != "" {
			if idx := strings.IndexAny(f, "[."); idx > 0 {
				f = f[:idx]
			}
			out[f] = true
		}
		if r := strings.TrimSpace(ve.Rule); r != "" {
			failedRules[r] = true
		}
	}
	if cfg != nil {
		for _, r := range cfg.Validators {
			if !failedRules[r.Name] {
				continue
			}
			if r.Field != "" {
				out[r.Field] = true
			}
			if r.TargetField != "" {
				out[r.TargetField] = true
			}
			if r.DenominatorField != "" {
				out[r.DenominatorField] = true
			}
			for _, lf := range r.LeftFields {
				if lf != "" {
					out[lf] = true
				}
			}
			for _, sf := range r.SubtractFields {
				if sf != "" {
					out[sf] = true
				}
			}
		}
	}
	return out
}

func sanitizeInsightNote(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	if runes := []rune(s); len(runes) > 180 {
		s = strings.TrimSpace(string(runes[:180]))
	}
	if len(extractor.ScanPromptInjection("note.txt", "text/plain", nil, s)) > 0 {
		return ""
	}
	return s
}

func buildDeterministicInstructionsPatch(current string, targeted []string, insights []FieldErrorInsight) string {
	var b strings.Builder
	if current != "" {
		b.WriteString(current)
		if !strings.HasSuffix(current, "\n") {
			b.WriteString("\n")
		}
	}
	insMap := make(map[string]FieldErrorInsight, len(insights))
	for _, ins := range insights {
		insMap[ins.Field] = ins
	}
	lowerCur := strings.ToLower(current)
	for _, f := range targeted {
		var line string
		if ins, ok := insMap[f]; ok && len(ins.SampleNotes) > 0 {
			if safe := sanitizeInsightNote(ins.SampleNotes[0]); safe != "" {
				line = fmt.Sprintf("- For %q: %s", f, safe)
			}
		}
		if line == "" {
			line = fmt.Sprintf("- Double-check %q carefully against the printed document totals and labels before finalizing.", f)
		}
		if strings.Contains(lowerCur, strings.ToLower(line)) {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

// applyInstructionsToYAML returns a compiler-verified copy of cfg's YAML with extractor.instructions updated.
func applyInstructionsToYAML(cfg *pipeline.Config, newInstructions string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("nil pipeline config")
	}
	var root yaml.Node
	src := strings.TrimSpace(cfg.RawYAML)
	if src != "" && yaml.Unmarshal([]byte(src), &root) == nil && len(root.Content) > 0 {
		doc := root.Content[0]
		if doc.Kind == yaml.MappingNode {
			var extNode *yaml.Node
			for i := 0; i+1 < len(doc.Content); i += 2 {
				if doc.Content[i].Value == "extractor" && doc.Content[i+1].Kind == yaml.MappingNode {
					extNode = doc.Content[i+1]
					break
				}
			}
			if extNode == nil {
				extNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				doc.Content = append(doc.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "extractor"},
					extNode,
				)
			}
			// Convert flow-style extractor maps ({ provider: auto }) to block style so literal blocks serialize validly.
			extNode.Style = 0
			updated := false
			for i := 0; i+1 < len(extNode.Content); i += 2 {
				if extNode.Content[i].Value == "instructions" {
					extNode.Content[i+1].Kind = yaml.ScalarNode
					extNode.Content[i+1].Tag = "!!str"
					extNode.Content[i+1].Style = yaml.LiteralStyle
					extNode.Content[i+1].Value = newInstructions
					updated = true
					break
				}
			}
			if !updated {
				extNode.Content = append(extNode.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "instructions"},
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.LiteralStyle, Value: newInstructions},
				)
			}
			if out, err := yaml.Marshal(&root); err == nil {
				if _, parseErr := pipeline.Parse(out); parseErr == nil {
					return string(out), nil
				}
			}
		}
	}
	cp := *cfg
	cp.RawYAML = ""
	cp.Extractor.Instructions = newInstructions
	out, err := yaml.Marshal(&cp)
	if err != nil {
		return "", err
	}
	if _, parseErr := pipeline.Parse(out); parseErr != nil {
		return "", parseErr
	}
	return string(out), nil
}
