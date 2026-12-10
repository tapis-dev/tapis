package validator

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tapis-dev/tapis/internal/expr"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/textnorm"
)

const (
	maxRegexCacheSize  = 2048
	maxRegexPatternLen = 4096
)

var (
	regexCacheMu sync.RWMutex
	regexCache   = make(map[string]*regexp.Regexp)
)

// LookupFunc looks up an approved document in targetPipeline where matchField == matchValue.
type LookupFunc func(targetPipeline, matchField, matchValue string) (map[string]any, bool, error)

// Options configures optional external dependencies during validation.
type Options struct {
	Lookup          LookupFunc
	HTTPClient      *http.Client
	DisableWebhooks bool // When true (e.g. MCP --read-only dry-run), skip outbound webhook validators
}

// Evaluate runs schema required/type checks and all deterministic validator rules.
func Evaluate(cfg *pipeline.Config, data map[string]any) []plugin.ValidationError {
	return EvaluateWithOptions(context.Background(), cfg, data, Options{})
}

// EvaluateWithLookup runs all deterministic validators including cross-document 2-way/3-way lookups.
func EvaluateWithLookup(cfg *pipeline.Config, data map[string]any, lookup LookupFunc) []plugin.ValidationError {
	return EvaluateWithOptions(context.Background(), cfg, data, Options{Lookup: lookup})
}

