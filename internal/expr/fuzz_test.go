package expr

import "testing"

func FuzzCELEval(f *testing.F) {
	seeds := []struct {
		src string
		val string
	}{
		{`get_num(doc, "total") >= 0.0`, "125.50"},
		{`iban_valid(get_str(doc, "iban"))`, "DE89370400440532013000"},
		{`luhn_valid(get_str(doc, "card"))`, "79927398713"},
		{`luhn_mod_n(get_str(doc, "id"), "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ")`, "ABC123"},
		{`weighted_sum(digits_only(get_str(doc, "cuit")), [5,4,3,2,7,6,5,4,3,2]) % 11 == 0`, "30-71234567-1"},
		{`distinct_chars(get_str(doc, "s")) > 1`, "00000000000"},
		{`char_at(get_str(doc, "s"), 0) == "A"`, "ABC"},
		{`has_field(doc, "x") && !has_field(doc, "y")`, ""},
		{`1 / 0 == 0`, ""},
		{`invalid syntax (((`, ""},
	}
	for _, s := range seeds {
		f.Add(s.src, s.val)
	}

	f.Fuzz(func(t *testing.T, src, val string) {
		if len(src) > 4096 || len(val) > 4096 {
			return
		}
		data := map[string]any{
			"total": val,
			"iban":  val,
			"card":  val,
			"id":    val,
			"cuit":  val,
			"s":     val,
			"x":     val,
		}
		_, _ = EvalBool(src, data)
		_ = ValidateIBAN(val)
		_ = ValidateLuhn(val)
		_ = ValidateLuhnModN(val, "0123456789ABCDEF")
	})
}
