package engine

import (
	"fmt"
	"strings"

	"github.com/tapis-dev/tapis/internal/normalizer"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/validator"
)

// PolicyActor identifies the caller requesting a state-changing or sensitive read action
// across REST API, MCP, CLI, or future policy gateways.
type PolicyActor struct {
	Channel             string // "api" | "mcp" | "cli"
	Role                string // "admin" | "manager" | "clerk" | "agent"
	AllowPolicyApproval bool   // explicit opt-in for automated/MCP policy-flagged approvals
}

// PolicyDecision is the deterministic result of evaluating a guardrail check.
type PolicyDecision struct {
	Allowed        bool   `json:"allowed"`
	Code           string `json:"code,omitempty"`   // "policy_signoff_required" | "force_override_denied"
	Reason         string `json:"reason,omitempty"` // human-readable audit explanation
	TriggeredCount int    `json:"triggered_count,omitempty"`
}

// EvaluateApprovalPolicy centralizes approval governance across REST API and MCP so
// high-risk review triggers (require_review_if) and exception overrides (force=true)
// are enforced identically regardless of transport channel.
func EvaluateApprovalPolicy(cfg *pipeline.Config, data map[string]any, force bool, actor PolicyActor) PolicyDecision {
	role := strings.ToLower(strings.TrimSpace(actor.Role))
	channel := strings.ToLower(strings.TrimSpace(actor.Channel))

	if force {
		if channel == "mcp" || role == "agent" {
			return PolicyDecision{
				Allowed: false,
				Code:    "force_override_denied",
				Reason:  "AI agents cannot force-override failed deterministic validation rules via MCP",
			}
		}
		if role != "" && role != "admin" && role != "manager" {
			return PolicyDecision{
				Allowed: false,
				Code:    "force_override_denied",
				Reason:  fmt.Sprintf("role %q cannot force-override failed checks; manager or admin role is required", role),
			}
		}
	}

	// Never allow an automated AI agent or clerk to approve a document quarantined by the prompt-injection scanner.
	if hasSecurityFlags(data) {
		if channel == "mcp" || role == "agent" {
			return PolicyDecision{
				Allowed: false,
				Code:    "prompt_injection_quarantined",
				Reason:  "document was quarantined by prompt_injection_guard and requires human inspection in Tapis Studio",
			}
		}
		if role == "clerk" {
			return PolicyDecision{
				Allowed: false,
				Code:    "prompt_injection_quarantined",
				Reason:  "manager or admin role required to approve prompt-injection quarantined documents",
			}
		}
	}

	if cfg == nil || len(cfg.Routing.RequireReviewIf) == 0 {
		return PolicyDecision{Allowed: true}
	}
	normData := normalizer.Apply(cfg, data)
	triggers := validator.EvaluateReviewTriggers(cfg, normData)
	if len(triggers) == 0 {
		return PolicyDecision{Allowed: true}
	}

	if channel == "mcp" || role == "agent" {
		if actor.AllowPolicyApproval {
			return PolicyDecision{Allowed: true, TriggeredCount: len(triggers)}
		}
		return PolicyDecision{
			Allowed:        false,
			Code:           "policy_signoff_required",
			TriggeredCount: len(triggers),
			Reason:         fmt.Sprintf("policy approval guardrail: document triggers require_review_if (%s); approve in Tapis Studio or start with --allow-policy-approval", triggers[0].Message),
		}
	}

	if role == "clerk" {
		return PolicyDecision{
			Allowed:        false,
			Code:           "policy_signoff_required",
			TriggeredCount: len(triggers),
			Reason:         fmt.Sprintf("manager or admin role required to approve policy-flagged document (%s)", triggers[0].Message),
		}
	}

	return PolicyDecision{Allowed: true, TriggeredCount: len(triggers)}
}

func hasSecurityFlags(data map[string]any) bool {
	if data == nil {
		return false
	}
	raw, ok := data["_security_flags"]
	if !ok || raw == nil {
		return false
	}
	switch v := raw.(type) {
	case []string:
		return len(v) > 0
	case []any:
		return len(v) > 0
	case string:
		return strings.TrimSpace(v) != ""
	default:
		return false
	}
}

// SanitizeDocumentRecord masks compliance.pii_fields on a document record when includePII is false.
func SanitizeDocumentRecord(cfg *pipeline.Config, doc *store.DocumentRecord, includePII bool) {
	if doc == nil || cfg == nil || includePII || len(cfg.Compliance.PIIFields) == 0 {
		return
	}
	doc.FinalData = MaskPII(cfg, doc.FinalData)
}

// SanitizeDocumentDetail enforces PII masking and sink secret redaction on a DocumentDetail
// through one unified guardrail entry point.
func SanitizeDocumentDetail(detail *DocumentDetail, includePII, includeSecrets bool) {
	if detail == nil || detail.Pipeline == nil {
		return
	}
	cfg := detail.Pipeline
	if !includePII && len(cfg.Compliance.PIIFields) > 0 {
		if detail.Document != nil {
			detail.Document.FinalData = MaskPII(cfg, detail.Document.FinalData)
		}
		if detail.Extraction != nil {
			cp := *detail.Extraction
			cp.Data = MaskPII(cfg, detail.Extraction.Data)
			detail.Extraction = &cp
		}
	}
	if !includeSecrets {
		detail.Pipeline = cfg.Redacted()
	}
}

// SanitizeCorrectionRecord returns a copy of rec with compliance.pii_fields masked when includePII is false.
func SanitizeCorrectionRecord(cfg *pipeline.Config, rec store.CorrectionRecord, includePII bool) store.CorrectionRecord {
	cp := rec
	if !includePII && cfg != nil && len(cfg.Compliance.PIIFields) > 0 {
		cp.BeforeData = MaskPII(cfg, rec.BeforeData)
		cp.AfterData = MaskPII(cfg, rec.AfterData)
	}
	return cp
}
