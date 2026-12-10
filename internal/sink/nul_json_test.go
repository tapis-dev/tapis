package sink

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMarshalJSONStripNULPreservesLiteralBackslashU0000(t *testing.T) {
	data := map[string]any{
		"literal_escape": `text containing literal \u0000 sequence`,
		"actual_nul":     "hello\x00world",
		"nested": []map[string]any{
			{"desc": "item\x001", "note": `\u0000`},
		},
	}
	out, err := marshalJSONStripNUL(data)
	if err != nil {
		t.Fatalf("marshalJSONStripNUL: %v", err)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("expected valid JSON output, got invalid JSON: %s", out)
	}
	if strings.Contains(out, "\x00") {
		t.Fatalf("expected actual NUL bytes stripped, got: %q", out)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if decoded["literal_escape"] != `text containing literal \u0000 sequence` {
		t.Fatalf("literal \\u0000 text was corrupted: %q", decoded["literal_escape"])
	}
	if decoded["actual_nul"] != "helloworld" {
		t.Fatalf("actual NUL byte not stripped cleanly: %q", decoded["actual_nul"])
	}
}
