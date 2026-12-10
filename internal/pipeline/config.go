package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"strings"

	"github.com/tapis-dev/tapis/internal/expr"
	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/pathguard"
	"github.com/tapis-dev/tapis/internal/textnorm"
	"gopkg.in/yaml.v3"
)

// MetadataConfig carries optional self-describing catalog metadata inside a pipeline YAML
// so community templates are auto-discovered across regions and industries with zero Go code edits.
type MetadataConfig struct {
	Title     string   `yaml:"title,omitempty" json:"title,omitempty"`
	Region    string   `yaml:"region,omitempty" json:"region,omitempty"`       // e.g. GLOBAL, MY, SG, JP, KR, EU, US
	Industry  string   `yaml:"industry,omitempty" json:"industry,omitempty"`   // e.g. finance, logistics, healthcare, retail, legal
	Tags      []string `yaml:"tags,omitempty" json:"tags,omitempty"`
	Languages []string `yaml:"languages,omitempty" json:"languages,omitempty"` // BCP-47: en, ja, ko, ms, zh, de
	Author    string   `yaml:"author,omitempty" json:"author,omitempty"`
}

// Config defines a declarative Tapis document-to-database pipeline.
type Config struct {
	Pipeline    string               `yaml:"pipeline" json:"pipeline"`
	Version     int                  `yaml:"version" json:"version"`
	Description string               `yaml:"description,omitempty" json:"description,omitempty"`
	Meta        MetadataConfig       `yaml:"meta,omitempty" json:"meta,omitempty"`
	Source      SourceConfig         `yaml:"source,omitempty" json:"source,omitempty"`
	Extractor   ExtractorConfig      `yaml:"extractor" json:"extractor"`
	Schema      map[string]FieldSpec `yaml:"schema" json:"schema"`
	Validators  []ValidatorRule      `yaml:"validators" json:"validators"`
	Routing     RoutingConfig        `yaml:"routing" json:"routing"`
	Compliance  ComplianceConfig     `yaml:"compliance,omitempty" json:"compliance,omitempty"`
	Sink        SinkConfig           `yaml:"sink" json:"sink"`
	RawYAML     string               `yaml:"-" json:"raw_yaml,omitempty"`
}

// ComplianceConfig configures PDPA / enterprise data governance policies.
type ComplianceConfig struct {
	RetentionDays int      `yaml:"retention_days,omitempty" json:"retention_days,omitempty"`
	PIIFields     []string `yaml:"pii_fields,omitempty" json:"pii_fields,omitempty"`
	LocalOnly     bool     `yaml:"local_only,omitempty" json:"local_only,omitempty"`
}

type SourceConfig struct {
	Type                string   `yaml:"type,omitempty" json:"type,omitempty"` // upload | folder | email_imap | s3
	Path                string   `yaml:"path,omitempty" json:"path,omitempty"`
	PollIntervalSeconds int      `yaml:"poll_interval_seconds,omitempty" json:"poll_interval_seconds,omitempty"`
	Accept              []string `yaml:"accept,omitempty" json:"accept,omitempty"`
	IMAPHost            string   `yaml:"imap_host,omitempty" json:"imap_host,omitempty"`
	IMAPPort            int      `yaml:"imap_port,omitempty" json:"imap_port,omitempty"`
	IMAPUsername        string   `yaml:"imap_username,omitempty" json:"imap_username,omitempty"`
	IMAPPasswordEnv     string   `yaml:"imap_password_env,omitempty" json:"imap_password_env,omitempty"`
	IMAPMailbox         string   `yaml:"imap_mailbox,omitempty" json:"imap_mailbox,omitempty"`
	IMAPTLS             *bool    `yaml:"imap_tls,omitempty" json:"imap_tls,omitempty"`
	S3Endpoint          string   `yaml:"s3_endpoint,omitempty" json:"s3_endpoint,omitempty"`
	S3Bucket            string   `yaml:"s3_bucket,omitempty" json:"s3_bucket,omitempty"`
	S3Prefix            string   `yaml:"s3_prefix,omitempty" json:"s3_prefix,omitempty"`
	S3Region            string   `yaml:"s3_region,omitempty" json:"s3_region,omitempty"`
	S3AccessKeyEnv      string   `yaml:"s3_access_key_env,omitempty" json:"s3_access_key_env,omitempty"`
	S3SecretKeyEnv      string   `yaml:"s3_secret_key_env,omitempty" json:"s3_secret_key_env,omitempty"`
	SplitPDFPages       bool     `yaml:"split_pdf_pages,omitempty" json:"split_pdf_pages,omitempty"`
	SplitPagesPerDoc    int      `yaml:"split_pages_per_doc,omitempty" json:"split_pages_per_doc,omitempty"`
}