// EvaluateWithOptions runs schema checks, deterministic rules, CEL sandboxed expressions,
// cross-document lookups, and optional external compliance webhooks.
func EvaluateWithOptions(ctx context.Context, cfg *pipeline.Config, data map[string]any, opts Options) []plugin.ValidationError {
	lookup := opts.Lookup
	errs := make([]plugin.ValidationError, 0)

	// 1. Schema required and enum checks.
	for field, spec := range cfg.Schema {
		val, exists := data[field]
		if spec.Required && (!exists || isEmptyValue(val)) {
			errs = append(errs, plugin.ValidationError{
				Rule:    "schema_required",
				Field:   field,
				Message: fmt.Sprintf("Required field %q is missing", field),
			})
			continue
		}
		if exists && !isEmptyValue(val) {
			switch spec.Type {
			case "date":
				s := strings.TrimSpace(fmt.Sprint(val))
				parsed, err := time.Parse("2006-01-02", s)
				if err != nil || parsed.Year() < 1900 || parsed.Year() > 2200 {
					errs = append(errs, plugin.ValidationError{
						Rule:    "schema_type",
						Field:   field,
						Message: fmt.Sprintf("Field %q (%q) must be a valid Gregorian YYYY-MM-DD date", field, s),
					})
				}
			case "number":
				if _, ok := toFloat(val); !ok {
					errs = append(errs, plugin.ValidationError{
						Rule:    "schema_type",
						Field:   field,
						Message: fmt.Sprintf("Field %q (%q) must be a valid number", field, fmt.Sprint(val)),
					})
				}
			case "boolean":
				if !isValidBool(val) {
					errs = append(errs, plugin.ValidationError{
						Rule:    "schema_type",
						Field:   field,
						Message: fmt.Sprintf("Field %q (%q) must be a boolean (true or false)", field, fmt.Sprint(val)),
					})
				}
			case "array":
				items, ok := toSliceOfMaps(val)
				if !ok {
					errs = append(errs, plugin.ValidationError{
						Rule:    "schema_type",
						Field:   field,
						Message: fmt.Sprintf("Field %q must be a list of objects", field),
					})
				} else if len(spec.Items) > 0 {
					for idx, item := range items {
						for col, colSpec := range spec.Items {
							itemPath := fmt.Sprintf("%s[%d].%s", field, idx, col)
							colVal, colExists := item[col]
							if colSpec.Required && (!colExists || isEmptyValue(colVal)) {
								errs = append(errs, plugin.ValidationError{
									Rule:    "schema_required",
									Field:   itemPath,
									Message: fmt.Sprintf("Required item field %q is missing", itemPath),
								})
								continue
							}
							if !colExists || isEmptyValue(colVal) {
								continue
							}
							switch colSpec.Type {
							case "date":
								s := strings.TrimSpace(fmt.Sprint(colVal))
								parsed, err := time.Parse("2006-01-02", s)
								if err != nil || parsed.Year() < 1900 || parsed.Year() > 2200 {
									errs = append(errs, plugin.ValidationError{
										Rule:    "schema_type",
										Field:   itemPath,
										Message: fmt.Sprintf("Field %q (%q) must be a valid Gregorian YYYY-MM-DD date", itemPath, s),
									})
								}
							case "number":
								if _, ok := toFloat(colVal); !ok {
									errs = append(errs, plugin.ValidationError{
										Rule:    "schema_type",
										Field:   itemPath,
										Message: fmt.Sprintf("Field %q (%q) must be a valid number", itemPath, fmt.Sprint(colVal)),
									})
								}
							case "boolean":
								if !isValidBool(colVal) {
									errs = append(errs, plugin.ValidationError{
										Rule:    "schema_type",
										Field:   itemPath,
										Message: fmt.Sprintf("Field %q (%q) must be a boolean (true or false)", itemPath, fmt.Sprint(colVal)),
									})
								}
							}
							if len(colSpec.Enum) > 0 {
								s := strings.TrimSpace(fmt.Sprint(colVal))
								matched := false
								for _, allowed := range colSpec.Enum {
									if strings.EqualFold(s, allowed) {
										matched = true
										break
									}
								}
								if !matched {
									errs = append(errs, plugin.ValidationError{
										Rule:    "schema_enum",
										Field:   itemPath,
										Message: fmt.Sprintf("Field %q value %q must be one of [%s]", itemPath, s, strings.Join(colSpec.Enum, ", ")),
									})
								}
							}
						}
					}
				}
			}
		}
		if exists && !isEmptyValue(val) && len(spec.Enum) > 0 {
			s := strings.TrimSpace(fmt.Sprint(val))
			matched := false
			for _, allowed := range spec.Enum {
				if strings.EqualFold(s, allowed) {
					matched = true
					break
				}
			}
			if !matched {
				errs = append(errs, plugin.ValidationError{
					Rule:    "schema_enum",
					Field:   field,
					Message: fmt.Sprintf("Field %q value %q must be one of [%s]", field, s, strings.Join(spec.Enum, ", ")),
				})
			}
		}
	}

	// 2. Deterministic business rules (honoring optional `when` conditions).
	for _, rule := range cfg.Validators {
		if !conditionMatches(rule.When, data) {
			continue
		}
		switch rule.Type {
		case "sum_match":
			errs = append(errs, evalSumMatch(rule, data)...)
		case "add_match":
			errs = append(errs, evalAddMatch(rule, data)...)
		case "required":
			errs = append(errs, evalRequired(rule, data)...)
		case "gt", "gte", "lt", "lte":
			errs = append(errs, evalCompareOp(rule, data, rule.Type)...)
		case "regex":
			errs = append(errs, evalRegex(rule, data)...)
		case "date_range":
			errs = append(errs, evalDateRange(rule, data)...)
		case "date_compare":
			errs = append(errs, evalDateCompare(rule, data)...)
		case "lookup":
			errs = append(errs, evalLookup(rule, data, lookup)...)
		case "ratio_in":
			errs = append(errs, evalRatioIn(rule, data)...)
		case "in_set":
			errs = append(errs, evalInSet(rule, data)...)
		case "expr":
			errs = append(errs, evalExpr(rule, data)...)
		case "webhook":
			if !opts.DisableWebhooks {
				localOnly := cfg.Compliance.LocalOnly || strings.EqualFold(strings.TrimSpace(os.Getenv("TAPIS_FORCE_LOCAL_ONLY")), "true")
				errs = append(errs, evalWebhook(ctx, cfg.Pipeline, rule, data, localOnly, opts.HTTPClient)...)
			}
		}
	}

	return errs
}

