package extractor

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tapis-dev/tapis/internal/plugin"
)

func buildSystemPrompt(schema map[string]any, hints []plugin.CorrectionHint) string {
	instructions := ""
	cleanSchema := make(map[string]any, len(schema))
	for k, v := range schema {
		if k == "_instructions" {
			if s, ok := v.(string); ok {
				instructions = strings.TrimSpace(s)
			}
			continue
		}
		cleanSchema[k] = v
	}
	schemaJSON, _ := json.MarshalIndent(cleanSchema, "", "  ")

	var extraBuilder strings.Builder
	if instructions != "" {
		extraBuilder.WriteString("\nPipeline-specific extraction instructions (follow strictly):\n")
		extraBuilder.WriteString(instructions)
		extraBuilder.WriteString("\n")
	}
	if len(hints) > 0 {
		extraBuilder.WriteString("\nHistorical human corrections for this vendor (follow these rules strictly):\n")
		for i, h := range hints {
			fmt.Fprintf(&extraBuilder, "%d. Vendor=%q Field=%q: previously extracted %v, corrected to %v.",
				i+1, h.VendorKey, h.Field, h.BeforeValue, h.AfterValue)
			if strings.TrimSpace(h.Note) != "" {
				fmt.Fprintf(&extraBuilder, " Reviewer note: %s", h.Note)
			}
			extraBuilder.WriteString("\n")
		}
	}

	return fmt.Sprintf(`You are Tapis, a strict structured document extractor.
Extract fields matching the exact schema below. Return ONLY valid JSON (no markdown fences) with these top-level keys:
- "data": object matching the schema
- "confidences": object mapping each top-level schema field name to a float between 0.0 and 1.0
- "bounding_boxes": optional object mapping field names to normalized coordinates {"page":1,"x":0.0,"y":0.0,"width":0.0,"height":0.0} (all values 0.0 to 1.0)

Schema:
%s
%s`, string(schemaJSON), extraBuilder.String())
}

func parseStructuredJSON(raw string) (map[string]any, map[string]float64, map[string]plugin.BoundingBox, float64, error) {
	cleaned := stripJSONFences(raw)

	var envelope struct {
		Data          map[string]any             `json:"data"`
		Confidences   map[string]float64         `json:"confidences"`
		BoundingBoxes map[string]json.RawMessage `json:"bounding_boxes"`
	}
	if err := json.Unmarshal([]byte(cleaned), &envelope); err != nil {
		return nil, nil, nil, 0, fmt.Errorf("decode extractor json: %w", err)
	}
	if envelope.Data == nil {
		envelope.Data = map[string]any{}
	}
	if envelope.Confidences == nil {
		envelope.Confidences = map[string]float64{}
	}

	bboxes := parseBoundingBoxes(envelope.BoundingBoxes)
	minConf := 1.0
	if len(envelope.Confidences) == 0 {
		minConf = 0.85
	} else {
		for _, c := range envelope.Confidences {
			if c < minConf {
				minConf = c
			}
		}
	}
	return envelope.Data, envelope.Confidences, bboxes, minConf, nil
}

func stripJSONFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if nl := strings.Index(s, "\n"); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}

func parseBoundingBoxes(raw map[string]json.RawMessage) map[string]plugin.BoundingBox {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]plugin.BoundingBox, len(raw))
	for field, msg := range raw {
		// Format 1: {"page":1,"x":0.1,"y":0.2,"width":0.3,"height":0.05}
		var box plugin.BoundingBox
		if err := json.Unmarshal(msg, &box); err == nil && (box.Width > 0 || box.Height > 0) {
			if box.Page <= 0 {
				box.Page = 1
			}
			out[field] = clampBox(box)
			continue
		}
		// Format 2: Gemini [ymin, xmin, ymax, xmax] scaled 0..1000
		var coords [4]float64
		if err := json.Unmarshal(msg, &coords); err == nil && (coords[2] > coords[0] && coords[3] > coords[1]) {
			scale := 1.0
			if coords[2] > 1.0 || coords[3] > 1.0 {
				scale = 1000.0
			}
			out[field] = clampBox(plugin.BoundingBox{
				Page:   1,
				X:      coords[1] / scale,
				Y:      coords[0] / scale,
				Width:  (coords[3] - coords[1]) / scale,
				Height: (coords[2] - coords[0]) / scale,
			})
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func clampBox(b plugin.BoundingBox) plugin.BoundingBox {
	clamp := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	b.X = clamp(b.X)
	b.Y = clamp(b.Y)
	b.Width = clamp(b.Width)
	b.Height = clamp(b.Height)
	return b
}
