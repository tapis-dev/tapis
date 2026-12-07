package templates

import (
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
)

func TestAllEmbeddedTemplatesParseAndValidate(t *testing.T) {
	all, err := List()
	if err != nil {
		t.Fatalf("List() failed: %v", err)
	}
	if len(all) < 8 {
		t.Fatalf("expected at least 8 embedded templates, got %d", len(all))
	}
	seen := make(map[string]bool)
	for _, tmpl := range all {
		if seen[tmpl.Pipeline] {
			t.Fatalf("duplicate pipeline name %q across templates", tmpl.Pipeline)
		}
		seen[tmpl.Pipeline] = true
		if _, err := pipeline.Parse([]byte(tmpl.RawYAML)); err != nil {
			t.Fatalf("template %s failed pipeline.Parse: %v", tmpl.ID, err)
		}
	}

	got, ok, err := Get("apac/my-sst-einvoice")
	if err != nil || !ok || got.Pipeline != "my_sst_einvoice" {
		t.Fatalf("expected to resolve apac/my-sst-einvoice, got ok=%v err=%v pipeline=%q", ok, err, got.Pipeline)
	}
}
