package engine

import (
	"context"
	"strings"
	"unicode"

	"github.com/tapis-dev/tapis/internal/plugin"
)

var entityStopTokens = map[string]bool{
	"sdn": true, "bhd": true, "berhad": true, "pte": true, "ltd": true, "limited": true,
	"llc": true, "llp": true, "inc": true, "incorporated": true, "corp": true, "corporation": true,
	"co": true, "company": true, "gmbh": true, "ag": true, "sa": true, "sarl": true, "sas": true,
	"bv": true, "nv": true, "srl": true, "spa": true, "plc": true, "pty": true, "kk": true,
	"gk": true, "holdings": true, "holding": true, "group": true, "m": true, "s": true,
	"my": true, "sg": true, "us": true, "uk": true, "the": true, "and": true, "of": true,
}

// EntityFingerprintTokens normalizes a vendor/entity name or key into canonical, deduplicated
// brand tokens by stripping punctuation and common global corporate suffixes (Sdn Bhd, Pte Ltd,
// LLC, Inc, GmbH, etc.) so minor letterhead variations share learned vendor memory rules.
func EntityFingerprintTokens(raw string) []string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return nil
	}
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		tok := cur.String()
		cur.Reset()
		if !entityStopTokens[tok] {
			tokens = append(tokens, tok)
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()

	// Deduplicate while preserving order.
	seen := make(map[string]bool, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}

// EntitySimilarity computes a deterministic [0, 1] token Jaccard similarity between two
// entity/vendor keys after stripping corporate suffixes.
func EntitySimilarity(a, b string) float64 {
	ta := EntityFingerprintTokens(a)
	tb := EntityFingerprintTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	setA := make(map[string]bool, len(ta))
	for _, tok := range ta {
		setA[tok] = true
	}
	inter := 0
	union := len(setA)
	for _, tok := range tb {
		if setA[tok] {
			inter++
		} else {
			union++
		}
	}
	if union == 0 {
		return 0
	}
	jaccard := float64(inter) / float64(union)
	// When both sides share >= 2 distinctive tokens and the shorter set is fully contained
	// in the longer set (e.g. "acme industrial" vs "acme industrial supply"), boost slightly.
	minLen := len(ta)
	if len(tb) < minLen {
		minLen = len(tb)
	}
	if minLen >= 2 && inter == minLen && jaccard >= 0.65 {
		if jaccard < 0.80 {
			return 0.80
		}
	}
	return jaccard
}

// lookupVendorHintsFuzzy resolves exact vendor hints first, then falls back to high-confidence
// (>= 0.70) normalized entity-fingerprint matching against existing vendor keys in the same pipeline.
func (e *Engine) lookupVendorHintsFuzzy(ctx context.Context, pipelineName, vendorKey string, limit int) ([]plugin.CorrectionHint, string) {
	vk := strings.TrimSpace(vendorKey)
	if vk == "" {
		return nil, ""
	}
	if exact, err := e.store.ListVendorHints(ctx, pipelineName, vk, limit); err == nil && len(exact) > 0 {
		return exact, vk
	}
	candidates, err := e.store.ListDistinctVendorKeys(ctx, pipelineName, 200)
	if err != nil || len(candidates) == 0 {
		return nil, ""
	}
	bestKey := ""
	bestScore := 0.0
	for _, cand := range candidates {
		if cand == vk {
			continue
		}
		score := EntitySimilarity(vk, cand)
		if score > bestScore {
			bestScore = score
			bestKey = cand
		}
	}
	if bestScore < 0.70 || bestKey == "" {
		return nil, ""
	}
	if hints, err := e.store.ListVendorHints(ctx, pipelineName, bestKey, limit); err == nil && len(hints) > 0 {
		return hints, bestKey
	}
	return nil, ""
}