type ExtractorConfig struct {
	Provider                string `yaml:"provider" json:"provider"` // auto | demo | openai_compat | gemini | anthropic | <preset>
	Model                   string `yaml:"model,omitempty" json:"model,omitempty"`
	FallbackModel           string `yaml:"fallback_model,omitempty" json:"fallback_model,omitempty"` // model ID, or "none"/"off" to disable escalation
	ReasoningEffort         string `yaml:"reasoning_effort,omitempty" json:"reasoning_effort,omitempty"` // auto | none | minimal | low | medium | high | xhigh
	FallbackReasoningEffort string `yaml:"fallback_reasoning_effort,omitempty" json:"fallback_reasoning_effort,omitempty"`
	BaseURL                 string `yaml:"base_url,omitempty" json:"base_url,omitempty"`
	APIKeyEnv               string `yaml:"api_key_env,omitempty" json:"api_key_env,omitempty"`
	UseVendorMemory         bool   `yaml:"use_vendor_memory" json:"use_vendor_memory"`
	MemoryKeyField          string `yaml:"memory_key_field,omitempty" json:"memory_key_field,omitempty"`
	Instructions            string `yaml:"instructions,omitempty" json:"instructions,omitempty"`
}

type FieldSpec struct {
	Type        string               `yaml:"type" json:"type"`
	Required    bool                 `yaml:"required,omitempty" json:"required,omitempty"`
	Default     any                  `yaml:"default,omitempty" json:"default,omitempty"`
	Description string               `yaml:"description,omitempty" json:"description,omitempty"`
	Enum        []string             `yaml:"enum,omitempty" json:"enum,omitempty"`
	Normalize   []string             `yaml:"normalize,omitempty" json:"normalize,omitempty"`
	Items       map[string]FieldSpec `yaml:"items,omitempty" json:"items,omitempty"`
}

// ConditionSpec gates a validator rule so it only evaluates when a document matches a condition
// (for example, checking regional tax ratios only when currency == "MYR", invoice_type in ["A", "M"], or tax > 0).
type ConditionSpec struct {
	Field     string   `yaml:"field" json:"field"`
	Equals    string   `yaml:"equals,omitempty" json:"equals,omitempty"`
	NotEquals string   `yaml:"not_equals,omitempty" json:"not_equals,omitempty"`
	In        []string `yaml:"in,omitempty" json:"in,omitempty"`
	GT        *float64 `yaml:"gt,omitempty" json:"gt,omitempty"`
	GTE       *float64 `yaml:"gte,omitempty" json:"gte,omitempty"`
	LT        *float64 `yaml:"lt,omitempty" json:"lt,omitempty"`
	LTE       *float64 `yaml:"lte,omitempty" json:"lte,omitempty"`
}

