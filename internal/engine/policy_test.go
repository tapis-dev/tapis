package engine

import (
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

func TestEvaluateApprovalPolicyUnifiedGuardrails(t *testing.T) {
	cfg, err := pipeline.Parse([]byte(`
pipeline: policy_test
version: 1
extractor:
  provider: demo
  model: tapis-demo-v1
  memory_key_field: carrier_name
schema:
  carrier_name: { type: string, required: true }
  bl_number:    { type: string, required: true }
  total:        { type: number, required: true }
routing:
  require_review_if:
    - field: total
      op: gte
      value: 10000
      message: "High value >= 10000 requires manager sign-off"
sink:
  type: jsonl
  path: ./data/out.jsonl
  idempotency_key: "{{ carrier_name }}::{{ bl_number }}"
`))
	if err != nil {
		t.Fatalf("parse pipeline: %v", err)
	}

	// Verify domain-agnostic PrimaryKeyField & deriveVendorKey
	if got := cfg.PrimaryKeyField(); got != "bl_number" {
		t.Fatalf("expected PrimaryKeyField bl_number, got %q", got)
	}
	if got := deriveVendorKey(cfg, map[string]any{"carrier_name": "Maersk Line"}); got != "maersk_line" {
		t.Fatalf("expected memory_key_field carrier_name -> maersk_line, got %q", got)
	}

	highVal := map[string]any{"carrier_name": "Maersk", "bl_number": "BL-1", "total": 15000.0}
	lowVal := map[string]any{"carrier_name": "Maersk", "bl_number": "BL-2", "total": 500.0}

	// 1. MCP agent cannot force-override
	dec := EvaluateApprovalPolicy(cfg, lowVal, true, PolicyActor{Channel: "mcp", Role: "agent"})
	if dec.Allowed || dec.Code != "force_override_denied" {
		t.Fatalf("expected MCP force denied, got %+v", dec)
	}
	// 2. MCP agent blocked on high-value trigger unless AllowPolicyApproval
	dec = EvaluateApprovalPolicy(cfg, highVal, false, PolicyActor{Channel: "mcp", Role: "agent"})
	if dec.Allowed || dec.Code != "policy_signoff_required" {
		t.Fatalf("expected MCP policy trigger block, got %+v", dec)
	}
	dec = EvaluateApprovalPolicy(cfg, highVal, false, PolicyActor{Channel: "mcp", Role: "agent", AllowPolicyApproval: true})
	if !dec.Allowed {
		t.Fatalf("expected MCP AllowPolicyApproval to pass, got %+v", dec)
	}
	// 3. API clerk blocked on high-value trigger and force override; manager allowed
	if dec := EvaluateApprovalPolicy(cfg, highVal, false, PolicyActor{Channel: "api", Role: "clerk"}); dec.Allowed {
		t.Fatalf("expected clerk blocked on policy trigger, got %+v", dec)
	}
	if dec := EvaluateApprovalPolicy(cfg, lowVal, true, PolicyActor{Channel: "api", Role: "clerk"}); dec.Allowed {
		t.Fatalf("expected clerk blocked on force override, got %+v", dec)
	}
	if dec := EvaluateApprovalPolicy(cfg, highVal, true, PolicyActor{Channel: "api", Role: "manager"}); !dec.Allowed {
		t.Fatalf("expected manager allowed, got %+v", dec)
	}
}

func TestSanitizeCorrectionRecordMasksPII(t *testing.T) {
	cfg, _ := pipeline.Parse([]byte(`
pipeline: pii_test
version: 1
compliance:
  pii_fields: [ic_number]
schema:
  ic_number: { type: string }
  total:     { type: number }
sink:
  type: jsonl
  path: ./data/out.jsonl
`))
	rec := store.CorrectionRecord{
		ID:         "cor_1",
		BeforeData: map[string]any{"ic_number": "900101-14-5555", "total": 10},
		AfterData:  map[string]any{"ic_number": "900101-14-5555", "total": 12},
	}
	sanitized := SanitizeCorrectionRecord(cfg, rec, false)
	if sanitized.BeforeData["ic_number"] == "900101-14-5555" || sanitized.AfterData["ic_number"] == "900101-14-5555" {
		t.Fatalf("expected ic_number masked, got %+v", sanitized)
	}
}

func TestEvaluateApprovalPolicyNormalizesBeforeTriggerCheck(t *testing.T) {
	cfg, err := pipeline.Parse([]byte(`
pipeline: norm_policy_test
version: 1
schema:
  currency: { type: string, normalize: [currency_code] }
  total:    { type: number, normalize: [number_clean_eu] }
routing:
  require_review_if:
    - expr: 'get_str(doc, "currency") == "ARS" && get_num(doc, "total") >= 5000000.0'
      message: "Invoices >= 5,000,000 ARS require finance manager sign-off"
sink:
  type: jsonl
  path: ./data/out.jsonl
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// Un-normalized symbol "AR$" and EU thousands "5.250.000,00" MUST still trigger policy guardrail!
	unnormalized := map[string]any{"currency": "AR$", "total": "AR$ 5.250.000,00"}
	dec := EvaluateApprovalPolicy(cfg, unnormalized, false, PolicyActor{Channel: "mcp", Role: "agent"})
	if dec.Allowed || dec.Code != "policy_signoff_required" {
		t.Fatalf("expected un-normalized AR$ 5.250.000,00 to be blocked by policy guardrail, got %+v", dec)
	}
}
