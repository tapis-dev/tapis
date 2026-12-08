package validator

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/tapis-dev/tapis/internal/normalizer"
	"github.com/tapis-dev/tapis/internal/pipeline"
)

// FixtureSuite defines deterministic pass/fail and policy-trigger regression cases
// for a declarative Tapis pipeline template.
type FixtureSuite struct {
	TemplateID string        `json:"template_id,omitempty"`
	Cases      []FixtureCase `json:"cases"`
}

// FixtureCase tests a single extracted document payload against a pipeline YAML.
type FixtureCase struct {
	Name                string         `json:"name"`
	Data                map[string]any `json:"data"`
	ExpectPass          bool           `json:"expect_pass"`
	ExpectRules         []string       `json:"expect_rules,omitempty"`
	ExpectReviewTrigger bool           `json:"expect_review_trigger,omitempty"`
	ExpectNormalized    map[string]any `json:"expect_normalized,omitempty"`
}

// FixtureResult captures the outcome of running one FixtureCase.
type FixtureResult struct {
	Name       string
	Passed     bool
	Detail     string
	RuleErrors []string
	Triggers   int
}

// LoadFixtureSuite reads a JSON fixture file from disk.
func LoadFixtureSuite(path string) (*FixtureSuite, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read fixture %s: %w", path, err)
	}
	var suite FixtureSuite
	if err := json.Unmarshal(raw, &suite); err != nil {
		return nil, fmt.Errorf("parse fixture %s: %w", path, err)
	}
	if len(suite.Cases) == 0 {
		return nil, fmt.Errorf("fixture %s contains no test cases", path)
	}
	return &suite, nil
}

// RunFixtureSuite evaluates every case in suite against cfg and returns per-case results.
func RunFixtureSuite(ctx context.Context, cfg *pipeline.Config, suite *FixtureSuite) []FixtureResult {
	results := make([]FixtureResult, 0, len(suite.Cases))
	for _, tc := range suite.Cases {
		normData := normalizer.Apply(cfg, tc.Data)
		errs := EvaluateWithOptions(ctx, cfg, normData, Options{})
		triggers := EvaluateReviewTriggers(cfg, normData)

		gotRuleNames := make([]string, 0, len(errs))
		ruleSet := make(map[string]bool, len(errs))
		for _, e := range errs {
			gotRuleNames = append(gotRuleNames, e.Rule)
			ruleSet[e.Rule] = true
		}

		ok := true
		var reasons []string

		if tc.ExpectPass && len(errs) > 0 {
			ok = false
			reasons = append(reasons, fmt.Sprintf("expected pass, got errors [%s]", strings.Join(gotRuleNames, ", ")))
		}
		if !tc.ExpectPass && len(errs) == 0 {
			ok = false
			reasons = append(reasons, "expected validation failure, got 0 errors")
		}
		for _, wantRule := range tc.ExpectRules {
			if !ruleSet[wantRule] {
				ok = false
				reasons = append(reasons, fmt.Sprintf("missing expected rule %q (got [%s])", wantRule, strings.Join(gotRuleNames, ", ")))
			}
		}
		if tc.ExpectReviewTrigger && len(triggers) == 0 {
			ok = false
			reasons = append(reasons, "expected require_review_if trigger to fire, got 0 triggers")
		}
		if !tc.ExpectReviewTrigger && tc.ExpectPass && len(triggers) > 0 {
			ok = false
			reasons = append(reasons, fmt.Sprintf("unexpected require_review_if trigger fired (%d)", len(triggers)))
		}
		for k, want := range tc.ExpectNormalized {
			got := normData[k]
			if isNumericValue(want) {
				if wf, okW := toFloat(want); okW {
					if gf, okG := toFloat(got); okG && math.Abs(wf-gf) <= 1e-6 {
						continue
					}
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				ok = false
				reasons = append(reasons, fmt.Sprintf("normalized %s=%v, want %v", k, got, want))
			}
		}

		detail := "ok"
		if !ok {
			detail = strings.Join(reasons, "; ")
		}
		results = append(results, FixtureResult{
			Name:       tc.Name,
			Passed:     ok,
			Detail:     detail,
			RuleErrors: gotRuleNames,
			Triggers:   len(triggers),
		})
	}
	return results
}

func isNumericValue(v any) bool {
	switch v.(type) {
	case float64, float32, int, int32, int64, uint, uint32, uint64, json.Number:
		return true
	default:
		return false
	}
}