type ValidatorRule struct {
	Name             string         `yaml:"name" json:"name"`
	Type             string         `yaml:"type" json:"type"`
	When             *ConditionSpec `yaml:"when,omitempty" json:"when,omitempty"`
	Field            string         `yaml:"field,omitempty" json:"field,omitempty"`
	DenominatorField string         `yaml:"denominator_field,omitempty" json:"denominator_field,omitempty"`
	AllowedRatios    []float64      `yaml:"allowed_ratios,omitempty" json:"allowed_ratios,omitempty"`
	AllowedValues    []string       `yaml:"allowed_values,omitempty" json:"allowed_values,omitempty"`
	ArrayField       string            `yaml:"array_field,omitempty" json:"array_field,omitempty"`
	ItemField        string            `yaml:"item_field,omitempty" json:"item_field,omitempty"`
	LeftFields       []string          `yaml:"left_fields,omitempty" json:"left_fields,omitempty"`
	SubtractFields   []string          `yaml:"subtract_fields,omitempty" json:"subtract_fields,omitempty"`
	TargetField      string            `yaml:"target_field,omitempty" json:"target_field,omitempty"`
	Tolerance        float64           `yaml:"tolerance,omitempty" json:"tolerance,omitempty"`
	Value            float64           `yaml:"value,omitempty" json:"value,omitempty"`
	Op               string            `yaml:"op,omitempty" json:"op,omitempty"` // date_compare: lt | lte | gt | gte | eq
	Pattern          string            `yaml:"pattern,omitempty" json:"pattern,omitempty"`
	MaxPastDays      *int              `yaml:"max_past_days,omitempty" json:"max_past_days,omitempty"`
	MaxFutureDays    *int              `yaml:"max_future_days,omitempty" json:"max_future_days,omitempty"`
	TargetPipeline   string            `yaml:"target_pipeline,omitempty" json:"target_pipeline,omitempty"`
	MatchField       string            `yaml:"match_field,omitempty" json:"match_field,omitempty"`
	CompareField     string            `yaml:"compare_field,omitempty" json:"compare_field,omitempty"`
	CompareTarget    string            `yaml:"compare_target,omitempty" json:"compare_target,omitempty"`
	TolerancePct     float64           `yaml:"tolerance_pct,omitempty" json:"tolerance_pct,omitempty"`
	Expr             string            `yaml:"expr,omitempty" json:"expr,omitempty"`
	URL              string            `yaml:"url,omitempty" json:"url,omitempty"`
	SecretEnv        string            `yaml:"secret_env,omitempty" json:"secret_env,omitempty"`
	HeadersEnv       map[string]string `yaml:"headers_env,omitempty" json:"headers_env,omitempty"`
	TimeoutMS        int               `yaml:"timeout_ms,omitempty" json:"timeout_ms,omitempty"`
	FailOpen         bool              `yaml:"fail_open,omitempty" json:"fail_open,omitempty"`
	Message          string            `yaml:"message,omitempty" json:"message,omitempty"`
}

// ReviewTrigger forces a document into the HITL review queue whenever a policy threshold
// or sandboxed CEL expression fires, even when all deterministic math and schema checks pass.
type ReviewTrigger struct {
	Field   string `yaml:"field,omitempty" json:"field,omitempty"`
	Op      string `yaml:"op,omitempty" json:"op,omitempty"` // gt | gte | lt | lte | eq
	Value   any    `yaml:"value,omitempty" json:"value,omitempty"`
	Expr    string `yaml:"expr,omitempty" json:"expr,omitempty"`
	Message string `yaml:"message,omitempty" json:"message,omitempty"`
}

type RoutingConfig struct {
	MinConfidence   float64         `yaml:"min_confidence" json:"min_confidence"`
	OnDuplicate     string          `yaml:"on_duplicate" json:"on_duplicate"` // review_queue | skip
	MatchKeywords   []string        `yaml:"match_keywords,omitempty" json:"match_keywords,omitempty"`
	RequireReviewIf []ReviewTrigger `yaml:"require_review_if,omitempty" json:"require_review_if,omitempty"`
}

type SinkConfig struct {
	Type            string            `yaml:"type" json:"type"` // jsonl | csv | webhook | postgres
	Path            string            `yaml:"path,omitempty" json:"path,omitempty"`
	Columns         []string          `yaml:"columns,omitempty" json:"columns,omitempty"`
	URL             string            `yaml:"url,omitempty" json:"url,omitempty"`
	Headers         map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	SecretEnv       string            `yaml:"secret_env,omitempty" json:"secret_env,omitempty"`
	DSN             string            `yaml:"dsn,omitempty" json:"dsn,omitempty"`
	DSNEnv          string            `yaml:"dsn_env,omitempty" json:"dsn_env,omitempty"`
	Table           string            `yaml:"table,omitempty" json:"table,omitempty"`
	ColumnMap       map[string]string `yaml:"column_map,omitempty" json:"column_map,omitempty"`
	ChildTable      string            `yaml:"child_table,omitempty" json:"child_table,omitempty"`
	ChildArrayField string            `yaml:"child_array_field,omitempty" json:"child_array_field,omitempty"`
	ChildForeignKey string            `yaml:"child_foreign_key,omitempty" json:"child_foreign_key,omitempty"`
	ChildColumns    map[string]string `yaml:"child_columns,omitempty" json:"child_columns,omitempty"`
	IdempotencyKey  string            `yaml:"idempotency_key,omitempty" json:"idempotency_key,omitempty"`
}