func evalExpr(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	ok, err := expr.EvalBool(rule.Expr, data)
	field := rule.Field
	if field == "" {
		field = rule.Name
	}
	if err != nil {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   field,
			Message: fmt.Sprintf("%s (expr error: %v)", fallbackMsg(rule.Message, "Expression validation failed"), err),
		}}
	}
	if !ok {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Expression rule %q did not pass", rule.Name)),
		}}
	}
	return nil
}

// EvaluateReviewTriggers checks routing.require_review_if thresholds (e.g. total >= 10000)
// or sandboxed CEL expressions that force HITL review even when all math/schema checks pass.
func EvaluateReviewTriggers(cfg *pipeline.Config, data map[string]any) []plugin.ValidationError {
	triggers := make([]plugin.ValidationError, 0)
	for _, trig := range cfg.Routing.RequireReviewIf {
		if strings.TrimSpace(trig.Expr) != "" {
			fired, err := expr.EvalBool(trig.Expr, data)
			if err != nil || fired {
				field := trig.Field
				if field == "" {
					field = "policy"
				}
				msg := fallbackMsg(trig.Message, "Policy expression requires human review")
				if err != nil {
					msg = fmt.Sprintf("%s (expr error: %v)", msg, err)
				}
				triggers = append(triggers, plugin.ValidationError{
					Rule:    "require_review_if",
					Field:   field,
					Message: msg,
				})
			}
			continue
		}
		raw, ok := data[trig.Field]
		if !ok || isEmptyValue(raw) {
			continue
		}
		fired := false
		if trig.Op == "eq" {
			fired = strings.EqualFold(strings.TrimSpace(fmt.Sprint(raw)), strings.TrimSpace(fmt.Sprint(trig.Value)))
		} else {
			lhs, ok1 := toFloat(raw)
			rhs, ok2 := toFloat(trig.Value)
			if ok1 && ok2 {
				switch trig.Op {
				case "gt":
					fired = lhs > rhs
				case "gte":
					fired = lhs >= rhs
				case "lt":
					fired = lhs < rhs
				case "lte":
					fired = lhs <= rhs
				}
			}
		}
		if fired {
			msg := fallbackMsg(trig.Message, fmt.Sprintf("Policy requires human review when %s %s %v", trig.Field, trig.Op, trig.Value))
			triggers = append(triggers, plugin.ValidationError{
				Rule:    "require_review_if",
				Field:   trig.Field,
				Message: msg,
			})
		}
	}
	return triggers
}

