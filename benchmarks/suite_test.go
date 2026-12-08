package benchmarks

import (
	"context"
	"testing"
)

func TestHardDocumentBenchmarkSuite(t *testing.T) {
	summary, err := Run(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("benchmark run failed: %v", err)
	}
	if summary.TotalCases != 24 {
		t.Fatalf("expected 24 benchmark scenarios, got %d", summary.TotalCases)
	}
	for _, r := range summary.Cases {
		if !r.Passed {
			t.Errorf("case %s (%s) failed: expected=%s actual=%s normOK=%v rules=%v",
				r.ID, r.Name, r.Expected, r.Actual, r.NormalizedOK, r.TriggeredRules)
		}
	}
	if summary.TapisDirtyLeaks != 0 {
		t.Fatalf("expected 0 dirty leaks with Tapis guardrails, got %d", summary.TapisDirtyLeaks)
	}
	if summary.RawLLMDirtyLeaks != summary.DirtyCasesTotal {
		t.Fatalf("expected raw confidence-only baseline to leak all %d subtle dirty cases, got %d",
			summary.DirtyCasesTotal, summary.RawLLMDirtyLeaks)
	}
	if summary.VendorMemoryDay1Pass || !summary.VendorMemoryDay2Pass || summary.VendorMemoryHintCount == 0 {
		t.Fatalf("vendor memory flywheel check failed: day1=%v day2=%v hints=%d",
			summary.VendorMemoryDay1Pass, summary.VendorMemoryDay2Pass, summary.VendorMemoryHintCount)
	}
}