var (
	validNameRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)
	validSQLIdentRe  = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
	templateTokenRe  = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)
)

// LoadFile reads, parses, and validates a YAML pipeline configuration from disk.
func LoadFile(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read pipeline %s: %w", path, err)
	}
	return Parse(raw)
}

// Parse decodes and validates YAML pipeline bytes strictly (rejecting unknown keys
// and multi-document YAML streams so typos never silently disable guardrails).
func Parse(raw []byte) (*Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse pipeline yaml: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse pipeline yaml: unexpected trailing document: %w", err)
	} else if err == nil {
		return nil, fmt.Errorf("parse pipeline yaml: multi-document YAML streams are not supported")
	}
	cfg.RawYAML = string(raw)
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Version <= 0 {
		c.Version = 1
	}
	if strings.TrimSpace(c.Source.Type) == "" {
		c.Source.Type = "upload"
	}
	if c.Source.PollIntervalSeconds <= 0 {
		c.Source.PollIntervalSeconds = 5
	}
	if c.Source.Type == "email_imap" {
		if c.Source.IMAPPort <= 0 {
			c.Source.IMAPPort = 993
		}
		if strings.TrimSpace(c.Source.IMAPMailbox) == "" {
			c.Source.IMAPMailbox = "INBOX"
		}
	}
	if strings.TrimSpace(c.Extractor.Provider) == "" {
		c.Extractor.Provider = "auto"
	} else {
		c.Extractor.Provider = extractor.CanonicalProviderID(c.Extractor.Provider)
	}
	if norm, err := extractor.NormalizeReasoningEffort(c.Extractor.ReasoningEffort); err == nil {
		c.Extractor.ReasoningEffort = norm
	}
	if norm, err := extractor.NormalizeReasoningEffort(c.Extractor.FallbackReasoningEffort); err == nil {
		c.Extractor.FallbackReasoningEffort = norm
	}
	if c.Routing.MinConfidence <= 0 {
		c.Routing.MinConfidence = 0.90
	}
	if strings.TrimSpace(c.Routing.OnDuplicate) == "" {
		c.Routing.OnDuplicate = "review_queue"
	}
	if strings.TrimSpace(c.Sink.Type) == "" {
		c.Sink.Type = "jsonl"
	}
	if c.Sink.Type == "jsonl" && strings.TrimSpace(c.Sink.Path) == "" {
		c.Sink.Path = fmt.Sprintf("./data/%s.jsonl", c.Pipeline)
	}
	if (c.Sink.Type == "csv" || c.Sink.Type == "csv_flat") && strings.TrimSpace(c.Sink.Path) == "" {
		c.Sink.Path = fmt.Sprintf("./data/%s.csv", c.Pipeline)
	}
	if (c.Sink.Type == "postgres" || c.Sink.Type == "mysql" || c.Sink.Type == "mssql") && strings.TrimSpace(c.Sink.Table) == "" {
		c.Sink.Table = strings.ReplaceAll(c.Pipeline, "-", "_")
	}
}

