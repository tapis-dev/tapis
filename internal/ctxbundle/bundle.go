package ctxbundle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
	"gopkg.in/yaml.v3"
)

const (
	BundleFormatVersion = "tapis-interoperable-context/v1"
	maxImportFileBytes  = 16 << 20 // 16 MiB safety cap per file
)

// Manifest describes a plain-text, sovereign Tapis context bundle on disk.
type Manifest struct {
	Format          string   `json:"format"`
	ExportedAt      string   `json:"exported_at"`
	TapisVersion    string   `json:"tapis_version"`
	Pipelines       []string `json:"pipelines"`
	VendorRuleCount int      `json:"vendor_rule_count"`
	RecordCount     int      `json:"record_count"`
	PIIMasked       bool     `json:"pii_masked"`
	SecretsRedacted bool     `json:"secrets_redacted"`
}

// ExportOptions controls what is written into an open context directory.
type ExportOptions struct {
	OutDir         string
	Version        string
	PipelineFilter string // optional single pipeline name
	IncludeRecords bool   // export DELIVERED records as open JSONL per pipeline
	IncludePII     bool   // default false: mask compliance.pii_fields
	IncludeSecrets bool   // default false: redact inline sink DSN and headers
}

// ExportResult summarizes what was exported to disk.
type ExportResult struct {
	OutDir          string   `json:"out_dir"`
	Pipelines       []string `json:"pipelines"`
	VendorRuleCount int      `json:"vendor_rule_count"`
	RecordCount     int      `json:"record_count"`
	PIIMasked       bool     `json:"pii_masked"`
	SecretsRedacted bool     `json:"secrets_redacted"`
}

// ImportOptions controls how an open context directory is loaded into a Tapis store.
type ImportOptions struct {
	Dir    string
	DryRun bool
}

// ImportResult summarizes pipelines and vendor learning rules imported from a bundle.
type ImportResult struct {
	Dir             string   `json:"dir"`
	DryRun          bool     `json:"dry_run"`
	Pipelines       []string `json:"pipelines"`
	VendorRuleCount int      `json:"vendor_rule_count"`
}

// MaskCorrectionPII returns a copy of rec with compliance.pii_fields masked on BeforeData and AfterData.
func MaskCorrectionPII(cfg *pipeline.Config, rec store.CorrectionRecord) store.CorrectionRecord {
	cp := rec
	if cfg != nil && len(cfg.Compliance.PIIFields) > 0 {
		cp.BeforeData = engine.MaskPII(cfg, rec.BeforeData)
		cp.AfterData = engine.MaskPII(cfg, rec.AfterData)
	}
	return cp
}