func conditionMatches(cond *pipeline.ConditionSpec, data map[string]any) bool {
	if cond == nil || strings.TrimSpace(cond.Field) == "" {
		return true
	}
	raw, ok := data[cond.Field]
	if !ok || raw == nil {
		return false
	}
	strVal := strings.TrimSpace(fmt.Sprint(raw))
	if cond.Equals != "" && !strings.EqualFold(strVal, strings.TrimSpace(cond.Equals)) {
		return false
	}
	if cond.NotEquals != "" && strings.EqualFold(strVal, strings.TrimSpace(cond.NotEquals)) {
		return false
	}
	if len(cond.In) > 0 {
		matched := false
		for _, allowed := range cond.In {
			if strings.EqualFold(strVal, strings.TrimSpace(allowed)) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if cond.GT != nil {
		v, ok := toFloat(raw)
		if !ok || v <= *cond.GT {
			return false
		}
	}
	if cond.GTE != nil {
		v, ok := toFloat(raw)
		if !ok || v < *cond.GTE {
			return false
		}
	}
	if cond.LT != nil {
		v, ok := toFloat(raw)
		if !ok || v >= *cond.LT {
			return false
		}
	}
	if cond.LTE != nil {
		v, ok := toFloat(raw)
		if !ok || v > *cond.LTE {
			return false
		}
	}
	return true
}

func evalRatioIn(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	num, ok1 := toRat(data[rule.Field])
	den, ok2 := toRat(data[rule.DenominatorField])
	if !ok1 || !ok2 {
		return nil
	}
	if den.Sign() == 0 {
		if new(big.Rat).Abs(num).Cmp(big.NewRat(1, 1000000000)) <= 0 {
			return nil
		}
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fmt.Sprintf("%s (non-zero %s %.2f with zero %s)", fallbackMsg(rule.Message, "Ratio out of allowed tax/rate set"), rule.Field, ratToFloat(num), rule.DenominatorField),
		}}
	}
	ratio := new(big.Rat).Quo(num, den)
	tolFloat := rule.Tolerance
	if tolFloat <= 0 || math.IsNaN(tolFloat) || math.IsInf(tolFloat, 0) {
		tolFloat = 0.003
	}
	tol, ok := toRat(tolFloat)
	if !ok {
		tol = big.NewRat(3, 1000)
	}
	for _, allowed := range rule.AllowedRatios {
		if allowedRat, ok := toRat(allowed); ok {
			if ratAbsDiff(ratio, allowedRat).Cmp(tol) <= 0 {
				return nil
			}
		}
	}
	allowedStrs := make([]string, len(rule.AllowedRatios))
	for i, r := range rule.AllowedRatios {
		allowedStrs[i] = fmt.Sprintf("%.1f%%", r*100)
	}
	return []plugin.ValidationError{{
		Rule:  rule.Name,
		Field: rule.Field,
		Message: fmt.Sprintf("%s (computed %.2f%%, allowed: %s)",
			fallbackMsg(rule.Message, "Ratio out of allowed tax/rate set"), ratToFloat(ratio)*100, strings.Join(allowedStrs, ", ")),
	}}
}

func evalInSet(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	raw, ok := data[rule.Field]
	if !ok || isEmptyValue(raw) {
		return nil
	}
	s := strings.TrimSpace(fmt.Sprint(raw))
	for _, allowed := range rule.AllowedValues {
		if strings.EqualFold(s, allowed) {
			return nil
		}
	}
	return []plugin.ValidationError{{
		Rule:    rule.Name,
		Field:   rule.Field,
		Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q (%q) must be one of [%s]", rule.Field, s, strings.Join(rule.AllowedValues, ", "))),
	}}
}

func evalSumMatch(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	rawArr, ok := data[rule.ArrayField]
	if !ok || rawArr == nil {
		return nil
	}
	items, ok := toSliceOfMaps(rawArr)
	if !ok || len(items) == 0 {
		return nil
	}
	sum := new(big.Rat)
	for _, item := range items {
		if v, ok := toRat(item[rule.ItemField]); ok {
			sum.Add(sum, v)
		}
	}
	target, ok := toRat(data[rule.TargetField])
	if !ok {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.TargetField,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q must be a valid number", rule.TargetField)),
		}}
	}
	tolFloat := rule.Tolerance
	if tolFloat <= 0 || math.IsNaN(tolFloat) || math.IsInf(tolFloat, 0) {
		tolFloat = 0.01
	}
	tol, ok := toRat(tolFloat)
	if !ok {
		tol = big.NewRat(1, 100)
	}
	diff := ratAbsDiff(sum, target)
	if diff.Cmp(tol) > 0 {
		msg := fmt.Sprintf("%s (computed %.2f vs %s %.2f, diff %.2f)",
			fallbackMsg(rule.Message, "Line item sum mismatch"), ratToFloat(sum), rule.TargetField, ratToFloat(target), ratToFloat(diff))
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.TargetField,
			Message: msg,
		}}
	}
	return nil
}