// Validate checks structural invariants of a pipeline definition.
func (c *Config) Validate() error {
	if !validNameRe.MatchString(c.Pipeline) {
		return fmt.Errorf("invalid pipeline name %q: must match %s", c.Pipeline, validNameRe.String())
	}
	if c.Version != 1 {
		return fmt.Errorf("unsupported pipeline version %d (supported versions: 1)", c.Version)
	}
	if c.Compliance.RetentionDays < 0 {
		return fmt.Errorf("compliance.retention_days cannot be negative (%d)", c.Compliance.RetentionDays)
	}
	if c.Routing.MinConfidence < 0 || c.Routing.MinConfidence > 1 {
		return fmt.Errorf("routing.min_confidence must be between 0 and 1, got %v", c.Routing.MinConfidence)
	}
	switch strings.ToLower(strings.TrimSpace(c.Routing.OnDuplicate)) {
	case "review_queue", "skip":
	default:
		return fmt.Errorf("unsupported routing.on_duplicate %q (use review_queue or skip)", c.Routing.OnDuplicate)
	}
	switch c.Source.Type {
	case "upload":
	case "folder":
		if strings.TrimSpace(c.Source.Path) == "" {
			return fmt.Errorf("folder source requires path")
		}
	case "email_imap":
		if strings.TrimSpace(c.Source.IMAPHost) == "" || strings.TrimSpace(c.Source.IMAPUsername) == "" {
			return fmt.Errorf("email_imap source requires imap_host and imap_username")
		}
	case "s3":
		if strings.TrimSpace(c.Source.S3Bucket) == "" {
			return fmt.Errorf("s3 source requires s3_bucket")
		}
	default:
		return fmt.Errorf("unsupported source type %q", c.Source.Type)
	}
	if len(c.Schema) == 0 {
		return fmt.Errorf("pipeline %q must declare at least one schema field", c.Pipeline)
	}
	for field, spec := range c.Schema {
		switch spec.Type {
		case "string", "number", "date", "boolean", "array":
		default:
			return fmt.Errorf("schema field %q has unsupported type %q", field, spec.Type)
		}
		for _, op := range spec.Normalize {
			key := strings.ToLower(strings.TrimSpace(op))
			if !textnorm.SupportedNormalizeOps[key] {
				return fmt.Errorf("schema field %q has unsupported normalizer %q", field, op)
			}
		}
		if spec.Type == "array" {
			if len(spec.Items) == 0 {
				return fmt.Errorf("array schema field %q must declare items", field)
			}
			for col, colSpec := range spec.Items {
				switch colSpec.Type {
				case "string", "number", "date", "boolean":
				default:
					return fmt.Errorf("schema field %q item %q has unsupported type %q", field, col, colSpec.Type)
				}
				for _, op := range colSpec.Normalize {
					key := strings.ToLower(strings.TrimSpace(op))
					if !textnorm.SupportedNormalizeOps[key] {
						return fmt.Errorf("schema field %q item %q has unsupported normalizer %q", field, col, op)
					}
				}
			}
		}
	}
	if !extractor.IsSupportedProvider(c.Extractor.Provider) {
		return fmt.Errorf("unsupported extractor provider %q (run `tapis providers` to list supported providers)", c.Extractor.Provider)
	}
	if _, err := extractor.NormalizeReasoningEffort(c.Extractor.ReasoningEffort); err != nil {
		return fmt.Errorf("extractor.%v", err)
	}
	if _, err := extractor.NormalizeReasoningEffort(c.Extractor.FallbackReasoningEffort); err != nil {
		return fmt.Errorf("extractor.fallback_%v", err)
	}
	if base := strings.TrimSpace(c.Extractor.BaseURL); base != "" {
		low := strings.ToLower(base)
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
			return fmt.Errorf("extractor.base_url %q must start with http:// or https://", base)
		}
	}
	if keyEnv := strings.TrimSpace(c.Extractor.APIKeyEnv); keyEnv != "" {
		if err := pathguard.ValidateSecretEnvName(keyEnv); err != nil {
			return fmt.Errorf("extractor.api_key_env: %w", err)
		}
	}
	if mk := strings.TrimSpace(c.Extractor.MemoryKeyField); mk != "" {
		if _, exists := c.Schema[mk]; !exists {
			return fmt.Errorf("extractor.memory_key_field %q is not declared in schema", mk)
		}
	}
	for i, rule := range c.Validators {
		if strings.TrimSpace(rule.Name) == "" {
			return fmt.Errorf("validator[%d] missing name", i)
		}
		if rule.When != nil {
			if strings.TrimSpace(rule.When.Field) == "" {
				return fmt.Errorf("validator %q has when condition with empty field", rule.Name)
			}
			if rule.When.Equals == "" && rule.When.NotEquals == "" && len(rule.When.In) == 0 &&
				rule.When.GT == nil && rule.When.GTE == nil && rule.When.LT == nil && rule.When.LTE == nil {
				return fmt.Errorf("validator %q when condition on %q must specify at least one operator (equals, not_equals, in, gt, gte, lt, lte)", rule.Name, rule.When.Field)
			}
		}
		if math.IsNaN(rule.Tolerance) || math.IsInf(rule.Tolerance, 0) || rule.Tolerance < 0 ||
			math.IsNaN(rule.TolerancePct) || math.IsInf(rule.TolerancePct, 0) || rule.TolerancePct < 0 {
			return fmt.Errorf("validator %q tolerance must be a finite non-negative number", rule.Name)
		}
		if rule.MaxPastDays != nil && *rule.MaxPastDays < 0 {
			return fmt.Errorf("validator %q max_past_days cannot be negative", rule.Name)
		}
		if rule.MaxFutureDays != nil && *rule.MaxFutureDays < 0 {
			return fmt.Errorf("validator %q max_future_days cannot be negative", rule.Name)
		}
		if rule.TimeoutMS != 0 && (rule.TimeoutMS < 100 || rule.TimeoutMS > 15000) {
			return fmt.Errorf("validator %q timeout_ms must be between 100 and 15000, got %d", rule.Name, rule.TimeoutMS)
		}
		switch rule.Type {
		case "sum_match":
			if rule.ArrayField == "" || rule.ItemField == "" || rule.TargetField == "" {
				return fmt.Errorf("validator %q (sum_match) requires array_field, item_field, target_field", rule.Name)
			}
		case "add_match":
			if len(rule.LeftFields) == 0 || rule.TargetField == "" {
				return fmt.Errorf("validator %q (add_match) requires left_fields and target_field", rule.Name)
			}
		case "required":
			if rule.Field == "" {
				return fmt.Errorf("validator %q (required) requires field", rule.Name)
			}
		case "gt", "gte", "lt", "lte":
			if rule.Field == "" {
				return fmt.Errorf("validator %q (%s) requires field", rule.Name, rule.Type)
			}
		case "date_compare":
			if rule.Field == "" || rule.CompareField == "" {
				return fmt.Errorf("validator %q (date_compare) requires field and compare_field", rule.Name)
			}
			switch strings.ToLower(strings.TrimSpace(rule.Op)) {
			case "lt", "lte", "gt", "gte", "eq":
			default:
				return fmt.Errorf("validator %q (date_compare) has unsupported op %q (use lt, lte, gt, gte, eq)", rule.Name, rule.Op)
			}
		case "regex":
			if rule.Field == "" || rule.Pattern == "" {
				return fmt.Errorf("validator %q (regex) requires field and pattern", rule.Name)
			}
			if _, err := regexp.Compile(rule.Pattern); err != nil {
				return fmt.Errorf("validator %q invalid regex %q: %w", rule.Name, rule.Pattern, err)
			}
		case "date_range":
			if rule.Field == "" {
				return fmt.Errorf("validator %q (date_range) requires field", rule.Name)
			}
		case "lookup":
			if rule.Field == "" || rule.TargetPipeline == "" || rule.MatchField == "" {
				return fmt.Errorf("validator %q (lookup) requires field, target_pipeline, and match_field", rule.Name)
			}
		case "ratio_in":
			if rule.Field == "" || rule.DenominatorField == "" || len(rule.AllowedRatios) == 0 {
				return fmt.Errorf("validator %q (ratio_in) requires field, denominator_field, and allowed_ratios", rule.Name)
			}
		case "in_set":
			if rule.Field == "" || len(rule.AllowedValues) == 0 {
				return fmt.Errorf("validator %q (in_set) requires field and allowed_values", rule.Name)
			}
		case "expr":
			if strings.TrimSpace(rule.Expr) == "" {
				return fmt.Errorf("validator %q (expr) requires expr", rule.Name)
			}
			if _, err := expr.Compile(rule.Expr); err != nil {
				return fmt.Errorf("validator %q invalid cel expr: %w", rule.Name, err)
			}
		case "webhook":
			u := strings.TrimSpace(rule.URL)
			if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
				return fmt.Errorf("validator %q (webhook) requires http:// or https:// url", rule.Name)
			}
			for hdr, envName := range rule.HeadersEnv {
				if strings.TrimSpace(hdr) == "" || strings.ContainsAny(hdr, "\r\n:") {
					return fmt.Errorf("validator %q (webhook) has invalid headers_env header name %q", rule.Name, hdr)
				}
				if strings.TrimSpace(envName) == "" {
					return fmt.Errorf("validator %q (webhook) headers_env[%q] requires non-empty env var name", rule.Name, hdr)
				}
			}
		default:
			return fmt.Errorf("validator %q has unsupported type %q", rule.Name, rule.Type)
		}
	}
	for i, trig := range c.Routing.RequireReviewIf {
		if strings.TrimSpace(trig.Expr) != "" {
			if _, err := expr.Compile(trig.Expr); err != nil {
				return fmt.Errorf("routing.require_review_if[%d] invalid cel expr: %w", i, err)
			}
			continue
		}
		if strings.TrimSpace(trig.Field) == "" {
			return fmt.Errorf("routing.require_review_if[%d] requires field or expr", i)
		}
		switch trig.Op {
		case "gt", "gte", "lt", "lte", "eq":
		default:
			return fmt.Errorf("routing.require_review_if[%d] has unsupported op %q (use gt, gte, lt, lte, eq)", i, trig.Op)
		}
	}
	switch c.Sink.Type {
	case "jsonl", "csv", "csv_flat":
		if strings.TrimSpace(c.Sink.Path) == "" {
			return fmt.Errorf("%s sink requires path", c.Sink.Type)
		}
	case "webhook":
		u := strings.TrimSpace(c.Sink.URL)
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return fmt.Errorf("webhook sink requires http:// or https:// url")
		}
	case "postgres", "mysql", "mssql":
		if strings.TrimSpace(c.Sink.DSN) == "" && strings.TrimSpace(c.Sink.DSNEnv) == "" {
			return fmt.Errorf("%s sink requires dsn or dsn_env", c.Sink.Type)
		}
		if !validSQLIdentRe.MatchString(c.Sink.Table) {
			return fmt.Errorf("%s sink table %q must match %s", c.Sink.Type, c.Sink.Table, validSQLIdentRe.String())
		}
		if c.Sink.ChildTable != "" && !validSQLIdentRe.MatchString(c.Sink.ChildTable) {
			return fmt.Errorf("%s sink child_table %q must match %s", c.Sink.Type, c.Sink.ChildTable, validSQLIdentRe.String())
		}
		if c.Sink.ChildForeignKey != "" && !validSQLIdentRe.MatchString(c.Sink.ChildForeignKey) {
			return fmt.Errorf("%s sink child_foreign_key %q must match %s", c.Sink.Type, c.Sink.ChildForeignKey, validSQLIdentRe.String())
		}
		parentReserved := map[string]bool{
			"idempotency_key": true,
			"pipeline_name":   true,
			"payload":         true,
			"delivered_at":    true,
		}
		for col := range c.Sink.ColumnMap {
			if !validSQLIdentRe.MatchString(col) {
				return fmt.Errorf("%s column_map key %q is not a valid SQL identifier", c.Sink.Type, col)
			}
			if parentReserved[strings.ToLower(col)] {
				return fmt.Errorf("%s column_map key %q collides with built-in column", c.Sink.Type, col)
			}
		}
		fkCol := strings.ToLower(strings.TrimSpace(c.Sink.ChildForeignKey))
		if fkCol == "" {
			fkCol = "parent_idempotency_key"
		}
		childReserved := map[string]bool{
			fkCol:          true,
			"line_index":   true,
			"payload":      true,
			"delivered_at": true,
		}
		for col := range c.Sink.ChildColumns {
			if !validSQLIdentRe.MatchString(col) {
				return fmt.Errorf("%s child_columns key %q is not a valid SQL identifier", c.Sink.Type, col)
			}
			if childReserved[strings.ToLower(col)] {
				return fmt.Errorf("%s child_columns key %q collides with built-in column", c.Sink.Type, col)
			}
		}
	default:
		return fmt.Errorf("unsupported sink type %q", c.Sink.Type)
	}
	return nil
}

