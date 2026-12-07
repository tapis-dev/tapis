package templates

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/validator"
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

func TestTemplateVerificationFixtures(t *testing.T) {
	allTemplates, err := List()
	if err != nil {
		t.Fatalf("List(): %v", err)
	}
	matches, err := filepath.Glob(filepath.Join("fixtures", "*.json"))
	if err != nil {
		t.Fatalf("glob fixtures: %v", err)
	}
	if len(matches) < len(allTemplates) {
		t.Fatalf("expected every embedded template (%d) to have a fixture suite, found %d", len(allTemplates), len(matches))
	}

	covered := make(map[string]bool, len(matches))
	for _, path := range matches {
		suite, err := validator.LoadFixtureSuite(path)
		if err != nil {
			t.Fatalf("load fixture %s: %v", path, err)
		}
		tmpl, ok, err := Get(suite.TemplateID)
		if err != nil || !ok {
			t.Fatalf("fixture %s references unknown template %q", path, suite.TemplateID)
		}
		covered[tmpl.ID] = true
		cfg, err := pipeline.Parse([]byte(tmpl.RawYAML))
		if err != nil {
			t.Fatalf("parse template %s: %v", tmpl.ID, err)
		}
		results := validator.RunFixtureSuite(context.Background(), cfg, suite)
		for _, res := range results {
			if !res.Passed {
				t.Errorf("[%s] %s FAILED: %s", tmpl.ID, res.Name, res.Detail)
			}
		}
	}
	for _, tmpl := range allTemplates {
		if !covered[tmpl.ID] {
			t.Errorf("embedded template %q is missing a verification fixture under templates/fixtures/", tmpl.ID)
		}
	}
}
