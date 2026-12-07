package validator

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
)

// Evaluate runs schema required/type checks and all deterministic validator rules.
func Evaluate(cfg *pipeline.Config, data map[string]any) []plugin.ValidationError {
	errs := make([]plugin.ValidationError, 0)

	// 1. Schema required checks.
	for field, spec := range cfg.Schema {
		val, exists := data[field]
		if spec.Required && (!exists || isEmptyValue(val)) {
			errs = append(errs, plugin.ValidationError{
				Rule:    "schema_required",
				Field:   field,
				Message: fmt.Sprintf("Required field %q is missing", field),
			})
		}
	}

	// 2. Deterministic business rules.
	for _, rule := range cfg.Validators {
		switch rule.Type {
		case "sum_match":
			errs = append(errs, evalSumMatch(rule, data)...)
		case "add_match":
			errs = append(errs, evalAddMatch(rule, data)...)
		case "gt":
			errs = append(errs, evalCompare(rule, data, false)...)
		case "gte":
			errs = append(errs, evalCompare(rule, data, true)...)
		case "regex":
			errs = append(errs, evalRegex(rule, data)...)
		case "date_range":
			errs = append(errs, evalDateRange(rule, data)...)
		}
	}

	return errs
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
	sum := 0.0
	for _, item := range items {
		v, ok := toFloat(item[rule.ItemField])
		if ok {
			sum += v
		}
	}
	target, ok := toFloat(data[rule.TargetField])
	if !ok {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.TargetField,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q must be a valid number", rule.TargetField)),
		}}
	}
	tol := rule.Tolerance
	if tol <= 0 {
		tol = 0.01
	}
	diff := math.Abs(sum - target)
	if diff > tol {
		msg := fmt.Sprintf("%s (computed %.2f vs %s %.2f, diff %.2f)",
			fallbackMsg(rule.Message, "Line item sum mismatch"), sum, rule.TargetField, target, diff)
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.TargetField,
			Message: msg,
		}}
	}
	return nil
}

func evalAddMatch(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	sum := 0.0
	for _, f := range rule.LeftFields {
		v, ok := toFloat(data[f])
		if ok {
			sum += v
		}
	}
	target, ok := toFloat(data[rule.TargetField])
	if !ok {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.TargetField,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q must be a valid number", rule.TargetField)),
		}}
	}
	tol := rule.Tolerance
	if tol <= 0 {
		tol = 0.01
	}
	diff := math.Abs(sum - target)
	if diff > tol {
		msg := fmt.Sprintf("%s (%s = %.2f vs %s = %.2f, diff %.2f)",
			fallbackMsg(rule.Message, "Addition check failed"),
			strings.Join(rule.LeftFields, " + "), sum, rule.TargetField, target, diff)
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.TargetField,
			Message: msg,
		}}
	}
	return nil
}

func evalCompare(rule pipeline.ValidatorRule, data map[string]any, allowEqual bool) []plugin.ValidationError {
	v, ok := toFloat(data[rule.Field])
	if !ok {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q must be numeric", rule.Field)),
		}}
	}
	pass := v > rule.Value
	if allowEqual {
		pass = v >= rule.Value
	}
	if !pass {
		return []plugin.ValidationError{{
			Rule:    rule.Name,
			Field:   rule.Field,
			Message: fallbackMsg(rule.Message, fmt.Sprintf("Field %q (%.2f) failed threshold %.2f", rule.Field, v, rule.Value)),
		}}
	}
	return nil
}

func evalRegex(rule pipeline.ValidatorRule, data map[string]any) []plugin.ValidationError {
	raw, ok := data[rule.Field]
	if !ok || raw == nil {
		return nil
	}
	re, err := regexp.Compile(rule.Pattern)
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
	if rule.MaxPastDays > 0 {
		minDate := now.AddDate(0, 0, -rule.MaxPastDays)
		if parsed.Before(minDate) {
			return []plugin.ValidationError{{
				Rule:    rule.Name,
				Field:   rule.Field,
				Message: fallbackMsg(rule.Message, fmt.Sprintf("Date %s is older than %d days", s, rule.MaxPastDays)),
			}}
		}
	}
	if rule.MaxFutureDays >= 0 {
		maxDate := now.AddDate(0, 0, rule.MaxFutureDays+1)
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

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		cleaned := strings.ReplaceAll(strings.TrimSpace(t), ",", "")
		f, err := strconv.ParseFloat(cleaned, 64)
		return f, err == nil
	default:
		return 0, false
	}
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