// Redacted returns a shallow copy safe to serialize to non-admin roles (clerk/manager)
// without exposing plaintext database DSNs, webhook authorization headers, or raw YAML secrets.
func (c *Config) Redacted() *Config {
	if c == nil {
		return nil
	}
	cp := *c
	cp.RawYAML = ""
	cp.Sink.DSN = ""
	if len(cp.Sink.Headers) > 0 {
		redactedHeaders := make(map[string]string, len(cp.Sink.Headers))
		for k := range cp.Sink.Headers {
			redactedHeaders[k] = "***"
		}
		cp.Sink.Headers = redactedHeaders
	}
	return &cp
}

// SchemaAsMap converts the typed schema into a generic map for ExtractorPlugins.
func (c *Config) SchemaAsMap() map[string]any {
	out := make(map[string]any, len(c.Schema))
	for k, v := range c.Schema {
		entry := map[string]any{
			"type":        v.Type,
			"required":    v.Required,
			"description": v.Description,
		}
		if v.Default != nil {
			entry["default"] = v.Default
		}
		if len(v.Enum) > 0 {
			entry["enum"] = v.Enum
		}
		if len(v.Items) > 0 {
			items := make(map[string]any, len(v.Items))
			for ik, iv := range v.Items {
				itemEntry := map[string]any{"type": iv.Type, "description": iv.Description}
				if len(iv.Enum) > 0 {
					itemEntry["enum"] = iv.Enum
				}
				items[ik] = itemEntry
			}
			entry["items"] = items
		}
		out[k] = entry
	}
	if strings.TrimSpace(c.Extractor.Instructions) != "" {
		out["_instructions"] = strings.TrimSpace(c.Extractor.Instructions)
	}
	return out
}

