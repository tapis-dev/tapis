package extractor

import (
	"strings"
)

// CompileGeminiResponseSchema compiles a Tapis declarative YAML schema map into a native
// Google Gemini generationConfig.responseSchema object for strict constrained decoding.
// Returns nil when the schema has no concrete fields.
func CompileGeminiResponseSchema(schema map[string]any) map[string]any {
	dataProps := make(map[string]any)
	dataRequired := make([]string, 0)
	confProps := make(map[string]any)

	for field, rawSpec := range schema {
		if strings.HasPrefix(field, "_") {
			continue
		}
		specMap, ok := rawSpec.(map[string]any)
		if !ok {
			continue
		}
		fieldSchema := compileGeminiField(specMap)
		if fieldSchema == nil {
			continue
		}
		dataProps[field] = fieldSchema
		confProps[field] = map[string]any{"type": "NUMBER"}
		if req, _ := specMap["required"].(bool); req {
			dataRequired = append(dataRequired, field)
		}
	}
	if len(dataProps) == 0 {
		return nil
	}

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
		},
		"required": []string{"data", "confidences"},
	}
}

func compileGeminiField(spec map[string]any) map[string]any {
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
					if compiled := compileGeminiField(colMap); compiled != nil {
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
	if rawEnum, ok := spec["enum"].([]string); ok && len(rawEnum) > 0 && out["type"] == "STRING" {
		out["enum"] = rawEnum
	} else if rawEnumAny, ok := spec["enum"].([]any); ok && len(rawEnumAny) > 0 && out["type"] == "STRING" {
		vals := make([]string, 0, len(rawEnumAny))
		for _, item := range rawEnumAny {
			if s := strings.TrimSpace(toStringVal(item)); s != "" {
				vals = append(vals, s)
			}
		}
		if len(vals) > 0 {
			out["enum"] = vals
		}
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
