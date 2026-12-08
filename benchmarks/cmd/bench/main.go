package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/tapis-dev/tapis/benchmarks"
)

func main() {
	asJSON := flag.Bool("json", false, "Emit machine-readable JSON benchmark report")
	flag.Parse()

	tmpDir, err := os.MkdirTemp("", "tapis-bench-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmpDir)

	summary, err := benchmarks.Run(context.Background(), tmpDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "benchmark failed: %v\n", err)
		os.Exit(1)
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(summary)
		return
	}

	fmt.Println("Tapis Hard-Document Deterministic Guardrail Benchmark (24 Scenarios)")
	fmt.Println("====================================================================")
	for _, r := range summary.Cases {
		status := "PASS"
		if !r.Passed {
			status = "FAIL"
		}
		fmt.Printf("[%s] %-3s %-16s %-22s (%4d us) %s\n",
			status, r.ID, r.Category, r.Actual, r.DurationMicros, r.Name)
	}
	fmt.Println()
	fmt.Println("Aggregate Comparison: Raw High-Confidence VLM -> DB vs Tapis Guardrails")
	fmt.Println("-----------------------------------------------------------------------")
	fmt.Printf("  Benchmark Suite Verified   : %d / %d cases passed\n", summary.SuitePassed, summary.TotalCases)
	fmt.Printf("  Dirty-Record Leakage (Raw) : %d / %d (%.1f%% leaked directly to DB)\n",
		summary.RawLLMDirtyLeaks, summary.DirtyCasesTotal, summary.RawLLMLeakRatePct)
	fmt.Printf("  Dirty-Record Leakage (Tapis): %d / %d (%.1f%% leaked)\n",
		summary.TapisDirtyLeaks, summary.DirtyCasesTotal, summary.TapisLeakRatePct)
	fmt.Printf("  Policy Sign-Off Enforced   : %d / %d (100%% held for manager/officer review)\n",
		summary.PolicyEnforced, summary.PolicyCasesTotal)
	fmt.Printf("  Regional Normalization     : %d / %d messy dates/currencies/refs recovered\n",
		summary.NormalizationPassed, summary.NormalizationTotal)
	fmt.Printf("  Clean Straight-Through STP : %d / %d auto-approved without false positives\n",
		summary.CleanSTPPassed, summary.CleanSTPTotal)
	fmt.Printf("  Vendor Memory Flywheel     : Day-1 pass=%v -> %d hint(s) injected -> Day-2 pass=%v\n",
		summary.VendorMemoryDay1Pass, summary.VendorMemoryHintCount, summary.VendorMemoryDay2Pass)
	fmt.Printf("  Guardrail Latency Overhead : avg %.1f us | p95 %d us per document\n",
		summary.AvgGuardrailMicros, summary.P95GuardrailMicros)

	if summary.SuitePassed != summary.TotalCases || summary.TapisDirtyLeaks != 0 {
		os.Exit(1)
	}
}
