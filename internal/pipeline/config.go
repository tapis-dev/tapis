package pipeline

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config defines a declarative Tapis document-to-database pipeline.
type Config struct {
	Pipeline    string                 `yaml:"pipeline" json:"pipeline"`
	Version     int                    `yaml:"version" json:"version"`
	Description string                 `yaml:"description,omitempty" json:"description,omitempty"`
	Extractor   ExtractorConfig        `yaml:"extractor" json:"extractor"`
	Schema      map[string]FieldSpec   `yaml:"schema" json:"schema"`
	Validators  []ValidatorRule        `yaml:"validators" json:"validators"`
	Routing     RoutingConfig          `yaml:"routing" json:"routing"`
	Sink        SinkConfig             `yaml:"sink" json:"sink"`
	RawYAML     string                 `yaml:"-" json:"raw_yaml,omitempty"`
}

type ExtractorConfig struct {
	Provider        string `yaml:"provider" json:"provider"`
	Model           string `yaml:"model" json:"model"`
	FallbackModel   string `yaml:"fallback_model,omitempty" json:"fallback_model,omitempty"`
	UseVendorMemory bool   `yaml:"use_vendor_memory" json:"use_vendor_memory"`
}

type FieldSpec struct {
	Type        string               `yaml:"type" json:"type"`
	Required    bool                 `yaml:"required,omitempty" json:"required,omitempty"`
	Default     any                  `yaml:"default,omitempty" json:"default,omitempty"`
	Description string               `yaml:"description,omitempty" json:"description,omitempty"`
	Items       map[string]FieldSpec `yaml:"items,omitempty" json:"items,omitempty"`
}

type ValidatorRule struct {
	Name          string   `yaml:"name" json:"name"`
	Type          string   `yaml:"type" json:"type"`
	Field         string   `yaml:"field,omitempty" json:"field,omitempty"`
	ArrayField    string   `yaml:"array_field,omitempty" json:"array_field,omitempty"`
	ItemField     string   `yaml:"item_field,omitempty" json:"item_field,omitempty"`
	LeftFields    []string `yaml:"left_fields,omitempty" json:"left_fields,omitempty"`
	TargetField   string   `yaml:"target_field,omitempty" json:"target_field,omitempty"`
	Tolerance     float64  `yaml:"tolerance,omitempty" json:"tolerance,omitempty"`
	Value         float64  `yaml:"value,omitempty" json:"value,omitempty"`
	Pattern       string   `yaml:"pattern,omitempty" json:"pattern,omitempty"`
	MaxPastDays   int      `yaml:"max_past_days,omitempty" json:"max_past_days,omitempty"`
	MaxFutureDays int      `yaml:"max_future_days,omitempty" json:"max_future_days,omitempty"`
	Message       string   `yaml:"message,omitempty" json:"message,omitempty"`
}

type RoutingConfig struct {
	MinConfidence float64 `yaml:"min_confidence" json:"min_confidence"`
	OnDuplicate   string  `yaml:"on_duplicate" json:"on_duplicate"` // review_queue | skip
}

type SinkConfig struct {
	Type           string            `yaml:"type" json:"type"` // jsonl | webhook
	Path           string            `yaml:"path,omitempty" json:"path,omitempty"`
	URL            string            `yaml:"url,omitempty" json:"url,omitempty"`
	Headers        map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	IdempotencyKey string            `yaml:"idempotency_key,omitempty" json:"idempotency_key,omitempty"`
}

var (
	validNameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)
	templateTokenRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)
)

// LoadFile reads, parses, and validates a YAML pipeline configuration from disk.
func LoadFile(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read pipeline %s: %w", path, err)
	}
	return Parse(raw)
}

// Parse decodes and validates YAML pipeline bytes.
func Parse(raw []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse pipeline yaml: %w", err)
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
	if strings.TrimSpace(c.Extractor.Provider) == "" {
		c.Extractor.Provider = "auto"
	}
	if strings.TrimSpace(c.Extractor.Model) == "" {
		c.Extractor.Model = "gpt-4o-mini"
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
}

// Validate checks structural invariants of a pipeline definition.
func (c *Config) Validate() error {
	if !validNameRe.MatchString(c.Pipeline) {
		return fmt.Errorf("invalid pipeline name %q: must match %s", c.Pipeline, validNameRe.String())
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
		if spec.Type == "array" && len(spec.Items) == 0 {
			return fmt.Errorf("array schema field %q must declare items", field)
		}
	}
	switch c.Extractor.Provider {
	case "auto", "demo", "openai_compat":
	default:
		return fmt.Errorf("unsupported extractor provider %q", c.Extractor.Provider)
	}
	for i, rule := range c.Validators {
		if strings.TrimSpace(rule.Name) == "" {
			return fmt.Errorf("validator[%d] missing name", i)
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
		case "gt", "gte":
			if rule.Field == "" {
				return fmt.Errorf("validator %q (%s) requires field", rule.Name, rule.Type)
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
		default:
			return fmt.Errorf("validator %q has unsupported type %q", rule.Name, rule.Type)
		}
	}
	switch c.Sink.Type {
	case "jsonl":
		if strings.TrimSpace(c.Sink.Path) == "" {
			return fmt.Errorf("jsonl sink requires path")
		}
	case "webhook":
		if strings.TrimSpace(c.Sink.URL) == "" {
			return fmt.Errorf("webhook sink requires url")
		}
	default:
		return fmt.Errorf("unsupported sink type %q", c.Sink.Type)
	}
	return nil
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
		if len(v.Items) > 0 {
			items := make(map[string]any, len(v.Items))
			for ik, iv := range v.Items {
				items[ik] = map[string]any{"type": iv.Type, "description": iv.Description}
			}
			entry["items"] = items
		}
		out[k] = entry
	}
	return out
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
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(val)))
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