func evalAddMatch(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	sum := new(big.Rat)
	for _, f := range rule.LeftFields {
		if v, ok := toRat(data[f]); ok {
			sum.Add(sum, v)
		}
	}
	for _, f := range rule.SubtractFields {
		if v, ok := toRat(data[f]); ok {
			sum.Sub(sum, v)
		}
	}
	target, ok := toRat(data[rule.TargetField])
	if !ok {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.TargetField,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q must be a valid number", rule.TargetField)),
		}}
	}
	tolFloat := rule.Tolerance
	if tolFloat <= 0 || math.IsNaN(tolFloat) || math.IsInf(tolFloat, 0) {
		tolFloat = 0.01
	}
	tol, ok := toRat(tolFloat)
	if !ok {
		tol = big.NewRat(1, 100)
	}
	diff := ratAbsDiff(sum, target)
	if diff.Cmp(tol) > 0 {
		formula := strings.Join(rule.LeftFields, " + ")
		if len(rule.SubtractFields) > 0 {
			formula += " - " + strings.Join(rule.SubtractFields, " - ")
		}
		msg := fmt.Sprintf("%s (%s = %.2f vs %s = %.2f, diff %.2f)",
			fallbackMsg(rule.Message, "Addition check failed"),
			formula, ratToFloat(sum), rule.TargetField, ratToFloat(target), ratToFloat(diff))
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.TargetField,
			Message: msg,
		}}
	}
	return nil
}

func evalRequired(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	val, exists := data[rule.Field]
	if !exists || isEmptyValue(val) {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q is required", rule.Field)),
		}}
	}
	return nil
}

func evalCompareOp(rule pipeline.ValidatorRule, data map[string]any, op string) []plugin.ValidationError {
	raw, exists := data[rule.Field]
	if !exists || isEmptyValue(raw) {
		return nil
	}
	v, ok := toFloat(raw)
	if !ok {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q must be numeric", rule.Field)),
		}}
	}
	pass := false
	switch op {
	case "gt":
		pass = v > rule.Value
	case "gte":
		pass = v >= rule.Value
	case "lt":
		pass = v < rule.Value
	case "lte":
		pass = v <= rule.Value
	}
	if !pass {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q (%.2f) must satisfy %s %.2f", rule.Field, v, op, rule.Value)),
		}}
	}
	return nil
}

func evalDateCompare(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	rawLHS, ok1 := data[rule.Field]
	rawRHS, ok2 := data[rule.CompareField]
	if !ok1 || !ok2 || isEmptyValue(rawLHS) || isEmptyValue(rawRHS) {
		return nil
	}
	lhsStr := strings.TrimSpace(fmt.Sprint(rawLHS))
	rhsStr := strings.TrimSpace(fmt.Sprint(rawRHS))
	lhs, err := time.Parse("2006-01-02", lhsStr)
	if err != nil {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fmt.Sprintf("Field %q (%q) is not a valid YYYY-MM-DD date", rule.Field, lhsStr),
		}}
	}
	rhs, err := time.Parse("2006-01-02", rhsStr)
	if err != nil {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.CompareField,
			Message: fmt.Sprintf("Field %q (%q) is not a valid YYYY-MM-DD date", rule.CompareField, rhsStr),
		}}
	}
	op := strings.ToLower(strings.TrimSpace(rule.Op))
	pass := false
	switch op {
	case "lt":
		pass = lhs.Before(rhs)
	case "lte":
		pass = !lhs.After(rhs)
	case "gt":
		pass = lhs.After(rhs)
	case "gte":
		pass = !lhs.Before(rhs)
	case "eq":
		pass = lhs.Equal(rhs)
	}
	if !pass {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Date %s (%s) must satisfy %s %s (%s)", rule.Field, lhsStr, op, rule.CompareField, rhsStr)),
		}}
	}
	return nil
}

func evalRegex(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	raw, ok := data[rule.Field]
	if !ok || isEmptyValue(raw) {
		return nil
	}
	re, err := compileCachedRegex(rule.Pattern)
	if err != nil {
		return nil
	}
	if !re.MatchString(fmt.Sprint(raw)) {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q did not match pattern %s", rule.Field, rule.Pattern)),
		}}
	}
	return nil
}

