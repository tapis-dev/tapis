package templates

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/validator"
)

func TestAllEmbeddedTemplatesParseAndValidate(t *testing.T) {
	all, err := List()
	if err != nil {
		t.Fatalf("List() failed: %v", err)
	}
	if len(all) < 28 {
		t.Fatalf("expected at least 28 auto-discovered embedded templates, got %d", len(all))
	}
	seen := make(map[string]bool)
	for _, tmpl := range all {
		if seen[tmpl.Pipeline] {
			t.Fatalf("duplicate pipeline name %q across templates", tmpl.Pipeline)
		}
		seen[tmpl.Pipeline] = true
		if strings.TrimSpace(tmpl.Title) == "" || strings.TrimSpace(tmpl.Region) == "" || strings.TrimSpace(tmpl.Industry) == "" {
			t.Fatalf("template %s missing self-describing metadata: title=%q region=%q industry=%q",
				tmpl.ID, tmpl.Title, tmpl.Region, tmpl.Industry)
		}
		if _, err := pipeline.Parse([]byte(tmpl.RawYAML)); err != nil {
			t.Fatalf("template %s failed pipeline.Parse: %v", tmpl.ID, err)
		}
	}

	for _, id := range []string{
		"apac/my-sst-einvoice",
		"jp/qualified-invoice",
		"kr/tax-invoice",
		"ar/afip-factura",
		"br/nfe-invoice",
		"us/sales-invoice",
		"sa/zatca-einvoice",
		"manufacturing/coa-quality-report",
		"insurance/claim-intake",
		"construction/progress-claim",
		"logistics/customs-packing-list",
		"realestate/commercial-lease",
		"healthcare/lab-medical-report",
		"hr/payroll-payslip",
		"education/transcript-admission",
		"commodities/weighbridge-ticket",
		"cn/vat-fapiao",
	} {
		if _, ok, err := Get(id); err != nil || !ok {
			t.Fatalf("expected to resolve %s, got ok=%v err=%v", id, ok, err)
		}
	}

	// Disk-vs-embed completeness guard: fail loudly if any contributor adds a .yml file
	// or nests a template deeper than templates/<region-or-industry>/<slug>.yaml.
	embeddedIDs := make(map[string]bool, len(all))
	for _, tmpl := range all {
		embeddedIDs[tmpl.ID] = true
	}
	err = filepath.WalkDir(".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "fixtures" || strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}
		rel := filepath.ToSlash(p)
		if ext == ".yml" {
			t.Errorf("template %s uses .yml extension; rename to .yaml so //go:embed */*.yaml embeds it", rel)
			return nil
		}
		id := strings.TrimSuffix(rel, ".yaml")
		if !embeddedIDs[id] {
			t.Errorf("template %s on disk was not embedded; place templates at templates/<region-or-industry>/<slug>.yaml", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk templates dir: %v", err)
	}
}

func TestTemplateVerificationFixtures(t *testing.T) {
	allTemplates, err := List()
	if err != nil {
		t.Fatalf("List(): %v", err)
	}
	var fixtureFiles []string
	err = filepath.WalkDir("fixtures", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
			fixtureFiles = append(fixtureFiles, p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk fixtures: %v", err)
	}
	if len(fixtureFiles) < len(allTemplates) {
		t.Fatalf("expected every embedded template (%d) to have a fixture suite, found %d", len(allTemplates), len(fixtureFiles))
	}

	covered := make(map[string]bool, len(fixtureFiles))
	for _, fpath := range fixtureFiles {
		suite, err := validator.LoadFixtureSuite(fpath)
		if err != nil {
			t.Fatalf("load fixture %s: %v", fpath, err)
		}
		tmpl, ok, err := Get(suite.TemplateID)
		if err != nil || !ok {
			t.Fatalf("fixture %s references unknown template %q", fpath, suite.TemplateID)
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

func TestExternalTemplateDirAndLoadFromSource(t *testing.T) {
	extDir := t.TempDir()
	healthDir := filepath.Join(extDir, "healthcare")
	if err := os.MkdirAll(healthDir, 0o755); err != nil {
		t.Fatal(err)
	}
	yamlPath := filepath.Join(healthDir, "clinic-claim.yaml")
	raw := `
pipeline: clinic_claim
version: 1
description: "Community healthcare claim template"
meta:
  title: "Clinic Insurance Claim"
  region: "US"
  industry: "healthcare"
  tags: ["claim", "medical"]
  languages: ["en"]
extractor:
  provider: demo
  model: tapis-demo-v1
  memory_key_field: clinic_name
schema:
  clinic_name: { type: string, required: true }
  claim_id:    { type: string, required: true }
  total:       { type: number, required: true }
sink:
  type: jsonl
  path: ./data/clinic_claim.jsonl
`
	if err := os.WriteFile(yamlPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	all, err := ListWithExternalDirs([]string{extDir})
	if err != nil {
		t.Fatalf("ListWithExternalDirs failed: %v", err)
	}
	found := false
	for _, item := range all {
		if item.ID == "healthcare/clinic-claim" && item.Region == "US" && item.Industry == "healthcare" && item.Source == "external" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected external template healthcare/clinic-claim to be auto-discovered")
	}

	loaded, err := LoadFromSource(context.Background(), yamlPath)
	if err != nil || loaded.Pipeline != "clinic_claim" || loaded.Region != "US" {
		t.Fatalf("LoadFromSource local file failed: tmpl=%+v err=%v", loaded, err)
	}
	if _, err := LoadFromSource(context.Background(), "http://insecure.example.com/p.yaml"); err == nil {
		t.Fatalf("expected plain http:// remote template to be rejected")
	}
}