// PrimaryKeyField extracts the primary document identifier field from sink.idempotency_key
// (for example "{{ vendor_name }}::{{ invoice_number }}" -> "invoice_number",
// "{{ bl_number }}" -> "bl_number"), falling back to "idempotency_key" when unset.
func (c *Config) PrimaryKeyField() string {
	if c == nil {
		return "idempotency_key"
	}
	matches := templateTokenRe.FindAllStringSubmatch(c.Sink.IdempotencyKey, -1)
	if len(matches) == 0 {
		return "idempotency_key"
	}
	// Prefer the last token in composite keys (typically the document number, e.g. vendor::doc_no).
	for i := len(matches) - 1; i >= 0; i-- {
		if len(matches[i]) >= 2 && strings.TrimSpace(matches[i][1]) != "" {
			return strings.TrimSpace(matches[i][1])
		}
	}
	return "idempotency_key"
}

// RenderIdempotencyKey computes a normalized deterministic business key from extracted data.
func (c *Config) RenderIdempotencyKey(data map[string]any, fallbackDocID string) string {
	tmpl := strings.TrimSpace(c.Sink.IdempotencyKey)
	if tmpl == "" {
		return c.Pipeline + ":" + fallbackDocID
	}
	missing := false
	rendered := templateTokenRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		parts := templateTokenRe.FindStringSubmatch(match)
		if len(parts) < 2 {
			missing = true
			return ""
		}
		val, ok := data[parts[1]]
		if !ok || val == nil {
			missing = true
			return ""
		}
		s := strings.ToLower(strings.TrimSpace(textnorm.FoldUnicodeText(fmt.Sprint(val))))
		if s == "" {
			missing = true
			return ""
		}
		return strings.Join(strings.Fields(s), "_")
	})
	if missing || strings.TrimSpace(rendered) == "" {
		return c.Pipeline + ":" + fallbackDocID
	}
	return c.Pipeline + ":" + rendered
}