func compileCachedRegex(pattern string) (*regexp.Regexp, error) {
	if len(pattern) > maxRegexPatternLen {
		return nil, fmt.Errorf("regex pattern exceeds maximum length (%d bytes)", maxRegexPatternLen)
	}
	regexCacheMu.RLock()
	re, ok := regexCache[pattern]
	regexCacheMu.RUnlock()
	if ok {
		return re, nil
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	regexCacheMu.Lock()
	if len(regexCache) >= maxRegexCacheSize {
		regexCache = make(map[string]*regexp.Regexp, 64)
	}
	regexCache[pattern] = compiled
	regexCacheMu.Unlock()
	return compiled, nil
}

func evalDateRange(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	raw, ok := data[rule.Field]
	if !ok || isEmptyValue(raw) {
		return nil
	}
	s := strings.TrimSpace(fmt.Sprint(raw))
	parsed, err := time.Parse("2006-01-02", s)
	if err != nil {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fmt.Sprintf("Field %q (%q) is not a valid YYYY-MM-DD date", rule.Field, s),
		}}
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if rule.MaxPastDays != nil && *rule.MaxPastDays >= 0 {
		minDate := today.AddDate(0, 0, -*rule.MaxPastDays)
		if parsed.Before(minDate) {
			return []plugin.ValidationError{{
				Rule:    rule.Name,
				Field:   rule.Field,
				Message: fallbackMsg(rule.Message, fmt.Sprintf("Date %s is older than %d days", s, *rule.MaxPastDays)),
			}}
		}
	}
	if rule.MaxFutureDays != nil && *rule.MaxFutureDays >= 0 {
		maxDate := today.AddDate(0, 0, *rule.MaxFutureDays)
		if parsed.After(maxDate) {
			return []plugin.ValidationError{{
				Rule:    rule.Name,
				Field:   rule.Field,
				Message: fallbackMsg(rule.Message, fmt.Sprintf("Date %s is too far in the future", s)),
			}}
		}
	}
	return nil
}

func evalLookup(rule pipeline.ValidatorRule, data map[string]any, lookup LookupFunc) []plugin.ValidationError {
	if lookup == nil {
		return nil
	}
	raw, ok := data[rule.Field]
	if !ok || isEmptyValue(raw) {
		return nil
	}
	valStr := strings.TrimSpace(fmt.Sprint(raw))
	matchedDoc, found, err := lookup(rule.TargetPipeline, rule.MatchField, valStr)
	if err != nil {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fmt.Sprintf("Cross-doc lookup failed: %v", err),
		}}
	}
	if !found {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("No approved record in %q matching %s=%q", rule.TargetPipeline, rule.MatchField, valStr)),
		}}
	}
	if rule.CompareField != "" && rule.CompareTarget != "" {
		lhs, ok1 := toFloat(data[rule.CompareField])
		rhs, ok2 := toFloat(matchedDoc[rule.CompareTarget])
		if ok1 && ok2 && rhs != 0 {
			pctDiff := math.Abs(lhs-rhs) / math.Abs(rhs) * 100.0
			tol := rule.TolerancePct
			if tol <= 0 {
				tol = 0.01
			}
			if pctDiff > tol {
				return []plugin.ValidationError{{
					Rule:    rule.Name,
					Field:   rule.CompareField,
					Message: fmt.Sprintf("%s (%s=%.2f vs %s.%s=%.2f, variance %.2f%% > %.2f%%)",
						fallbackMsg(rule.Message, "Cross-document value mismatch"),
						rule.CompareField, lhs, rule.TargetPipeline, rule.CompareTarget, rhs, pctDiff, tol),
				}}
			}
		}
	}
	return nil
}

func fallbackMsg(msg, def string) string {
	if strings.TrimSpace(msg) != "" {
		return msg
	}
	return def
}

func isEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	}
	return false
}

func isValidBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return true
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		return s == "true" || s == "false"
	default:
		return false
	}
}

func toFloat(v any) (float64, bool) {
	return textnorm.CleanNumber(v)
}

func toSliceOfMaps(v any) ([]map[string]any, bool) {
	switch arr := v.(type) {
	case []map[string]any:
		return arr, true
	case []any:
		out := make([]map[string]any, 0, len(arr))
		for _, item := range arr {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out, true
	default:
		return nil, false
	}
}
