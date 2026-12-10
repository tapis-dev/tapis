package extractor

import (
	"sort"
	"strings"
)

// CompileGeminiResponseSchema compiles a Tapis declarative YAML schema map into a native
// Google Gemini generationConfig.responseSchema object for strict constrained decoding.
// Preserves optional bounding_boxes and marks non-required fields nullable to avoid
// forced hallucination on missing document fields. Returns nil when schema has no concrete fields.
func CompileGeminiResponseSchema(schema map[string]any) map[string]any {
	dataProps := make(map[string]any)
	dataRequired := make([]string, 0)
	confProps := make(map[string]any)
	bboxProps := make(map[string]any)

	bboxItemSchema := map[string]any{
		"type":     "OBJECT",
		"nullable": true,
		"properties": map[string]any{
			"page":   map[string]any{"type": "INTEGER"},
			"x":      map[string]any{"type": "NUMBER"},
			"y":      map[string]any{"type": "NUMBER"},
			"width":  map[string]any{"type": "NUMBER"},
			"height": map[string]any{"type": "NUMBER"},
		},
	}

	for field, rawSpec := range schema {
		if strings.HasPrefix(field, "_") {
			continue
		}
		specMap, ok := rawSpec.(map[string]any)
		if !ok {
			continue
		}
		req, _ := specMap["required"].(bool)
		fieldSchema := compileGeminiField(specMap, req)
		if fieldSchema == nil {
			continue
		}
		dataProps[field] = fieldSchema
		confProps[field] = map[string]any{"type": "NUMBER"}
		bboxProps[field] = bboxItemSchema
		if req {
			dataRequired = append(dataRequired, field)
		}
	}
	if len(dataProps) == 0 {
		return nil
	}
	sort.Strings(dataRequired)

	dataObj := map[string]any{
		"type":       "OBJECT",
		"properties": dataProps,
	}
	if len(dataRequired) > 0 {
		dataObj["required"] = dataRequired
	}

	return map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"data": dataObj,
			"confidences": map[string]any{
				"type":       "OBJECT",
				"properties": confProps,
			},
			"bounding_boxes": map[string]any{
				"type":       "OBJECT",
				"nullable":   true,
				"properties": bboxProps,
			},
		},
		"required": []string{"data", "confidences"},
	}
}

func compileGeminiField(spec map[string]any, required bool) map[string]any {
	typ := strings.ToLower(strings.TrimSpace(toStringVal(spec["type"])))
	out := map[string]any{}
	switch typ {
	case "number":
		out["type"] = "NUMBER"
	case "boolean":
		out["type"] = "BOOLEAN"
	case "array":
		out["type"] = "ARRAY"
		itemProps := make(map[string]any)
		if rawItems, ok := spec["items"].(map[string]any); ok {
			for col, rawCol := range rawItems {
				if colMap, ok := rawCol.(map[string]any); ok {
					colReq, _ := colMap["required"].(bool)
					if compiled := compileGeminiField(colMap, colReq); compiled != nil {
						itemProps[col] = compiled
					}
				}
			}
		}
		if len(itemProps) > 0 {
			out["items"] = map[string]any{
				"type":       "OBJECT",
				"properties": itemProps,
			}
		} else {
			out["items"] = map[string]any{"type": "STRING"}
		}
	default: // string, date
		out["type"] = "STRING"
	}
	if !required {
		out["nullable"] = true
	}
	return out
}

func toStringVal(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func isUnsupportedResponseSchemaErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return (strings.Contains(msg, "responseschema") || strings.Contains(msg, "response_schema") || strings.Contains(msg, "json_schema") || strings.Contains(msg, "schema")) &&
		(strings.Contains(msg, "http 400") || strings.Contains(msg, "http 422") || strings.Contains(msg, "invalid") || strings.Contains(msg, "unsupported") || strings.Contains(msg, "not support") || strings.Contains(msg, "unknown"))
}
