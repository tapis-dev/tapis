package expr

import (
	"math"
	"testing"
)

func TestNullAndNaNAndGetListSafety(t *testing.T) {
	ok, err := EvalBool(`str(doc.missing) == "" && !has_field({"a": null}, "a")`, map[string]any{"missing": nil})
	if err != nil || !ok {
		t.Fatalf("expected null handling to return empty string & has_field=false, got ok=%v err=%v", ok, err)
	}
	ok, err = EvalBool(`abs(-5) == 5.0 && round2(12) == 12.0 && size(get_list(doc, "line_items")) == 0`, map[string]any{})
	if err != nil || !ok {
		t.Fatalf("expected abs(int), round2(int), get_list on missing field to succeed, got ok=%v err=%v", ok, err)
	}
	if f := anyToFloat("NaN"); f != 0 || math.IsNaN(f) {
		t.Fatalf("NaN string must resolve to 0, got %v", f)
	}
	if f := anyToFloat("Inf"); f != 0 || math.IsInf(f, 0) {
		t.Fatalf("Inf string must resolve to 0, got %v", f)
	}
}
