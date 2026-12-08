package templates

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
)

//go:embed */*.yaml
var templateFS embed.FS

const maxRemoteTemplateBytes = 1 << 20 // 1 MiB safety cap for --from URLs

// Template describes a declarative workflow template discovered from embedded packs
// or external community template directories (TAPIS_TEMPLATE_DIRS).
type Template struct {
	ID           string   `json:"id"`
	Category     string   `json:"category"` // top-level folder (backwards-compatible)
	Region       string   `json:"region"`   // ISO country/region code: GLOBAL, MY, SG, JP, KR, EU, etc.
	Industry     string   `json:"industry"` // finance, logistics, healthcare, legal, retail, etc.
	Tags         []string `json:"tags,omitempty"`
	Languages    []string `json:"languages,omitempty"`
	Author       string   `json:"author,omitempty"`
	Source       string   `json:"source"` // "embedded" | "external"
	Pipeline     string   `json:"pipeline"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	FieldCount   int      `json:"field_count"`
	RuleCount    int      `json:"rule_count"`
	TriggerCount int      `json:"trigger_count"`
	ArrayFields  []string `json:"array_fields,omitempty"`
	RawYAML      string   `json:"raw_yaml"`
}

// List discovers all embedded templates (any <folder>/*.yaml automatically, zero hardcoded lists)
// plus any external community templates in directories listed via TAPIS_TEMPLATE_DIRS.
func List() ([]Template, error) {
	return ListWithExternalDirs(parseExternalDirs(os.Getenv("TAPIS_TEMPLATE_DIRS")))
}

// ListWithExternalDirs discovers embedded templates and optional extra filesystem directories.
func ListWithExternalDirs(extraDirs []string) ([]Template, error) {
	byID := make(map[string]Template)

	// 1. Auto-discover all embedded YAML templates via fs.WalkDir.
	err := fs.WalkDir(templateFS, ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "fixtures" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".yaml") {
			return nil
		}
		raw, err := templateFS.ReadFile(rel)
		if err != nil {
			return fmt.Errorf("read embedded template %s: %w", rel, err)
		}
		tmpl, err := buildTemplate(rel, raw, "embedded")
		if err != nil {
			return fmt.Errorf("invalid embedded template %s: %w", rel, err)
		}
		byID[tmpl.ID] = tmpl
		return nil
	})
	if err != nil {
		return nil, err
	}

	// 2. Auto-discover optional external community template directories.
	for _, root := range extraDirs {
		cleanRoot := filepath.Clean(strings.TrimSpace(root))
		if cleanRoot == "" {
			continue
		}
		info, err := os.Stat(cleanRoot)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(cleanRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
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
			fi, err := os.Lstat(fullPath)
			if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxRemoteTemplateBytes {
				return nil
			}
			raw, err := os.ReadFile(fullPath)
			if err != nil {
				return nil
			}
			rel, err := filepath.Rel(cleanRoot, fullPath)
			if err != nil {
				rel = d.Name()
			}
			rel = filepath.ToSlash(rel)
			tmpl, err := buildTemplate(rel, raw, "external")
			if err != nil {
				return nil
			}
			byID[tmpl.ID] = tmpl
			return nil
		})
	}

	out := make([]Template, 0, len(byID))
	for _, t := range byID {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Region != out[j].Region {
			if out[i].Region == "GLOBAL" {
				return true
			}
			if out[j].Region == "GLOBAL" {
				return false
			}
			return out[i].Region < out[j].Region
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// Get resolves a single template by ID (e.g. "jp/qualified-invoice") or pipeline name
// using prioritized matching: exact ID -> exact pipeline name -> unique suffix match.
func Get(id string) (Template, bool, error) {
	needle := stripYAMLExt(strings.TrimSpace(strings.ToLower(id)))
	all, err := List()
	if err != nil {
		return Template{}, false, err
	}
	for _, t := range all {
		if strings.ToLower(t.ID) == needle {
			return t, true, nil
		}
	}
	for _, t := range all {
		if strings.ToLower(t.Pipeline) == needle {
			return t, true, nil
		}
	}
	for _, t := range all {
		if strings.HasSuffix(strings.ToLower(t.ID), "/"+needle) {
			return t, true, nil
		}
	}
	return Template{}, false, nil
}

func stripYAMLExt(s string) string {
	lower := strings.ToLower(s)
	if strings.HasSuffix(lower, ".yaml") {
		return s[:len(s)-5]
	}
	if strings.HasSuffix(lower, ".yml") {
		return s[:len(s)-4]
	}
	return s
}

// LoadFromSource loads and validates a community template from either a local YAML file
// or a public HTTPS URL (SSRF-protected via netguard.PublicHTTPSClient blocking private/local IPs).
func LoadFromSource(ctx context.Context, sourceRef string) (Template, error) {
	ref := strings.TrimSpace(sourceRef)
	if ref == "" {
		return Template{}, errors.New("template source is required")
	}
	var raw []byte
	var relName string
	if strings.HasPrefix(strings.ToLower(ref), "https://") {
		client := netguard.PublicHTTPSClient(15 * time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref, nil)
		if err != nil {
			return Template{}, fmt.Errorf("invalid template URL: %w", err)
		}
		resp, err := client.Do(req)
		if err != nil {
			return Template{}, fmt.Errorf("fetch template URL: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return Template{}, fmt.Errorf("fetch template URL returned HTTP %d", resp.StatusCode)
		}
		raw, err = io.ReadAll(io.LimitReader(resp.Body, maxRemoteTemplateBytes+1))
		if err != nil {
			return Template{}, fmt.Errorf("read template URL: %w", err)
		}
		if len(raw) > maxRemoteTemplateBytes {
			return Template{}, fmt.Errorf("remote template exceeds %d byte limit", maxRemoteTemplateBytes)
		}
		relName = path.Base(req.URL.Path)
	} else if strings.HasPrefix(strings.ToLower(ref), "http://") {
		return Template{}, errors.New("only https:// URLs are allowed for remote templates")
	} else {
		fi, err := os.Lstat(ref)
		if err != nil {
			return Template{}, fmt.Errorf("stat template file: %w", err)
		}
		if !fi.Mode().IsRegular() {
			return Template{}, errors.New("template source must be a regular file (symlinks not allowed)")
		}
		if fi.Size() > maxRemoteTemplateBytes {
			return Template{}, fmt.Errorf("template file exceeds %d byte limit", maxRemoteTemplateBytes)
		}
		raw, err = os.ReadFile(ref)
		if err != nil {
			return Template{}, fmt.Errorf("read template file: %w", err)
		}
		relName = filepath.Base(ref)
	}
	return buildTemplate("external/"+relName, raw, "external")
}

func buildTemplate(relPath string, raw []byte, source string) (Template, error) {
	cfg, err := pipeline.Parse(raw)
	if err != nil {
		return Template{}, err
	}
	cleanRel := strings.TrimPrefix(path.Clean(filepath.ToSlash(relPath)), "./")
	id := stripYAMLExt(cleanRel)
	category := "custom"
	if idx := strings.IndexByte(id, '/'); idx > 0 {
		category = strings.ToLower(id[:idx])
	}

	title := strings.TrimSpace(cfg.Meta.Title)
	if title == "" {
		title = humanizeSlug(cfg.Pipeline)
	}
	region := strings.ToUpper(strings.TrimSpace(cfg.Meta.Region))
	if region == "" {
		region = inferRegion(category)
	}
	industry := strings.ToLower(strings.TrimSpace(cfg.Meta.Industry))
	if industry == "" {
		industry = inferIndustry(category)
	}

	arrays := make([]string, 0)
	for field, spec := range cfg.Schema {
		if spec.Type == "array" {
			arrays = append(arrays, field)
		}
	}
	sort.Strings(arrays)

	return Template{
		ID:           id,
		Category:     category,
		Region:       region,
		Industry:     industry,
		Tags:         cfg.Meta.Tags,
		Languages:    cfg.Meta.Languages,
		Author:       cfg.Meta.Author,
		Source:       source,
		Pipeline:     cfg.Pipeline,
		Title:        title,
		Description:  cfg.Description,
		FieldCount:   len(cfg.Schema),
		RuleCount:    len(cfg.Validators),
		TriggerCount: len(cfg.Routing.RequireReviewIf),
		ArrayFields:  arrays,
		RawYAML:      string(raw),
	}, nil
}

func parseExternalDirs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return filepath.SplitList(raw)
}

func inferRegion(category string) string {
	switch strings.ToLower(category) {
	case "global", "logistics", "healthcare", "legal", "manufacturing", "retail":
		return "GLOBAL"
	default:
		return strings.ToUpper(category)
	}
}

func inferIndustry(category string) string {
	switch strings.ToLower(category) {
	case "logistics", "healthcare", "legal", "manufacturing", "retail":
		return strings.ToLower(category)
	default:
		return "finance"
	}
}

func humanizeSlug(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' })
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
		}
	}
	return strings.Join(parts, " ")
}
