package templates

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestAllTemplatesConformToJSONSchema validates every embedded template and example pipeline
// directly against schemas/pipeline.schema.json so IDE schema definitions and runtime Go parsing
// can never drift silently.
func TestAllTemplatesConformToJSONSchema(t *testing.T) {
	rawSchema, err := os.ReadFile(filepath.Join("..", "schemas", "pipeline.schema.json"))
	if err != nil {
		t.Fatalf("read schemas/pipeline.schema.json: %v", err)
	}
	var rootSchema map[string]any
	if err := json.Unmarshal(rawSchema, &rootSchema); err != nil {
		t.Fatalf("parse pipeline.schema.json: %v", err)
	}

	var yamlFiles []string
	for _, root := range []string{".", filepath.Join("..", "examples", "pipelines"), filepath.Join("..", "examples", "integrations")} {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				if p != root && (d.Name() == "fixtures" || strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".yaml" && ext != ".yml" {
				return nil
			}
			// Skip docker-compose files inside examples/integrations.
			if strings.Contains(strings.ToLower(d.Name()), "compose") {
				return nil
			}
			yamlFiles = append(yamlFiles, p)
			return nil
		})
	}
	if len(yamlFiles) < 18 {
		t.Fatalf("expected at least 18 pipeline YAML files to validate against JSON Schema, found %d", len(yamlFiles))
	}

	for _, path := range yamlFiles {
		t.Run(filepath.ToSlash(path), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			var doc any
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("yaml unmarshal %s: %v", path, err)
			}
			if errs := validateAgainstSchema(rootSchema, rootSchema, doc, "$"); len(errs) > 0 {
				t.Fatalf("JSON Schema violations in %s:\n  - %s", path, strings.Join(errs, "\n  - "))
			}
		})
	}
}

func validateAgainstSchema(root, node map[string]any, val any, path string) []string {
	if ref, ok := node["$ref"].(string); ok && strings.HasPrefix(ref, "#/$defs/") {
		defName := strings.TrimPrefix(ref, "#/$defs/")
		if defs, ok := root["$defs"].(map[string]any); ok {
			if target, ok := defs[defName].(map[string]any); ok {
				return validateAgainstSchema(root, target, val, path)
			}
		}
		return []string{fmt.Sprintf("%s: unresolved $ref %q", path, ref)}
	}

	var errs []string
	if typ, ok := node["type"].(string); ok {
		if !matchesJSONType(typ, val) {
			return []string{fmt.Sprintf("%s: expected type %s, got %T (%v)", path, typ, val, val)}
		}
	}
	if enumRaw, ok := node["enum"].([]any); ok && len(enumRaw) > 0 {
		matched := false
		for _, allowed := range enumRaw {
			if fmt.Sprint(allowed) == fmt.Sprint(val) {
				matched = true
				break
			}
		}
		if !matched {
			errs = append(errs, fmt.Sprintf("%s: value %v not in enum %v", path, val, enumRaw))
		}
	}
	if pat, ok := node["pattern"].(string); ok {
		if s, ok := val.(string); ok {
			if re, err := regexp.Compile(pat); err == nil && !re.MatchString(s) {
				errs = append(errs, fmt.Sprintf("%s: %q does not match pattern %q", path, s, pat))
			}
		}
	}
	if num, ok := asFloat(val); ok {
		if minV, ok := asFloat(node["minimum"]); ok && num < minV {
			errs = append(errs, fmt.Sprintf("%s: %v < minimum %v", path, num, minV))
		}
		if maxV, ok := asFloat(node["maximum"]); ok && num > maxV {
			errs = append(errs, fmt.Sprintf("%s: %v > maximum %v", path, num, maxV))
		}
	}

	if obj, ok := val.(map[string]any); ok {
		if reqRaw, ok := node["required"].([]any); ok {
			for _, r := range reqRaw {
				key := fmt.Sprint(r)
				if _, exists := obj[key]; !exists {
					errs = append(errs, fmt.Sprintf("%s: missing required property %q", path, key))
				}
			}
		}
		if minProps, ok := asFloat(node["minProperties"]); ok && float64(len(obj)) < minProps {
			errs = append(errs, fmt.Sprintf("%s: has %d properties, minProperties=%v", path, len(obj), minProps))
		}
		props, _ := node["properties"].(map[string]any)
		addProps := node["additionalProperties"]
		for k, v := range obj {
			childPath := path + "." + k
			if props != nil {
				if propSchema, exists := props[k].(map[string]any); exists {
					errs = append(errs, validateAgainstSchema(root, propSchema, v, childPath)...)
					continue
				}
			}
			switch ap := addProps.(type) {
			case bool:
				if !ap {
					errs = append(errs, fmt.Sprintf("%s: unknown property %q not allowed by additionalProperties:false", path, k))
				}
			case map[string]any:
				errs = append(errs, validateAgainstSchema(root, ap, v, childPath)...)
			}
		}
	}

	if arr, ok := val.([]any); ok {
		if itemSchema, ok := node["items"].(map[string]any); ok {
			for i, item := range arr {
				errs = append(errs, validateAgainstSchema(root, itemSchema, item, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
	}
	return errs
}

func matchesJSONType(typ string, val any) bool {
	switch typ {
	case "object":
		_, ok := val.(map[string]any)
		return ok
	case "array":
		_, ok := val.([]any)
		return ok
	case "string":
		_, ok := val.(string)
		return ok
	case "boolean":
		_, ok := val.(bool)
		return ok
	case "integer":
		switch v := val.(type) {
		case int, int64, uint64:
			return true
		case float64:
			return v == float64(int64(v))
		}
		return false
	case "number":
		_, ok := asFloat(val)
		return ok
	default:
		return true
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	default:
		return 0, false
	}
}
