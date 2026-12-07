package templates

import (
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/tapis-dev/tapis/internal/pipeline"
)

//go:embed global/*.yaml apac/*.yaml eu/*.yaml logistics/*.yaml
var templateFS embed.FS

// Template describes an embedded declarative workflow template ready for 1-click install.
type Template struct {
	ID            string   `json:"id"`
	Category      string   `json:"category"`
	Pipeline      string   `json:"pipeline"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	FieldCount    int      `json:"field_count"`
	RuleCount     int      `json:"rule_count"`
	TriggerCount  int      `json:"trigger_count"`
	ArrayFields   []string `json:"array_fields,omitempty"`
	RawYAML       string   `json:"raw_yaml"`
}

var templateTitles = map[string]string{
	"global/ap-invoice":        "Global AP Invoice",
	"global/purchase-order":    "Global Purchase Order",
	"global/bank-statement":    "Corporate Bank Statement",
	"global/contract-summary":  "Commercial Contract Summary",
	"apac/my-sst-einvoice":     "Malaysia LHDN SST e-Invoice",
	"apac/my-myinvois-full":    "Malaysia LHDN MyInvois (Full + AutoCount CSV)",
	"apac/sg-gst-invoice":      "Singapore IRAS GST Invoice",
	"apac/my-sg-payment-slip":  "MY/SG DuitNow & PayNow Payment Slip",
	"apac/my-expense-receipt":  "MY/SG Expense Receipt (5-Sen Rounding)",
	"apac/my-sg-3way-invoice":  "MY/SG 3-Way Match AP Invoice (PO + DO)",
	"eu/eu-vat-invoice":        "EU VAT Cross-Border Invoice",
	"logistics/bill-of-lading": "Ocean Bill of Lading (B/L)",
}

var categories = []string{"global", "apac", "eu", "logistics"}

// List returns all embedded pipeline templates sorted by category and ID.
func List() ([]Template, error) {
	out := make([]Template, 0, 12)
	for _, cat := range categories {
		entries, err := templateFS.ReadDir(cat)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
				continue
			}
			relPath := path.Join(cat, entry.Name())
			raw, err := templateFS.ReadFile(relPath)
			if err != nil {
				return nil, fmt.Errorf("read embedded template %s: %w", relPath, err)
			}
			cfg, err := pipeline.Parse(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid embedded template %s: %w", relPath, err)
			}
			id := strings.TrimSuffix(relPath, ".yaml")
			title := templateTitles[id]
			if title == "" {
				title = cfg.Pipeline
			}
			arrays := make([]string, 0)
			for field, spec := range cfg.Schema {
				if spec.Type == "array" {
					arrays = append(arrays, field)
				}
			}
			sort.Strings(arrays)
			out = append(out, Template{
				ID:           id,
				Category:     cat,
				Pipeline:     cfg.Pipeline,
				Title:        title,
				Description:  cfg.Description,
				FieldCount:   len(cfg.Schema),
				RuleCount:    len(cfg.Validators),
				TriggerCount: len(cfg.Routing.RequireReviewIf),
				ArrayFields:  arrays,
				RawYAML:      string(raw),
			})
		}
	}
	return out, nil
}

// Get returns a single embedded template by ID (e.g. "apac/my-sst-einvoice" or "my-sst-einvoice").
func Get(id string) (Template, bool, error) {
	needle := strings.TrimSuffix(strings.TrimSpace(strings.ToLower(id)), ".yaml")
	all, err := List()
	if err != nil {
		return Template{}, false, err
	}
	for _, t := range all {
		if strings.ToLower(t.ID) == needle || strings.ToLower(t.Pipeline) == needle || strings.HasSuffix(strings.ToLower(t.ID), "/"+needle) {
			return t, true, nil
		}
	}
	return Template{}, false, nil
}
