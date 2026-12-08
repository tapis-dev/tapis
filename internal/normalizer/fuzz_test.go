package normalizer

import (
	"math"
	"testing"

	"github.com/tapis-dev/tapis/internal/textnorm"
)

func FuzzNormalizerLocaleAndDates(f *testing.F) {
	seeds := []string{
		"",
		"RM 1,240.50",
		"AR$ 1.240,50",
		"1.250,- €",
		"CHF 1'234'567.89",
		"CHF 1'250.-",
		"₹ 12,34,567.89",
		"١٬٢٥٠٫٥٠ ر.س",
		"(1.240,50)",
		"1.240,50-",
		"令和8年12月8日",
		"R元.5.1",
		"民國115年12月8日",
		"8 ธ.ค. 69",
		"8 ธันวาคม พ.ศ. 2569",
		"2026年12月8日(火)",
		"26년 12월 8일 (화)",
		"2026.12.08.",
		"08 ديسمبر 2026",
		"07/08/2026",
		"20261208",
		"\u200F\uFEFFU$S 99.95\x00",
		"ｶﾀｶﾅ ﬁ ０１２３",
		"NaN",
		"Inf",
		"-Inf",
		"9999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		// Guard against pathological multi-megabyte fuzz inputs slowing down corpus exploration
		if len(input) > 8192 {
			return
		}
		_ = textnorm.FoldUnicodeText(input)
		_ = textnorm.FoldNFKC(input)
		_ = textnorm.DigitsOnly(input)
		_ = NormalizeCurrency(input)
		_ = NormalizeDMYToISO(input)
		_ = NormalizeMDYToISO(input)

		if v, ok := CleanNumber(input); ok {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("CleanNumber(%q) returned non-finite float: %v", input, v)
			}
		}
		if v, ok := CleanNumberEU(input); ok {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("CleanNumberEU(%q) returned non-finite float: %v", input, v)
			}
		}
	})
}
