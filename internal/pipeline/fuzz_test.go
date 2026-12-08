package pipeline

import "testing"

func FuzzPipelineParse(f *testing.F) {
	seeds := []string{
		`pipeline: valid_pipe
version: 1
schema:
  total: { type: number, required: true, normalize: [number_clean, round2] }
validators:
  - name: positive
    type: gt
    field: total
    value: 0
`,
		`pipeline: bad_unknown
version: 1
unknown_key: true
schema:
  a: { type: string }
`,
		"---\npipeline: a\nschema:\n  x: { type: string }\n---\npipeline: b\n",
		"pipeline: [1, 2, 3]",
		"\x00\xff\xfe",
		"a: &a [*a, *a]",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 16384 {
			return
		}
		cfg, err := Parse(raw)
		if err == nil && cfg != nil {
			_ = cfg.Redacted()
			_ = cfg.PrimaryKeyField()
			_ = cfg.RenderIdempotencyKey(map[string]any{"total": 100}, "doc_1")
		}
	})
}