// RenderVendorRulesMarkdown produces a clean, LLM- and human-readable Markdown sheet
// of all learned vendor conventions for a pipeline so any external agent or knowledge base can consume it.
func RenderVendorRulesMarkdown(pipelineName string, rules []store.CorrectionRecord) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Vendor Learning Rules: `%s`\n\n", pipelineName))
	if len(rules) == 0 {
		b.WriteString("_No vendor learning rules recorded yet for this pipeline._\n")
		return b.String()
	}

	grouped := make(map[string][]store.CorrectionRecord)
	vendors := make([]string, 0)
	for _, r := range rules {
		vk := strings.TrimSpace(r.VendorKey)
		if vk == "" {
			vk = "(unassigned)"
		}
		if _, seen := grouped[vk]; !seen {
			vendors = append(vendors, vk)
		}
		grouped[vk] = append(grouped[vk], r)
	}
	sort.Strings(vendors)

	b.WriteString(fmt.Sprintf("Total rules: **%d** across **%d** vendor(s). All configured `compliance.pii_fields` are masked.\n\n", len(rules), len(vendors)))
	for _, vk := range vendors {
		b.WriteString(fmt.Sprintf("## Vendor: `%s`\n\n", vk))
		for _, r := range grouped[vk] {
			fields := r.DiffFields
			if len(fields) == 0 {
				b.WriteString(fmt.Sprintf("- **Rule `%s`** (%s, reviewer: `%s`): ", r.ID, r.CreatedAt, r.Reviewer))
				if strings.TrimSpace(r.Note) != "" {
					b.WriteString(r.Note)
				} else {
					b.WriteString("general vendor correction")
				}
				b.WriteString("\n")
				continue
			}
			for _, f := range fields {
				beforeVal := formatCompactJSON(r.BeforeData[f])
				afterVal := formatCompactJSON(r.AfterData[f])
				b.WriteString(fmt.Sprintf("- **`%s`**: `%s` -> `%s`", f, beforeVal, afterVal))
				if strings.TrimSpace(r.Note) != "" {
					b.WriteString(fmt.Sprintf(" (note: %s)", r.Note))
				}
				b.WriteString(fmt.Sprintf(" _(rule `%s`, %s)_\n", r.ID, r.CreatedAt))
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Export writes Tapis pipelines, vendor learning rules (JSON + Markdown), an agent-ready CONTEXT.md,
// manifest.json, and optional DELIVERED JSONL records into a plain-text sovereign directory.
func Export(ctx context.Context, st store.Repository, eng *engine.Engine, opts ExportOptions) (*ExportResult, error) {
	outDir := filepath.Clean(strings.TrimSpace(opts.OutDir))
	if outDir == "" || outDir == "." {
		return nil, errors.New("output directory (--out) is required")
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = "dev"
	}

	allPipes := eng.ListPipelines()
	filter := strings.TrimSpace(opts.PipelineFilter)
	pipes := make([]*pipeline.Config, 0, len(allPipes))
	for _, p := range allPipes {
		if filter != "" && p.Pipeline != filter {
			continue
		}
		pipes = append(pipes, p)
	}
	if filter != "" && len(pipes) == 0 {
		return nil, fmt.Errorf("pipeline %q not found", filter)
	}
	sort.Slice(pipes, func(i, j int) bool { return pipes[i].Pipeline < pipes[j].Pipeline })

	pipesDir := filepath.Join(outDir, "pipelines")
	rulesDir := filepath.Join(outDir, "vendor_rules")
	if err := os.MkdirAll(pipesDir, 0o755); err != nil {
		return nil, fmt.Errorf("create pipelines dir: %w", err)
	}
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		return nil, fmt.Errorf("create vendor_rules dir: %w", err)
	}
	var recordsDir string
	if opts.IncludeRecords {
		recordsDir = filepath.Join(outDir, "records")
		if err := os.MkdirAll(recordsDir, 0o755); err != nil {
			return nil, fmt.Errorf("create records dir: %w", err)
		}
	}

	pipeNames := make([]string, 0, len(pipes))
	rulesByPipeline := make(map[string][]store.CorrectionRecord, len(pipes))
	totalRules := 0
	totalRecords := 0

	for _, cfg := range pipes {
		pipeNames = append(pipeNames, cfg.Pipeline)

		yamlBytes, err := renderExportYAML(cfg, !opts.IncludeSecrets)
		if err != nil {
			return nil, fmt.Errorf("render pipeline %s yaml: %w", cfg.Pipeline, err)
		}
		if err := os.WriteFile(filepath.Join(pipesDir, cfg.Pipeline+".yaml"), yamlBytes, 0o644); err != nil {
			return nil, fmt.Errorf("write pipeline %s yaml: %w", cfg.Pipeline, err)
		}

		rules, err := st.ListCorrectionsFiltered(ctx, cfg.Pipeline, "", 0)
		if err != nil {
			return nil, fmt.Errorf("list vendor rules for %s: %w", cfg.Pipeline, err)
		}
		if !opts.IncludePII {
			for i := range rules {
				rules[i] = MaskCorrectionPII(cfg, rules[i])
			}
		}
		rulesByPipeline[cfg.Pipeline] = rules
		totalRules += len(rules)

		rulesJSON, err := json.MarshalIndent(rules, "", "  ")
		if err != nil {
			return nil, err
		}
		rulesJSON = append(rulesJSON, '\n')
		if err := os.WriteFile(filepath.Join(rulesDir, cfg.Pipeline+".json"), rulesJSON, 0o644); err != nil {
			return nil, fmt.Errorf("write vendor rules json for %s: %w", cfg.Pipeline, err)
		}
		rulesMD := RenderVendorRulesMarkdown(cfg.Pipeline, rules)
		if err := os.WriteFile(filepath.Join(rulesDir, cfg.Pipeline+".md"), []byte(rulesMD), 0o644); err != nil {
			return nil, fmt.Errorf("write vendor rules md for %s: %w", cfg.Pipeline, err)
		}

		if opts.IncludeRecords {
			docs, err := st.ListDocumentsForExport(ctx, cfg.Pipeline, store.StatusDelivered)
			if err != nil {
				return nil, fmt.Errorf("list delivered records for %s: %w", cfg.Pipeline, err)
			}
			var buf bytes.Buffer
			for _, d := range docs {
				data := d.FinalData
				if !opts.IncludePII && len(cfg.Compliance.PIIFields) > 0 {
					data = engine.MaskPII(cfg, data)
				}
				line, _ := json.Marshal(map[string]any{
					"document_id":     d.ID,
					"pipeline":        d.PipelineName,
					"idempotency_key": d.IdempotencyKey,
					"vendor_key":      d.VendorKey,
					"status":          d.Status,
					"updated_at":      d.UpdatedAt,
					"data":            data,
				})
				buf.Write(line)
				buf.WriteByte('\n')
				totalRecords++
			}
			if err := os.WriteFile(filepath.Join(recordsDir, cfg.Pipeline+".jsonl"), buf.Bytes(), 0o644); err != nil {
				return nil, fmt.Errorf("write records jsonl for %s: %w", cfg.Pipeline, err)
			}
		}
	}

	manifest := Manifest{
		Format:          BundleFormatVersion,
		ExportedAt:      time.Now().UTC().Format(time.RFC3339),
		TapisVersion:    version,
		Pipelines:       pipeNames,
		VendorRuleCount: totalRules,
		RecordCount:     totalRecords,
		PIIMasked:       !opts.IncludePII,
		SecretsRedacted: !opts.IncludeSecrets,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	manifestBytes = append(manifestBytes, '\n')
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		return nil, fmt.Errorf("write manifest.json: %w", err)
	}

	contextMD := renderBundleContextMarkdown(manifest, pipes, rulesByPipeline)
	if err := os.WriteFile(filepath.Join(outDir, "CONTEXT.md"), []byte(contextMD), 0o644); err != nil {
		return nil, fmt.Errorf("write CONTEXT.md: %w", err)
	}

	return &ExportResult{
		OutDir:          outDir,
		Pipelines:       pipeNames,
		VendorRuleCount: totalRules,
		RecordCount:     totalRecords,
		PIIMasked:       manifest.PIIMasked,
		SecretsRedacted: manifest.SecretsRedacted,
	}, nil
}

// Import validates and idempotently imports pipelines and vendor learning rules from an open context bundle.
func Import(ctx context.Context, st store.Repository, opts ImportOptions) (*ImportResult, error) {
	dir := filepath.Clean(strings.TrimSpace(opts.Dir))
	if dir == "" || dir == "." {
		return nil, errors.New("bundle directory (--dir) is required")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat bundle dir: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("bundle path %q is not a directory", dir)
	}

	pipesDir := filepath.Join(dir, "pipelines")
	parsedPipes := make([]*pipeline.Config, 0)
	if entries, err := os.ReadDir(pipesDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".yaml" && ext != ".yml" {
				continue
			}
			raw, err := readRegularFileSafe(filepath.Join(pipesDir, e.Name()))
			if err != nil {
				return nil, fmt.Errorf("read pipeline %s: %w", e.Name(), err)
			}
			cfg, err := pipeline.Parse(raw)
			if err != nil {
				return nil, fmt.Errorf("validate pipeline %s: %w", e.Name(), err)
			}
			parsedPipes = append(parsedPipes, cfg)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read pipelines dir: %w", err)
	}
	sort.Slice(parsedPipes, func(i, j int) bool { return parsedPipes[i].Pipeline < parsedPipes[j].Pipeline })

	rulesDir := filepath.Join(dir, "vendor_rules")
	parsedRules := make([]store.CorrectionRecord, 0)
	if entries, err := os.ReadDir(rulesDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || strings.ToLower(filepath.Ext(e.Name())) != ".json" {
				continue
			}
			raw, err := readRegularFileSafe(filepath.Join(rulesDir, e.Name()))
			if err != nil {
				return nil, fmt.Errorf("read vendor rules %s: %w", e.Name(), err)
			}
			var batch []store.CorrectionRecord
			if err := json.Unmarshal(raw, &batch); err != nil {
				return nil, fmt.Errorf("parse vendor rules %s: %w", e.Name(), err)
			}
			for _, r := range batch {
				if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.PipelineName) == "" {
					return nil, fmt.Errorf("vendor rule in %s missing required id or pipeline_name", e.Name())
				}
				parsedRules = append(parsedRules, r)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read vendor_rules dir: %w", err)
	}

	if len(parsedPipes) == 0 && len(parsedRules) == 0 {
		return nil, fmt.Errorf("no pipelines/*.yaml or vendor_rules/*.json files found in %q", dir)
	}

	knownPipes := make(map[string]bool, len(parsedPipes))
	pipeNames := make([]string, 0, len(parsedPipes))
	for _, cfg := range parsedPipes {
		knownPipes[cfg.Pipeline] = true
		pipeNames = append(pipeNames, cfg.Pipeline)
	}

	if !opts.DryRun {
		for _, cfg := range parsedPipes {
			if err := st.UpsertPipeline(ctx, store.PipelineRecord{
				Name:        cfg.Pipeline,
				Version:     cfg.Version,
				Description: cfg.Description,
				ConfigYAML:  cfg.RawYAML,
				Enabled:     true,
			}); err != nil {
				return nil, fmt.Errorf("upsert pipeline %s: %w", cfg.Pipeline, err)
			}
		}
		existingPipes, err := st.ListPipelines(ctx)
		if err != nil {
			return nil, fmt.Errorf("list existing pipelines: %w", err)
		}
		for _, ep := range existingPipes {
			knownPipes[ep.Name] = true
		}
		for _, r := range parsedRules {
			if !knownPipes[r.PipelineName] {
				return nil, fmt.Errorf("vendor rule %s references unknown pipeline %q", r.ID, r.PipelineName)
			}
			if err := st.UpsertCorrection(ctx, r); err != nil {
				return nil, fmt.Errorf("upsert vendor rule %s: %w", r.ID, err)
			}
		}
	}

	return &ImportResult{
		Dir:             dir,
		DryRun:          opts.DryRun,
		Pipelines:       pipeNames,
		VendorRuleCount: len(parsedRules),
	}, nil
}

func renderExportYAML(cfg *pipeline.Config, redactSecrets bool) ([]byte, error) {
	hasInlineSecret := false
	if redactSecrets {
		if strings.TrimSpace(cfg.Sink.DSN) != "" {
			hasInlineSecret = true
		}
		for _, v := range cfg.Sink.Headers {
			trimmed := strings.TrimSpace(v)
			if trimmed != "" && !strings.HasPrefix(trimmed, "${") {
				hasInlineSecret = true
				break
			}
		}
	}
	if !hasInlineSecret && strings.TrimSpace(cfg.RawYAML) != "" {
		raw := strings.TrimRight(cfg.RawYAML, "\n") + "\n"
		return []byte(raw), nil
	}

	cp := *cfg
	cp.RawYAML = ""
	if redactSecrets {
		if strings.TrimSpace(cp.Sink.DSN) != "" {
			cp.Sink.DSN = ""
			if strings.TrimSpace(cp.Sink.DSNEnv) == "" {
				switch strings.ToLower(strings.TrimSpace(cp.Sink.Type)) {
				case "mysql":
					cp.Sink.DSNEnv = "TAPIS_MYSQL_DSN"
				case "mssql":
					cp.Sink.DSNEnv = "TAPIS_MSSQL_DSN"
				default:
					cp.Sink.DSNEnv = "TAPIS_POSTGRES_DSN"
				}
			}
		}
		if len(cp.Sink.Headers) > 0 {
			headers := make(map[string]string, len(cp.Sink.Headers))
			for k, v := range cp.Sink.Headers {
				trimmed := strings.TrimSpace(v)
				if trimmed == "" || strings.HasPrefix(trimmed, "${") {
					headers[k] = v
				} else {
					headers[k] = "<REDACTED>"
				}
			}
			cp.Sink.Headers = headers
		}
	}
	out, err := yaml.Marshal(&cp)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func renderBundleContextMarkdown(m Manifest, pipes []*pipeline.Config, rulesByPipeline map[string][]store.CorrectionRecord) string {
	var b strings.Builder
	b.WriteString("# Tapis Sovereign Context Bundle\n\n")
	b.WriteString(fmt.Sprintf("- **Format**: `%s`\n", m.Format))
	b.WriteString(fmt.Sprintf("- **Exported At**: `%s`\n", m.ExportedAt))
	b.WriteString(fmt.Sprintf("- **Tapis Version**: `%s`\n", m.TapisVersion))
	b.WriteString(fmt.Sprintf("- **Pipelines**: %d\n", len(pipes)))
	b.WriteString(fmt.Sprintf("- **Vendor Learning Rules**: %d\n", m.VendorRuleCount))
	b.WriteString(fmt.Sprintf("- **PII Masked**: `%v` | **Secrets Redacted**: `%v`\n\n", m.PIIMasked, m.SecretsRedacted))
	b.WriteString("This directory is a plain-text, vendor-neutral export of your Tapis document workflows and learned vendor conventions. ")
	b.WriteString("You can version it in Git, read it directly with any AI agent, or restore it into any Tapis instance via `tapis context import --dir <this-folder>`.\n\n")

	for _, p := range pipes {
		b.WriteString(fmt.Sprintf("## Pipeline: `%s` (v%d)\n\n", p.Pipeline, p.Version))
		if strings.TrimSpace(p.Description) != "" {
			b.WriteString(p.Description + "\n\n")
		}
		b.WriteString(fmt.Sprintf("- **YAML Spec**: `pipelines/%s.yaml`\n", p.Pipeline))
		b.WriteString(fmt.Sprintf("- **Vendor Rules**: `vendor_rules/%s.md` / `vendor_rules/%s.json` (%d rule(s))\n",
			p.Pipeline, p.Pipeline, len(rulesByPipeline[p.Pipeline])))
		b.WriteString(fmt.Sprintf("- **Source**: `%s` | **Sink**: `%s` | **Validators**: %d | **Policy Triggers**: %d\n",
			p.Source.Type, p.Sink.Type, len(p.Validators), len(p.Routing.RequireReviewIf)))
		if strings.TrimSpace(p.Extractor.Instructions) != "" {
			b.WriteString(fmt.Sprintf("- **Extraction Instructions**: %s\n", strings.TrimSpace(p.Extractor.Instructions)))
		}
		fieldNames := make([]string, 0, len(p.Schema))
		for k := range p.Schema {
			fieldNames = append(fieldNames, k)
		}
		sort.Strings(fieldNames)
		b.WriteString(fmt.Sprintf("- **Schema Fields**: `%s`\n\n", strings.Join(fieldNames, "`, `")))
	}
	return b.String()
}

func readRegularFileSafe(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("symlinks and non-regular files are not allowed")
	}
	if info.Size() > maxImportFileBytes {
		return nil, fmt.Errorf("file exceeds %d MiB safety limit", maxImportFileBytes>>20)
	}
	return os.ReadFile(path)
}

func formatCompactJSON(v any) string {
	if v == nil {
		return "null"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}
