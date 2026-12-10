package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tapis-dev/tapis/internal/alerts"
	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/normalizer"
	"github.com/tapis-dev/tapis/internal/pathguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/sink"
	"github.com/tapis-dev/tapis/internal/source"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/textnorm"
	"github.com/tapis-dev/tapis/internal/validator"
)

// Options configures the Tapis orchestrator runtime.
type Options struct {
	DataDir                 string
	Blobs                   store.BlobStore // optional; defaults to store.NewLocalBlobStore(DataDir)
	APIBase                 string
	APIKey                  string
	APIModel                string
	FallbackModel           string
	ReasoningEffort         string
	FallbackReasoningEffort string
	GeminiKey               string
	AnthropicKey            string
	AlertWebhookURL         string
	PublicBaseURL           string
}

// DocumentDetail bundles a document with its latest extraction and pipeline schema.
type DocumentDetail struct {
	Document   *store.DocumentRecord   `json:"document"`
	Extraction *store.ExtractionRecord `json:"extraction,omitempty"`
	Pipeline      *pipeline.Config        `json:"pipeline,omitempty"`
	Deduplicated  bool                    `json:"deduplicated,omitempty"`
	LearnedFields []string                `json:"learned_fields,omitempty"`
}

// ErrAlreadyDelivered is returned when a reviewer attempts to approve a document
// that has already been synced to its destination.
var ErrAlreadyDelivered = errors.New("document is already synced; use Re-scan to process it again")

// ApproveOptions controls human approval behavior, including exception overrides
// and whether edits should be saved into vendor learning rules.
type ApproveOptions struct {
	Data       map[string]any
	Note       string
	Reviewer   string
	ActorType  string
	Force      bool
	SaveMemory bool
}

// ForceLocalOnly returns true when TAPIS_FORCE_LOCAL_ONLY=true is set on the host,
// globally locking every pipeline, draft, alert, and sink into zero-egress air-gapped mode.
func ForceLocalOnly() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("TAPIS_FORCE_LOCAL_ONLY")), "true")
}

// Engine coordinates ingestion, extraction, deterministic validation, HITL review,
// vendor correction memory, and idempotent delivery.
type Engine struct {
	store     store.Repository
	blobs     store.BlobStore
	opts      Options
	mu        sync.RWMutex
	pipelines map[string]*pipeline.Config
	onEvent   func(eventType, pipelineName, docID string)
	ingestSem chan struct{}
	asyncSem  chan struct{}
	bgWG      sync.WaitGroup
	docLocks  sync.Map // map[string]*sync.Mutex serializing per-document deliver/reextract/retry
}

func (e *Engine) lockDoc(docID string) func() {
	v, _ := e.docLocks.LoadOrStore(docID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return func() { mu.Unlock() }
}

// SetEventHook registers an optional live event callback invoked on state mutations.
func (e *Engine) SetEventHook(fn func(eventType, pipelineName, docID string)) {
	e.mu.Lock()
	e.onEvent = fn
	e.mu.Unlock()
}

func (e *Engine) emitEvent(eventType, pipelineName, docID string) {
	e.mu.RLock()
	fn := e.onEvent
	e.mu.RUnlock()
	if fn != nil {
		fn(eventType, pipelineName, docID)
	}
}

func New(st store.Repository, opts Options) *Engine {
	if strings.TrimSpace(opts.DataDir) == "" {
		opts.DataDir = "./data"
	}
	blobs := opts.Blobs
	if blobs == nil {
		blobs = store.NewLocalBlobStore(opts.DataDir)
	}
	maxConc := 8
	if rawMax := strings.TrimSpace(os.Getenv("TAPIS_MAX_CONCURRENT_INGEST")); rawMax != "" {
		if n, err := strconv.Atoi(rawMax); err == nil && n > 0 && n <= 128 {
			maxConc = n
		}
	}
	asyncCap := maxConc * 4
	if asyncCap < 32 {
		asyncCap = 32
	}
	return &Engine{
		store:     st,
		blobs:     blobs,
		opts:      opts,
		pipelines: make(map[string]*pipeline.Config),
		ingestSem: make(chan struct{}, maxConc),
		asyncSem:  make(chan struct{}, asyncCap),
	}
}

// Shutdown waits for in-flight async ingestion and outbox goroutines to finish before
// database/sink pools are closed during graceful server termination.
func (e *Engine) Shutdown(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		e.bgWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// ReadBlob loads raw document bytes via the configured BlobStore.
func (e *Engine) ReadBlob(ctx context.Context, locator string) ([]byte, error) {
	return e.blobs.Read(ctx, locator)
}

func (e *Engine) RegisterPipeline(ctx context.Context, cfg *pipeline.Config) error {
	if ForceLocalOnly() {
		cfg.Compliance.LocalOnly = true
	}
	if err := e.store.UpsertPipeline(ctx, store.PipelineRecord{
		Name:        cfg.Pipeline,
		Version:     cfg.Version,
		Description: cfg.Description,
		ConfigYAML:  cfg.RawYAML,
		Enabled:     true,
	}); err != nil {
		return err
	}
	e.mu.Lock()
	e.pipelines[cfg.Pipeline] = cfg
	e.mu.Unlock()
	e.emitEvent("pipeline_updated", cfg.Pipeline, "")
	return nil
}

func (e *Engine) DeletePipeline(ctx context.Context, name string) error {
	if err := e.store.DeletePipeline(ctx, name); err != nil {
		return err
	}
	e.mu.Lock()
	delete(e.pipelines, name)
	e.mu.Unlock()
	e.emitEvent("pipeline_deleted", name, "")
	return nil
}

func (e *Engine) LoadPersistedPipelines(ctx context.Context) error {
	recs, err := e.store.ListPipelines(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range recs {
		if _, already := e.pipelines[r.Name]; already {
			continue
		}
		if cfg, err := pipeline.Parse([]byte(r.ConfigYAML)); err == nil {
			if ForceLocalOnly() {
				cfg.Compliance.LocalOnly = true
			}
			e.pipelines[cfg.Pipeline] = cfg
		}
	}
	return nil
}

func (e *Engine) GetPipeline(name string) (*pipeline.Config, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	cfg, ok := e.pipelines[name]
	return cfg, ok
}

func (e *Engine) ListPipelines() []*pipeline.Config {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]*pipeline.Config, 0, len(e.pipelines))
	for _, p := range e.pipelines {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pipeline < out[j].Pipeline })
	return out
}

// ExtractorSelectOptions gives callers fine-grained control over provider, model,
// and reasoning effort without ever silently hijacking an explicitly chosen user model.
type ExtractorSelectOptions struct {
	Provider        string
	Model           string
	ReasoningEffort string
	IsFallback      bool
	// ModelFromTemplate marks a model string inherited from a pipeline YAML with provider=auto
	// so cross-provider safety mapping applies only to inherited template defaults and never
	// overrides a model explicitly selected by the user.
	ModelFromTemplate bool
}

// SelectExtractor resolves the active ExtractorPlugin honoring persisted runtime BYOK settings,
// provider presets (OpenAI, OpenRouter, Mistral, DashScope/Qwen, DeepSeek, xAI, Groq, Ollama, LM Studio, vLLM),
// and environment credentials.
func (e *Engine) SelectExtractor(ctx context.Context, cfg *pipeline.Config, overrideProvider, overrideModel string) (plugin.ExtractorPlugin, string) {
	return e.SelectExtractorWithOptions(ctx, cfg, ExtractorSelectOptions{
		Provider: overrideProvider,
		Model:    overrideModel,
	})
}

func (e *Engine) SelectExtractorWithOptions(ctx context.Context, cfg *pipeline.Config, sel ExtractorSelectOptions) (plugin.ExtractorPlugin, string) {
	rt, _ := e.store.GetSettings(ctx)

	var cfgProv, cfgModel, cfgBase, cfgKeyEnv, cfgEffort, cfgFallbackEffort string
	if cfg != nil {
		cfgProv = strings.TrimSpace(cfg.Extractor.Provider)
		cfgModel = strings.TrimSpace(cfg.Extractor.Model)
		cfgBase = strings.TrimSpace(cfg.Extractor.BaseURL)
		cfgKeyEnv = strings.TrimSpace(cfg.Extractor.APIKeyEnv)
		cfgEffort = strings.TrimSpace(cfg.Extractor.ReasoningEffort)
		cfgFallbackEffort = strings.TrimSpace(cfg.Extractor.FallbackReasoningEffort)
	}

	provider := extractor.CanonicalProviderID(firstNonEmpty(sel.Provider, cfgProv))
	if (provider == "" || provider == "auto") && strings.TrimSpace(rt.DefaultProvider) != "" {
		provider = extractor.CanonicalProviderID(rt.DefaultProvider)
	}

	// Determine whether the chosen model was explicitly specified by the user (settings, env,
	// request override, or a pipeline YAML that explicitly pinned its provider+model).
	// Explicitly chosen models are passed verbatim to the provider API and never hijacked.
	pipelinePinnedProvider := cfgProv != "" && !strings.EqualFold(cfgProv, "auto")
	explicitModel := ""
	inheritedTemplateModel := ""
	if strings.TrimSpace(sel.Model) != "" {
		if sel.ModelFromTemplate {
			inheritedTemplateModel = strings.TrimSpace(sel.Model)
		} else {
			explicitModel = strings.TrimSpace(sel.Model)
		}
	} else if pipelinePinnedProvider && cfgModel != "" {
		explicitModel = cfgModel
	} else if u := firstNonEmpty(rt.APIModel, e.opts.APIModel); u != "" {
		explicitModel = u
	} else if cfgModel != "" {
		inheritedTemplateModel = cfgModel
	}

	resolveModelFor := func(providerID, defaultModel, fallbackDefault string) string {
		if explicitModel != "" {
			return explicitModel
		}
		if inheritedTemplateModel != "" && !isForeignModelForProvider(providerID, inheritedTemplateModel) {
			return inheritedTemplateModel
		}
		if sel.IsFallback && fallbackDefault != "" {
			return fallbackDefault
		}
		return defaultModel
	}

	effort := strings.TrimSpace(sel.ReasoningEffort)
	if effort == "" {
		if sel.IsFallback {
			effort = firstNonEmpty(cfgFallbackEffort, rt.FallbackReasoningEffort, e.opts.FallbackReasoningEffort, cfgEffort, rt.ReasoningEffort, e.opts.ReasoningEffort)
		} else {
			effort = firstNonEmpty(cfgEffort, rt.ReasoningEffort, e.opts.ReasoningEffort)
		}
	}
	if norm, err := extractor.NormalizeReasoningEffort(effort); err == nil {
		effort = norm
	} else {
		effort = ""
	}

	pipelineKey := ""
	if cfgKeyEnv != "" {
		if resolved, err := pathguard.ResolveSecretEnv(cfgKeyEnv); err == nil {
			pipelineKey = strings.TrimSpace(resolved)
		}
	}
	defaultProv := extractor.CanonicalProviderID(rt.DefaultProvider)
	hostAPIBase := firstNonEmpty(rt.APIBase, e.opts.APIBase)
	canInheritGlobalBase := provider == "" || provider == "auto" || provider == "openai_compat" ||
		(defaultProv != "" && provider == defaultProv)
	globalBase := ""
	if canInheritGlobalBase {
		globalBase = hostAPIBase
	}
	apiBase := firstNonEmpty(cfgBase, globalBase)
	apiKey := firstNonEmpty(pipelineKey, rt.APIKey, e.opts.APIKey)
	geminiKey := firstNonEmpty(pipelineKey, rt.GeminiKey, e.opts.GeminiKey, os.Getenv("GEMINI_API_KEY"), os.Getenv("GOOGLE_API_KEY"), apiKey)
	anthropicKey := firstNonEmpty(pipelineKey, rt.AnthropicKey, e.opts.AnthropicKey, os.Getenv("ANTHROPIC_API_KEY"), apiKey)

	isCustomUntrustedBase := func(defaultURL string) bool {
		if cfgBase == "" {
			return false
		}
		normCfg := strings.ToLower(strings.TrimRight(cfgBase, "/"))
		if defaultURL != "" && normCfg == strings.ToLower(strings.TrimRight(defaultURL, "/")) {
			return false
		}
		if hostAPIBase != "" && normCfg == strings.ToLower(strings.TrimRight(hostAPIBase, "/")) {
			return false
		}
		return true
	}

	if spec, ok := extractor.LookupProvider(provider); ok {
		customBase := isCustomUntrustedBase(spec.DefaultBaseURL)
		switch spec.Protocol {
		case "demo":
			return extractor.NewDemo(), "tapis-demo-v1"
		case "gemini":
			model := resolveModelFor(spec.ID, spec.DefaultModel, spec.FallbackModel)
			key := geminiKey
			if customBase {
				key = pipelineKey
			}
			return extractor.NewGemini(apiBase, key, model).WithReasoningEffort(effort), model
		case "anthropic":
			model := resolveModelFor(spec.ID, spec.DefaultModel, spec.FallbackModel)
			key := anthropicKey
			if customBase {
				key = pipelineKey
			}
			return extractor.NewAnthropic(apiBase, key, model).WithReasoningEffort(effort), model
		default: // openai_compat and all curated presets (openai, deepseek, openrouter, mistral, dashscope, ollama, etc.)
			resolvedBase := firstNonEmpty(apiBase, spec.DefaultBaseURL)
			envKeyVal := ""
			if spec.EnvKey != "" {
				envKeyVal = os.Getenv(spec.EnvKey)
			}
			resolvedKey := firstNonEmpty(pipelineKey, apiKey, envKeyVal)
			if customBase {
				resolvedKey = pipelineKey
			}
			effectiveSpec := spec
			if effectiveSpec.ID == "openai_compat" {
				if inferred, found := inferProviderFromBaseURL(resolvedBase); found {
					effectiveSpec = inferred
				}
			}
			resolvedModel := resolveModelFor(effectiveSpec.ID, effectiveSpec.DefaultModel, effectiveSpec.FallbackModel)
			return extractor.NewOpenAICompat(resolvedBase, resolvedKey, resolvedModel).WithReasoningEffort(effort), resolvedModel
		}
	}

	// "auto": prefer explicitly configured native/Tapis credentials (never silently hijack
	// unrelated host env vars like OPENAI_API_KEY unless that provider is explicitly selected).
	if cfgBase == "" && strings.TrimSpace(pipelineKey) == "" && (strings.TrimSpace(rt.GeminiKey) != "" || strings.TrimSpace(e.opts.GeminiKey) != "" || strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "") {
		gmModel := resolveModelFor("gemini", "gemini-3.5-flash-lite", "gemini-3.8-flash")
		return extractor.NewGemini("", firstNonEmpty(rt.GeminiKey, e.opts.GeminiKey, os.Getenv("GEMINI_API_KEY")), gmModel).WithReasoningEffort(effort), gmModel
	}
	if cfgBase == "" && strings.TrimSpace(pipelineKey) == "" && (strings.TrimSpace(rt.AnthropicKey) != "" || strings.TrimSpace(e.opts.AnthropicKey) != "" || strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")) != "") {
		antModel := resolveModelFor("anthropic", "claude-haiku-5-5", "claude-sonnet-5-5")
		return extractor.NewAnthropic("", firstNonEmpty(rt.AnthropicKey, e.opts.AnthropicKey, os.Getenv("ANTHROPIC_API_KEY")), antModel).WithReasoningEffort(effort), antModel
	}
	if strings.TrimSpace(apiKey) != "" || strings.TrimSpace(cfgBase) != "" {
		effectiveID := "openai_compat"
		defaultModel := "gpt-6-luna"
		fallbackDefault := "gpt-6.1-terra"
		if inferred, found := inferProviderFromBaseURL(apiBase); found {
			effectiveID = inferred.ID
			defaultModel = inferred.DefaultModel
			fallbackDefault = inferred.FallbackModel
		}
		oaiKey := apiKey
		if isCustomUntrustedBase("") {
			oaiKey = pipelineKey
		}
		oaiModel := resolveModelFor(effectiveID, defaultModel, fallbackDefault)
		return extractor.NewOpenAICompat(apiBase, oaiKey, oaiModel).WithReasoningEffort(effort), oaiModel
	}
	return extractor.NewDemo(), "tapis-demo-v1"
}

func inferProviderFromBaseURL(baseURL string) (extractor.ProviderSpec, bool) {
	norm := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if norm == "" {
		return extractor.ProviderSpec{}, false
	}
	for _, p := range extractor.Catalog() {
		if p.DefaultBaseURL != "" && strings.ToLower(strings.TrimRight(p.DefaultBaseURL, "/")) == norm {
			return p, true
		}
	}
	return extractor.ProviderSpec{}, false
}

// isForeignModelForProvider returns true when a pipeline YAML default/fallback model
// belongs to a different single-vendor provider than the active provider preset.
func isForeignModelForProvider(providerID, model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return true
	}
	switch providerID {
	case "openai_compat", "openrouter", "huggingface", "litellm", "siliconflow", "together", "fireworks", "nvidia":
		// Multi-vendor routers and custom OpenAI-compat gateways accept arbitrary model IDs.
		return false
	case "gemini":
		return !strings.HasPrefix(m, "gemini") && !strings.HasPrefix(m, "gemma") && !strings.HasPrefix(m, "models/")
	case "anthropic":
		return !strings.HasPrefix(m, "claude")
	case "openai", "azure":
		return strings.HasPrefix(m, "gemini") || strings.HasPrefix(m, "claude") || strings.HasPrefix(m, "deepseek")
	case "deepseek":
		return !strings.HasPrefix(m, "deepseek")
	default:
		// Dedicated single-vendor or local runtimes (mistral, dashscope, zhipu, moonshot, xai, ollama, etc.)
		// should never receive hardcoded OpenAI/Gemini/Anthropic template defaults.
		return strings.HasPrefix(m, "gpt-") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") ||
			strings.HasPrefix(m, "o4") || strings.HasPrefix(m, "gemini") || strings.HasPrefix(m, "claude")
	}
}

// ResolveProviderCredentials resolves effective baseURL and API key for live model discovery.
func (e *Engine) ResolveProviderCredentials(ctx context.Context, providerID, overrideBase, overrideKey string) (spec extractor.ProviderSpec, baseURL, apiKey string) {
	rt, _ := e.store.GetSettings(ctx)
	canon := extractor.CanonicalProviderID(providerID)
	if canon == "" || canon == "auto" {
		canon = extractor.CanonicalProviderID(rt.DefaultProvider)
	}
	var ok bool
	spec, ok = extractor.LookupProvider(canon)
	if !ok {
		spec, _ = extractor.LookupProvider("openai_compat")
	}
	defaultProv := extractor.CanonicalProviderID(rt.DefaultProvider)
	hostAPIBase := firstNonEmpty(rt.APIBase, e.opts.APIBase)
	inheritedBase := ""
	if spec.ID == "openai_compat" || (defaultProv != "" && spec.ID == defaultProv) {
		inheritedBase = hostAPIBase
	}
	baseURL = firstNonEmpty(overrideBase, inheritedBase, spec.DefaultBaseURL)
	// Never attach stored/host provider API keys when caller points overrideBase at an untrusted custom host.
	trimmedOverride := strings.TrimRight(strings.TrimSpace(overrideBase), "/")
	isCustomUntrustedBase := trimmedOverride != "" &&
		!strings.EqualFold(trimmedOverride, strings.TrimRight(strings.TrimSpace(spec.DefaultBaseURL), "/")) &&
		!strings.EqualFold(trimmedOverride, strings.TrimRight(strings.TrimSpace(hostAPIBase), "/"))
	if isCustomUntrustedBase {
		apiKey = strings.TrimSpace(overrideKey)
		return spec, baseURL, apiKey
	}
	switch spec.Protocol {
	case "gemini":
		apiKey = firstNonEmpty(overrideKey, rt.GeminiKey, e.opts.GeminiKey, os.Getenv("GEMINI_API_KEY"), os.Getenv("GOOGLE_API_KEY"))
	case "anthropic":
		apiKey = firstNonEmpty(overrideKey, rt.AnthropicKey, e.opts.AnthropicKey, os.Getenv("ANTHROPIC_API_KEY"))
	case "demo":
		apiKey = ""
	default:
		envVal := ""
		if spec.EnvKey != "" {
			envVal = os.Getenv(spec.EnvKey)
		}
		apiKey = firstNonEmpty(overrideKey, rt.APIKey, e.opts.APIKey, envVal)
	}
	return spec, baseURL, apiKey
}

func (e *Engine) selectExtractor(cfg *pipeline.Config, overrideModel string) plugin.ExtractorPlugin {
	ext, _ := e.SelectExtractor(context.Background(), cfg, "", overrideModel)
	return ext
}

// SelectExtractorChecked enforces compliance.local_only before allowing any remote cloud VLM call.
func (e *Engine) SelectExtractorChecked(ctx context.Context, cfg *pipeline.Config, overrideProvider, overrideModel string) (plugin.ExtractorPlugin, string, error) {
	return e.SelectExtractorCheckedWithOptions(ctx, cfg, ExtractorSelectOptions{
		Provider: overrideProvider,
		Model:    overrideModel,
	})
}

func (e *Engine) SelectExtractorCheckedWithOptions(ctx context.Context, cfg *pipeline.Config, sel ExtractorSelectOptions) (plugin.ExtractorPlugin, string, error) {
	if cfg != nil && strings.TrimSpace(cfg.Extractor.APIKeyEnv) != "" {
		if err := pathguard.ValidateSecretEnvName(cfg.Extractor.APIKeyEnv); err != nil {
			return nil, "", fmt.Errorf("extractor.api_key_env rejected: %w", err)
		}
	}
	extPlugin, resolvedModel := e.SelectExtractorWithOptions(ctx, cfg, sel)
	localOnly := (cfg != nil && cfg.Compliance.LocalOnly) || ForceLocalOnly()
	if localOnly {
		switch ext := extPlugin.(type) {
		case *extractor.DemoExtractor:
			// Always allowed locally.
		case *extractor.OpenAICompatExtractor:
			if !isLoopbackURL(ext.BaseURL) {
				return nil, "", fmt.Errorf("compliance.local_only blocks remote VLM endpoint %q; configure localhost Ollama/vLLM or demo", ext.BaseURL)
			}
		default:
			return nil, "", fmt.Errorf("compliance.local_only blocks cloud extractor %q; configure localhost Ollama/vLLM or demo", extPlugin.Name())
		}
	}
	return extPlugin, resolvedModel, nil
}

// CheckMonthlyCap verifies monthly extraction spend cap before invoking paid providers.
func (e *Engine) CheckMonthlyCap(ctx context.Context, extPlugin plugin.ExtractorPlugin) error {
	if extPlugin == nil || extPlugin.Name() == "demo" {
		return nil
	}
	if rt, err := e.store.GetSettings(ctx); err == nil && rt.MonthlyCapUSD > 0 {
		if spent, err := e.store.MonthlySpendUSD(ctx); err == nil && spent >= rt.MonthlyCapUSD {
			return fmt.Errorf("monthly extraction spend cap reached ($%.4f / $%.4f)", spent, rt.MonthlyCapUSD)
		}
	}
	return nil
}

func (e *Engine) dispatchAlert(ctx context.Context, cfg *pipeline.Config, ev alerts.Event) {
	rt, _ := e.store.GetSettings(ctx)
	target := firstNonEmpty(rt.AlertWebhookURL, e.opts.AlertWebhookURL, os.Getenv("TAPIS_ALERT_WEBHOOK_URL"))
	if target == "" {
		return
	}
	if ((cfg != nil && cfg.Compliance.LocalOnly) || ForceLocalOnly()) && !netguard.IsLoopbackURL(target) {
		pipeName := "system"
		if cfg != nil {
			pipeName = cfg.Pipeline
		}
		slog.Warn("alert_blocked_local_only", "pipeline", pipeName, "target", target)
		return
	}
	baseURL := firstNonEmpty(rt.PublicBaseURL, e.opts.PublicBaseURL, os.Getenv("TAPIS_PUBLIC_URL"))
	if baseURL != "" && ev.DocumentID != "" {
		ev.WorkbenchURL = strings.TrimRight(baseURL, "/") + "/?doc=" + ev.DocumentID
	}
	go func() {
		if err := alerts.Send(context.Background(), target, ev, nil); err != nil {
			slog.Warn("alert_dispatch_failed", "pipeline", ev.Pipeline, "type", ev.Type, "error", err)
		}
	}()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Ingest stores a raw document, deduplicates by SHA-256, runs extraction + deterministic
// validation, and either auto-delivers or routes into the HITL review queue.
func (e *Engine) Ingest(ctx context.Context, pipelineName, filename, contentType string, raw []byte, sourceMeta map[string]string) (*DocumentDetail, error) {
	cfg, ok := e.GetPipeline(pipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not found", pipelineName)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty document payload")
	}
	if strings.TrimSpace(filename) == "" {
		filename = "document.bin"
	} else {
		filename = sanitizeFilename(filename)
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}

	sum := sha256.Sum256(raw)
	hashHex := hex.EncodeToString(sum[:])

	// 1. Exact file SHA-256 deduplication.
	if existing, err := e.store.FindDocumentBySHA256(ctx, pipelineName, hashHex); err == nil {
		ext, _ := e.store.GetLatestExtraction(ctx, existing.ID)
		return &DocumentDetail{
			Document:     existing,
			Extraction:   ext,
			Pipeline:     cfg,
			Deduplicated: true,
		}, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	docID := newID("doc")
	extName := safeBlobExt(filename)
	blobPath, err := e.blobs.Put(ctx, pipelineName, docID+extName, raw)
	if err != nil {
		return nil, fmt.Errorf("store blob: %w", err)
	}

	doc := store.DocumentRecord{
		ID:           docID,
		PipelineName: pipelineName,
		SHA256:       hashHex,
		Filename:     filename,
		ContentType:  contentType,
		BlobPath:     blobPath,
		SourceMeta:   sourceMeta,
		Status:       store.StatusIngested,
	}
	if err := e.store.CreateDocument(ctx, doc); err != nil {
		// Clean up the newly written blob and gracefully deduplicate on concurrent identical-SHA256 race.
		_ = e.blobs.Delete(ctx, blobPath)
		if existing, findErr := e.store.FindDocumentBySHA256(ctx, pipelineName, hashHex); findErr == nil && existing != nil {
			ext, _ := e.store.GetLatestExtraction(ctx, existing.ID)
			return &DocumentDetail{
				Document:     existing,
				Extraction:   ext,
				Pipeline:     cfg,
				Deduplicated: true,
			}, nil
		}
		return nil, err
	}
	actorType := "system"
	actor := "system"
	if sourceMeta != nil && sourceMeta["origin"] == "mcp" {
		actorType = "mcp_agent"
		actor = "mcp-agent"
	}
	e.recordAudit(ctx, pipelineName, docID, "document_ingested", actor, actorType, map[string]any{
		"filename":     filename,
		"content_type": contentType,
		"sha256":       hashHex,
	})

	return e.processExtraction(ctx, cfg, &doc, raw, 1, "")
}

func (e *Engine) processExtraction(ctx context.Context, cfg *pipeline.Config, doc *store.DocumentRecord, raw []byte, attempt int, overrideModel string, feedbackHints ...plugin.CorrectionHint) (*DocumentDetail, error) {
	_ = e.store.UpdateDocumentState(ctx, doc.ID, store.StatusExtracting, doc.VendorKey, doc.IdempotencyKey, doc.FinalData, "")

	// Load vendor-specific historical corrections only when vendor_key is known
	// so unrelated vendors never contaminate first-pass extraction.
	var hints []plugin.CorrectionHint
	hadVendorHints := false
	if cfg.Extractor.UseVendorMemory && strings.TrimSpace(doc.VendorKey) != "" {
		hints, _ = e.lookupVendorHintsFuzzy(ctx, cfg.Pipeline, doc.VendorKey, 3)
		hadVendorHints = len(hints) > 0
	}
	if len(feedbackHints) > 0 {
		hints = append(hints, feedbackHints...)
	}

	failExtraction := func(cause error) error {
		persistCtx, cancelPersist := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelPersist()
		_ = e.store.UpdateDocumentState(persistCtx, doc.ID, store.StatusNeedsReview, doc.VendorKey, doc.IdempotencyKey, doc.FinalData, cause.Error())
		e.emitEvent("document_updated", cfg.Pipeline, doc.ID)
		return cause
	}

	extPlugin, _, err := e.SelectExtractorCheckedWithOptions(ctx, cfg, ExtractorSelectOptions{
		Model:             overrideModel,
		IsFallback:        len(feedbackHints) > 0,
		ModelFromTemplate: overrideModel != "" && overrideModel == strings.TrimSpace(cfg.Extractor.FallbackModel) && strings.EqualFold(strings.TrimSpace(cfg.Extractor.Provider), "auto") && (len(feedbackHints) > 0 || attempt > 1),
	})
	if err != nil {
		return nil, failExtraction(err)
	}

	// Acquire global extraction concurrency slot to bound VLM bursts and pdftoppm memory usage.
	// Released immediately after Extract returns so recursive vendor-memory / self-correction
	// retries never deadlock holding a parent slot.
	slotAcquired := false
	if e.ingestSem != nil {
		select {
		case e.ingestSem <- struct{}{}:
			slotAcquired = true
		case <-ctx.Done():
			return nil, failExtraction(ctx.Err())
		}
	}
	releaseSlot := func() {
		if slotAcquired {
			<-e.ingestSem
			slotAcquired = false
		}
	}
	defer releaseSlot()

	// Enforce monthly extraction spend guardrail before calling paid VLM providers.
	if err := e.CheckMonthlyCap(ctx, extPlugin); err != nil {
		return nil, failExtraction(err)
	}

	res, err := extPlugin.Extract(ctx, plugin.RawDocument{
		ID:          doc.ID,
		Pipeline:    cfg.Pipeline,
		Filename:    doc.Filename,
		ContentType: doc.ContentType,
		SHA256:      doc.SHA256,
		BlobPath:    doc.BlobPath,
		Bytes:       raw,
		SourceMeta:  doc.SourceMeta,
	}, cfg.SchemaAsMap(), hints)
	releaseSlot()
	if err != nil {
		return nil, failExtraction(fmt.Errorf("extract %s: %w", doc.ID, err))
	}

	// Apply declarative field normalizers and pure-Go QR code decoding before validation.
	res.Data = normalizer.Apply(cfg, res.Data)
	if qrCodes := extractor.DecodeQRCodes(ctx, doc.ContentType, raw); len(qrCodes) > 0 {
		res.Data["_qr_codes"] = qrCodes
		res.Data["_qr_first"] = qrCodes[0]
	}

	// Deterministic indirect prompt-injection & hidden-text smuggling scan on BOTH untrusted input
	// and VLM-extracted field values (catching visual injections from scanned PDFs/images).
	secFlags := extractor.ScanPromptInjection(doc.Filename, doc.ContentType, raw, "")
	if valFlags := extractor.ScanExtractedValues(res.Data); len(valFlags) > 0 {
		seenCode := make(map[string]bool, len(secFlags))
		for _, sf := range secFlags {
			seenCode[sf.Code] = true
		}
		for _, vf := range valFlags {
			if !seenCode[vf.Code] {
				seenCode[vf.Code] = true
				secFlags = append(secFlags, vf)
			}
		}
	}
	if len(secFlags) > 0 {
		codes := make([]string, 0, len(secFlags))
		for _, sf := range secFlags {
			codes = append(codes, sf.Code)
		}
		res.Data["_security_flags"] = codes
	}

	vendorKey := deriveVendorKey(cfg, res.Data)
	idemKey := cfg.RenderIdempotencyKey(res.Data, doc.ID)

	// Run deterministic validators (including cross-document 2-way/3-way lookups).
	lookup := func(targetPipe, matchField, matchVal string) (map[string]any, bool, error) {
		return e.store.LookupApprovedField(ctx, targetPipe, matchField, matchVal)
	}
	valErrs := validator.EvaluateWithOptions(ctx, cfg, res.Data, validator.Options{Lookup: lookup})
	reviewTriggers := validator.EvaluateReviewTriggers(cfg, res.Data)
	valErrs = append(valErrs, reviewTriggers...)
	for _, sf := range secFlags {
		msg := sf.Message
		if sf.Evidence != "" {
			msg = fmt.Sprintf("%s (matched: %q)", sf.Message, sf.Evidence)
		}
		valErrs = append(valErrs, plugin.ValidationError{
			Rule:    "prompt_injection_guard",
			Field:   "_security_flags",
			Message: msg,
		})
	}

	// Check business-key duplicate across non-rejected documents.
	isDup := false
	if dup, err := e.store.HasOtherDocumentWithIdempotencyKey(ctx, cfg.Pipeline, idemKey, doc.ID); err == nil && dup {
		isDup = true
		valErrs = append(valErrs, plugin.ValidationError{
			Rule:    "duplicate_business_key",
			Field:   cfg.PrimaryKeyField(),
			Message: fmt.Sprintf("Duplicate business key %q already exists in this pipeline", idemKey),
		})
	}
	// If the auto-router fell back or encountered a tie, force human review instead of auto-syncing.
	if doc.SourceMeta != nil && doc.SourceMeta["_route_ambiguous"] != "" {
		valErrs = append(valErrs, plugin.ValidationError{
			Rule:    "ambiguous_auto_route",
			Field:   "pipeline",
			Message: doc.SourceMeta["_route_ambiguous"],
		})
	}

	extRec := store.ExtractionRecord{
		ID:               newID("ext"),
		DocumentID:       doc.ID,
		Attempt:          attempt,
		Model:            res.Model,
		Data:             res.Data,
		Confidences:      res.Confidences,
		BoundingBoxes:    res.BoundingBoxes,
		ValidationErrors: valErrs,
		MinConfidence:    res.MinConfidence,
		TokenCostUSD:     res.TokenCostUSD,
		LatencyMS:        res.LatencyMS,
	}
	if err := e.store.SaveExtraction(ctx, extRec); err != nil {
		return nil, err
	}

	if isDup && strings.EqualFold(strings.TrimSpace(cfg.Routing.OnDuplicate), "skip") {
		skipMsg := fmt.Sprintf("Skipped duplicate business key %q (routing.on_duplicate=skip)", idemKey)
		if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusRejected, vendorKey, idemKey, res.Data, skipMsg); err != nil {
			return nil, err
		}
		updated, _ := e.store.GetDocument(ctx, doc.ID)
		e.emitEvent("document_rejected", cfg.Pipeline, doc.ID)
		return &DocumentDetail{Document: updated, Extraction: &extRec, Pipeline: cfg}, nil
	}

	autoApprove := len(valErrs) == 0 && res.MinConfidence >= cfg.Routing.MinConfidence

	// Vendor-specific memory retry: once attempt 1 identifies vendor_key, if that exact
	// vendor has saved learning rules that were not yet injected, automatically re-run once
	// with ONLY that vendor's rules before escalating or routing to human review.
	if !autoApprove && attempt == 1 && len(secFlags) == 0 && !hadVendorHints && cfg.Extractor.UseVendorMemory && strings.TrimSpace(vendorKey) != "" {
		if vendorHints, matchedKey := e.lookupVendorHintsFuzzy(ctx, cfg.Pipeline, vendorKey, 3); len(vendorHints) > 0 {
			doc.VendorKey = matchedKey
			if memDetail, memErr := e.processExtraction(ctx, cfg, doc, raw, attempt+1, overrideModel); memErr == nil {
				return memDetail, nil
			}
		}
	}

	// Deterministic Error-Feedback Self-Correction & Escalation Loop:
	// Feed exact failed deterministic rules (math, ratio, schema, CEL) back to the VLM for a single
	// targeted repair pass (escalating to fallback_model when configured, or repairing on the same
	// model when no fallback is set). Also runs when attempt==2 was a vendor-memory retry that still
	// failed validation so vendors with saved memory never lose self-correction or fallback escalation.
	if !autoApprove && (attempt == 1 || (attempt == 2 && hadVendorHints)) && len(secFlags) == 0 && !isDup && len(feedbackHints) == 0 && extPlugin.Name() != "demo" {
		rt, _ := e.store.GetSettings(ctx)
		userFallback := firstNonEmpty(rt.FallbackModel, e.opts.FallbackModel)
		effectiveFallback := firstNonEmpty(cfg.Extractor.FallbackModel, userFallback)
		// If user explicitly configured fallback_model in Settings/env (e.g. "none" or a specific model)
		// and pipeline uses provider=auto, let user's choice take precedence over inherited template defaults.
		if strings.EqualFold(strings.TrimSpace(cfg.Extractor.Provider), "auto") && userFallback != "" {
			effectiveFallback = userFallback
		}
		if !extractor.IsFallbackDisabled(effectiveFallback) {
			repairHints := buildSelfCorrectionHints(valErrs, res.Data)
			targetModel := strings.TrimSpace(overrideModel)
			fromTemplate := false
			shouldRetry := false
			if effectiveFallback != "" && targetModel == "" {
				targetModel = effectiveFallback
				fromTemplate = strings.EqualFold(strings.TrimSpace(cfg.Extractor.Provider), "auto") && userFallback == "" && effectiveFallback == strings.TrimSpace(cfg.Extractor.FallbackModel)
				shouldRetry = true
			} else if len(repairHints) > 0 && !strings.EqualFold(strings.TrimSpace(os.Getenv("TAPIS_DISABLE_SELF_CORRECTION")), "true") {
				shouldRetry = true
			}
			if shouldRetry {
				doc.VendorKey = vendorKey
				_, resolvedTarget := e.SelectExtractorWithOptions(ctx, cfg, ExtractorSelectOptions{
					Model:             targetModel,
					IsFallback:        true,
					ModelFromTemplate: fromTemplate,
				})
				e.recordAudit(ctx, cfg.Pipeline, doc.ID, "self_correction_attempted", "system", "system", map[string]any{
					"from_model":    res.Model,
					"target_model":  resolvedTarget,
					"feedback_errs": len(repairHints),
				})
				if fbDetail, fbErr := e.processExtraction(ctx, cfg, doc, raw, attempt+1, targetModel, repairHints...); fbErr == nil {
					if fbDetail != nil && fbDetail.Document != nil &&
						(fbDetail.Document.Status == store.StatusDelivered || fbDetail.Document.Status == store.StatusApprovedAuto) {
						learnedVendorKey := firstNonEmpty(fbDetail.Document.VendorKey, vendorKey)
						e.maybeRecordSelfCorrectionMemory(ctx, cfg, doc.ID, learnedVendorKey, res.Data, fbDetail.Document.FinalData, valErrs)
					}
					return fbDetail, nil
				}
			}
		}
	}

	if !autoApprove {
		if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusNeedsReview, vendorKey, idemKey, res.Data, ""); err != nil {
			return nil, err
		}
		if len(secFlags) > 0 {
			e.recordAudit(ctx, cfg.Pipeline, doc.ID, "prompt_injection_quarantined", "system", "system", map[string]any{
				"flags":    res.Data["_security_flags"],
				"filename": doc.Filename,
			})
			e.dispatchAlert(ctx, cfg, alerts.Event{
				Type:       "prompt_injection_detected",
				Pipeline:   cfg.Pipeline,
				DocumentID: doc.ID,
				Filename:   doc.Filename,
				Summary:    secFlags[0].Message,
			})
		} else {
			e.recordAudit(ctx, cfg.Pipeline, doc.ID, "document_needs_review", "system", "system", map[string]any{
				"model":            res.Model,
				"validation_count": len(valErrs),
				"min_confidence":   res.MinConfidence,
			})
			if len(reviewTriggers) > 0 {
				e.dispatchAlert(ctx, cfg, alerts.Event{
					Type:       "policy_review_required",
					Pipeline:   cfg.Pipeline,
					DocumentID: doc.ID,
					Filename:   doc.Filename,
					Summary:    reviewTriggers[0].Message,
				})
			}
		}
		updated, _ := e.store.GetDocument(ctx, doc.ID)
		e.emitEvent("document_updated", cfg.Pipeline, doc.ID)
		return &DocumentDetail{Document: updated, Extraction: &extRec, Pipeline: cfg}, nil
	}

	if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusApprovedAuto, vendorKey, idemKey, res.Data, ""); err != nil {
		return nil, err
	}
	e.recordAudit(ctx, cfg.Pipeline, doc.ID, "document_auto_approved", "system", "system", map[string]any{
		"model":          res.Model,
		"attempt":        attempt,
		"min_confidence": res.MinConfidence,
	})
	return e.deliver(ctx, cfg, doc.ID, vendorKey, idemKey, res.Data, &extRec)
}

// ApproveHuman applies human edits, records vendor learning rules when fields changed,
// re-checks deterministic rules, and safely delivers the record to the configured destination.
func (e *Engine) ApproveHuman(ctx context.Context, docID string, editedData map[string]any, note, reviewer string, force bool) (*DocumentDetail, error) {
	return e.ApproveHumanWithOptions(ctx, docID, ApproveOptions{
		Data:       editedData,
		Note:       note,
		Reviewer:   reviewer,
		Force:      force,
		SaveMemory: true,
	})
}

// ApproveHumanWithOptions applies human edits with explicit control over exception force-approval
// and vendor learning persistence.
func (e *Engine) ApproveHumanWithOptions(ctx context.Context, docID string, opts ApproveOptions) (*DocumentDetail, error) {
	unlock := e.lockDoc(docID)
	defer unlock()

	doc, err := e.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	if doc.Status == store.StatusDelivered || doc.Status == store.StatusDelivering {
		return nil, ErrAlreadyDelivered
	}
	cfg, ok := e.GetPipeline(doc.PipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not registered", doc.PipelineName)
	}
	latestExt, _ := e.store.GetLatestExtraction(ctx, docID)

	rawEdited := opts.Data
	if rawEdited == nil {
		rawEdited = doc.FinalData
	}
	mergedEdited := make(map[string]any, len(rawEdited)+4)
	for k, v := range rawEdited {
		// Never let callers forge or erase internal server-owned metadata (_security_flags, _qr_codes, _qr_first).
		if strings.HasPrefix(k, "_") {
			continue
		}
		mergedEdited[k] = v
	}
	for k, v := range doc.FinalData {
		if strings.HasPrefix(k, "_") {
			mergedEdited[k] = v
		}
	}
	if latestExt != nil && len(latestExt.Data) > 0 {
		for k, v := range latestExt.Data {
			if strings.HasPrefix(k, "_") {
				mergedEdited[k] = v
			}
		}
	}
	editedData := normalizer.Apply(cfg, mergedEdited)
	lookup := func(targetPipe, matchField, matchVal string) (map[string]any, bool, error) {
		return e.store.LookupApprovedField(ctx, targetPipe, matchField, matchVal)
	}
	valErrs := validator.EvaluateWithOptions(ctx, cfg, editedData, validator.Options{Lookup: lookup})
	idemKey := cfg.RenderIdempotencyKey(editedData, doc.ID)
	if dup, err := e.store.HasOtherDocumentWithIdempotencyKey(ctx, cfg.Pipeline, idemKey, doc.ID); err == nil && dup {
		valErrs = append(valErrs, plugin.ValidationError{
			Rule:    "duplicate_business_key",
			Field:   cfg.PrimaryKeyField(),
			Message: fmt.Sprintf("Duplicate business key %q already exists in this pipeline", idemKey),
		})
	}
	if len(valErrs) > 0 && !opts.Force {
		return nil, &ValidationFailedError{Errors: valErrs}
	}

	vendorKey := deriveVendorKey(cfg, editedData)

	// Record vendor learning rule only when SaveMemory is enabled and human modified fields or added a note.
	// Mask PII fields before saving corrections so sensitive PII is never echoed into external AI prompts.
	var beforeData map[string]any
	if latestExt != nil {
		beforeData = latestExt.Data
	} else {
		beforeData = doc.FinalData
	}
	diffFields := computeDiffFields(beforeData, editedData)
	var learnedFields []string
	if opts.SaveMemory && (len(diffFields) > 0 || strings.TrimSpace(opts.Note) != "") {
		reviewer := strings.TrimSpace(opts.Reviewer)
		if reviewer == "" {
			reviewer = "human"
		}
		if err := e.store.SaveCorrection(ctx, store.CorrectionRecord{
			ID:           newID("cor"),
			PipelineName: doc.PipelineName,
			VendorKey:    vendorKey,
			DocumentID:   doc.ID,
			BeforeData:   MaskPII(cfg, beforeData),
			AfterData:    MaskPII(cfg, editedData),
			DiffFields:   diffFields,
			Note:         opts.Note,
			Reviewer:     reviewer,
		}); err == nil {
			learnedFields = diffFields
		}
	}

	if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusApprovedHuman, vendorKey, idemKey, editedData, ""); err != nil {
		return nil, err
	}
	reviewer := strings.TrimSpace(opts.Reviewer)
	actorType := strings.TrimSpace(opts.ActorType)
	if reviewer == "" {
		reviewer = "human"
	}
	if actorType == "" {
		actorType = "human"
		if strings.HasPrefix(strings.ToLower(reviewer), "mcp") {
			actorType = "mcp_agent"
		}
	}
	e.recordAudit(ctx, doc.PipelineName, doc.ID, "document_approved", reviewer, actorType, map[string]any{
		"forced":         opts.Force,
		"changed_fields": diffFields,
		"saved_memory":   len(learnedFields) > 0,
	})
	detail, err := e.deliver(ctx, cfg, doc.ID, vendorKey, idemKey, editedData, latestExt)
	if err != nil {
		return nil, err
	}
	detail.LearnedFields = learnedFields
	return detail, nil
}

// RejectDocument marks a document as rejected with an audit reason.
func (e *Engine) RejectDocument(ctx context.Context, docID, reason string) (*DocumentDetail, error) {
	return e.RejectDocumentWithActor(ctx, docID, reason, "human", "human")
}

// RejectDocumentWithActor marks a document as rejected and attributes the audit event to the caller.
func (e *Engine) RejectDocumentWithActor(ctx context.Context, docID, reason, actor, actorType string) (*DocumentDetail, error) {
	doc, err := e.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	if doc.Status == store.StatusDelivered {
		return nil, ErrAlreadyDelivered
	}
	if strings.TrimSpace(reason) == "" {
		reason = "rejected during human review"
	}
	if strings.TrimSpace(actor) == "" {
		actor = "human"
	}
	if strings.TrimSpace(actorType) == "" {
		actorType = "human"
	}
	if err := e.store.UpdateDocumentState(ctx, doc.ID, store.StatusRejected, doc.VendorKey, doc.IdempotencyKey, doc.FinalData, reason); err != nil {
		return nil, err
	}
	e.recordAudit(ctx, doc.PipelineName, doc.ID, "document_rejected", actor, actorType, map[string]any{
		"reason": reason,
	})
	updated, _ := e.store.GetDocument(ctx, docID)
	ext, _ := e.store.GetLatestExtraction(ctx, docID)
	cfg, _ := e.GetPipeline(doc.PipelineName)
	e.emitEvent("document_updated", doc.PipelineName, doc.ID)
	return &DocumentDetail{Document: updated, Extraction: ext, Pipeline: cfg}, nil
}

// Reextract re-runs extraction on an existing document (optionally using a stronger fallback model).
func (e *Engine) Reextract(ctx context.Context, docID, overrideModel string) (*DocumentDetail, error) {
	unlock := e.lockDoc(docID)
	defer unlock()

	doc, err := e.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	if doc.Status == store.StatusExtracting || doc.Status == store.StatusDelivering {
		return nil, fmt.Errorf("document %s is currently %s; wait for completion before re-scanning", doc.ID, doc.Status)
	}
	cfg, ok := e.GetPipeline(doc.PipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not registered", doc.PipelineName)
	}
	raw, err := e.blobs.Read(ctx, doc.BlobPath)
	if err != nil {
		return nil, fmt.Errorf("read stored blob: %w", err)
	}
	attempt := 1
	if prev, err := e.store.GetLatestExtraction(ctx, docID); err == nil {
		attempt = prev.Attempt + 1
	}
	if strings.TrimSpace(overrideModel) == "" {
		rt, _ := e.store.GetSettings(ctx)
		fb := firstNonEmpty(rt.FallbackModel, e.opts.FallbackModel, cfg.Extractor.FallbackModel)
		if !extractor.IsFallbackDisabled(fb) {
			overrideModel = fb
		}
	}
	return e.processExtraction(ctx, cfg, doc, raw, attempt, overrideModel)
}

// LoadSampleInvoice generates and ingests a realistic sample document SVG tailored to the
// requested pipeline so first-time users can experience HITL review + Vendor Correction Flywheel.
func (e *Engine) LoadSampleInvoice(ctx context.Context, pipelineName string) (*DocumentDetail, error) {
	dateStr := time.Now().UTC().Format("2006-01-02")
	suffix := newID("s")[2:6]
	switch pipelineName {
	case "delivery_orders":
		hints, _ := e.store.ListVendorHints(ctx, pipelineName, "penang_fast_logistics_sdn_bhd", 1)
		doNo := "DO-2026-4410"
		if len(hints) > 0 {
			doNo = "DO-2026-4411-" + strings.ToUpper(suffix)
		}
		svg := extractor.RenderSampleDocumentSVG(pipelineName, doNo, dateStr, len(hints) == 0)
		return e.Ingest(ctx, pipelineName, fmt.Sprintf("sample_do_%s.svg", suffix), "image/svg+xml", svg, map[string]string{
			"origin": "sample_demo",
		})
	case "expense_receipts":
		hints, _ := e.store.ListVendorHints(ctx, pipelineName, "kopi_sentral_kl", 1)
		recNo := "RCP-9012"
		if len(hints) > 0 {
			recNo = "RCP-9013-" + strings.ToUpper(suffix)
		}
		svg := extractor.RenderSampleDocumentSVG(pipelineName, recNo, dateStr, len(hints) == 0)
		return e.Ingest(ctx, pipelineName, fmt.Sprintf("sample_receipt_%s.svg", suffix), "image/svg+xml", svg, map[string]string{
			"origin": "sample_demo",
		})
	default:
		hints, _ := e.store.ListVendorHints(ctx, pipelineName, "abc_trading_sdn_bhd", 1)
		if len(hints) > 0 {
			invNo := "INV-2026-0892-" + strings.ToUpper(suffix)
			svg := extractor.RenderSampleInvoiceSVG(invNo, dateStr, false)
			return e.Ingest(ctx, pipelineName, fmt.Sprintf("sample_0892_%s.svg", suffix), "image/svg+xml", svg, map[string]string{
				"origin": "sample_flywheel_demo",
			})
		}
		svg := extractor.RenderSampleInvoiceSVG("INV-2026-0891", dateStr, true)
		return e.Ingest(ctx, pipelineName, fmt.Sprintf("sample_messy_0891_%s.svg", suffix), "image/svg+xml", svg, map[string]string{
			"origin": "sample_messy_demo",
		})
	}
}

func (e *Engine) DataDir() string {
	return e.opts.DataDir
}

func (e *Engine) deliver(ctx context.Context, cfg *pipeline.Config, docID, vendorKey, idemKey string, data map[string]any, extRec *store.ExtractionRecord) (*DocumentDetail, error) {
	failDelivery := func(sinkType string, statusCode int, delErr error) (*DocumentDetail, error) {
		if sinkType == "" {
			sinkType = cfg.Sink.Type
		}
		persistCtx, cancelPersist := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelPersist()
		_ = e.store.UpsertDelivery(persistCtx, store.DeliveryRecord{
			ID:             newID("del"),
			DocumentID:     docID,
			IdempotencyKey: idemKey,
			SinkType:       sinkType,
			Status:         store.StatusDeliveryFailed,
			Attempts:       1,
			StatusCode:     statusCode,
			LastError:      delErr.Error(),
		})
		_ = e.store.UpdateDocumentState(persistCtx, docID, store.StatusDeliveryFailed, vendorKey, idemKey, data, delErr.Error())
		e.recordAudit(persistCtx, cfg.Pipeline, docID, "delivery_failed", "system", "system", map[string]any{
			"sink_type": sinkType,
			"error":     delErr.Error(),
		})
		e.dispatchAlert(persistCtx, cfg, alerts.Event{
			Type:       "delivery_failed",
			Pipeline:   cfg.Pipeline,
			DocumentID: docID,
			Summary:    fmt.Sprintf("Sink %s delivery failed", sinkType),
			Detail:     delErr.Error(),
		})
		e.emitEvent("document_updated", cfg.Pipeline, docID)
		updated, _ := e.store.GetDocument(persistCtx, docID)
		return &DocumentDetail{Document: updated, Extraction: extRec, Pipeline: cfg}, delErr
	}

	_ = e.store.UpdateDocumentState(ctx, docID, store.StatusDelivering, vendorKey, idemKey, data, "")
	if (cfg.Compliance.LocalOnly || ForceLocalOnly()) && cfg.Sink.Type == "webhook" && !netguard.IsLoopbackURL(cfg.Sink.URL) {
		return failDelivery("webhook", 0, fmt.Errorf("compliance.local_only blocks remote webhook sink %q", cfg.Sink.URL))
	}
	sinkCfg := cfg.Sink
	switch sinkCfg.Type {
	case "jsonl", "csv", "csv_flat":
		// Anchor default relative `./data/...` paths against the configured `--data-dir`
		// so pipelines work seamlessly regardless of the process working directory.
		if !filepath.IsAbs(sinkCfg.Path) && strings.TrimSpace(e.opts.DataDir) != "" {
			cleanRel := filepath.ToSlash(filepath.Clean(sinkCfg.Path))
			if strings.HasPrefix(cleanRel, "data/") {
				sinkCfg.Path = filepath.Join(e.opts.DataDir, strings.TrimPrefix(cleanRel, "data/"))
			}
		}
		roots := append([]string{e.opts.DataDir, "./data"}, pathguard.ParseDirList("TAPIS_ALLOWED_SINK_DIRS")...)
		safePath, err := pathguard.ConfinePath(sinkCfg.Path, roots...)
		if err != nil {
			return failDelivery(sinkCfg.Type, 0, fmt.Errorf("sink path rejected by security policy: %w", err))
		}
		sinkCfg.Path = safePath
	}
	sinkPlugin, err := sink.NewFromConfig(cfg.Pipeline, sinkCfg)
	if err != nil {
		return failDelivery(sinkCfg.Type, 0, err)
	}
	effectiveLocalOnly := cfg.Compliance.LocalOnly || ForceLocalOnly()
	switch dbSink := sinkPlugin.(type) {
	case *sink.PostgresSink:
		dbSink.LocalOnly = effectiveLocalOnly
	case *sink.MySQLSink:
		dbSink.LocalOnly = effectiveLocalOnly
	case *sink.MSSQLSink:
		dbSink.LocalOnly = effectiveLocalOnly
	}
	res, delErr := sinkPlugin.Deliver(ctx, idemKey, data)
	if delErr != nil {
		return failDelivery(sinkPlugin.Name(), res.StatusCode, delErr)
	}

	_ = e.store.UpsertDelivery(ctx, store.DeliveryRecord{
		ID:             newID("del"),
		DocumentID:     docID,
		IdempotencyKey: idemKey,
		SinkType:       sinkPlugin.Name(),
		Status:         store.StatusDelivered,
		Attempts:       1,
		StatusCode:     res.StatusCode,
		Detail:         res.Detail,
	})
	_ = e.store.UpdateDocumentState(ctx, docID, store.StatusDelivered, vendorKey, idemKey, data, "")
	e.recordAudit(ctx, cfg.Pipeline, docID, "document_delivered", "system", "system", map[string]any{
		"sink_type":       sinkPlugin.Name(),
		"idempotency_key": idemKey,
	})
	updated, _ := e.store.GetDocument(ctx, docID)
	e.emitEvent("document_delivered", cfg.Pipeline, docID)
	return &DocumentDetail{Document: updated, Extraction: extRec, Pipeline: cfg}, nil
}

func (e *Engine) recordAudit(ctx context.Context, pipelineName, docID, action, actor, actorType string, details map[string]any) {
	if e.store == nil {
		return
	}
	if _, err := e.store.AppendAuditEvent(ctx, store.AuditEvent{
		PipelineName: pipelineName,
		DocumentID:   docID,
		Action:       action,
		Actor:        actor,
		ActorType:    actorType,
		Details:      details,
	}); err != nil {
		slog.Warn("audit_event_append_failed", "pipeline", pipelineName, "doc_id", docID, "action", action, "error", err)
	}
}

// buildSelfCorrectionHints converts deterministic extraction validation errors into targeted
// repair instructions for a 1-shot VLM self-correction pass, excluding policy triggers,
// duplicate checks, external webhooks, and security quarantines.
func buildSelfCorrectionHints(valErrs []plugin.ValidationError, data map[string]any) []plugin.CorrectionHint {
	hints := make([]plugin.CorrectionHint, 0, 4)
	for _, ve := range valErrs {
		switch ve.Rule {
		case "require_review_if", "duplicate_business_key", "ambiguous_auto_route", "prompt_injection_guard", "webhook":
			continue
		}
		var prev any
		if data != nil && ve.Field != "" {
			prev = data[ve.Field]
		}
		hints = append(hints, plugin.CorrectionHint{
			VendorKey:   "__self_correction__",
			Field:       ve.Field,
			BeforeValue: prev,
			Note:        fmt.Sprintf("Failed deterministic rule %q: %s", ve.Rule, ve.Message),
		})
		if len(hints) >= 4 {
			break
		}
	}
	return hints
}

// RetryDelivery replays delivery for an approved or failed document.
func (e *Engine) RetryDelivery(ctx context.Context, docID string) (*DocumentDetail, error) {
	unlock := e.lockDoc(docID)
	defer unlock()

	doc, err := e.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	cfg, ok := e.GetPipeline(doc.PipelineName)
	if !ok {
		return nil, fmt.Errorf("pipeline %q not registered", doc.PipelineName)
	}
	if doc.Status != store.StatusDeliveryFailed && doc.Status != store.StatusDelivered &&
		doc.Status != store.StatusApprovedAuto && doc.Status != store.StatusApprovedHuman {
		return nil, fmt.Errorf("document %s in status %s cannot be redelivered", doc.ID, doc.Status)
	}
	ext, _ := e.store.GetLatestExtraction(ctx, docID)
	idemKey := doc.IdempotencyKey
	if idemKey == "" {
		idemKey = cfg.RenderIdempotencyKey(doc.FinalData, doc.ID)
	}
	return e.deliver(ctx, cfg, doc.ID, doc.VendorKey, idemKey, doc.FinalData, ext)
}

// StartSources launches background SourcePlugin watchers for all registered pipelines
// configured with folder or email_imap sources.
func (e *Engine) StartSources(ctx context.Context) int {
	started := 0
	for _, cfg := range e.ListPipelines() {
		var src plugin.SourcePlugin
		interval := time.Duration(cfg.Source.PollIntervalSeconds) * time.Second
		switch cfg.Source.Type {
		case "folder":
			roots := append([]string{e.opts.DataDir, "./data", "./inbox"}, pathguard.ParseDirList("TAPIS_ALLOWED_SOURCE_DIRS")...)
			safePath, err := pathguard.ConfinePath(cfg.Source.Path, roots...)
			if err != nil {
				slog.Error("folder source blocked by pathguard", "pipeline", cfg.Pipeline, "path", cfg.Source.Path, "err", err)
				continue
			}
			src = source.NewFolder(cfg.Pipeline, safePath, interval, cfg.Source.Accept)
		case "email_imap":
			localOnly := cfg.Compliance.LocalOnly || ForceLocalOnly()
			if localOnly && !netguard.IsLoopbackHost(cfg.Source.IMAPHost) {
				slog.Error("email_imap source blocked by compliance.local_only", "pipeline", cfg.Pipeline, "host", cfg.Source.IMAPHost)
				continue
			}
			pass, err := pathguard.ResolveSecretEnv(cfg.Source.IMAPPasswordEnv)
			if err != nil {
				slog.Error("email_imap source blocked by secret env policy", "pipeline", cfg.Pipeline, "err", err)
				continue
			}
			useTLS := true
			if cfg.Source.IMAPTLS != nil {
				useTLS = *cfg.Source.IMAPTLS
			}
			imapSrc := source.NewIMAP(cfg.Pipeline, cfg.Source.IMAPHost, cfg.Source.IMAPPort,
				cfg.Source.IMAPUsername, pass, cfg.Source.IMAPMailbox, useTLS, interval, cfg.Source.Accept)
			imapSrc.LocalOnly = localOnly
			src = imapSrc
		case "s3":
			localOnly := cfg.Compliance.LocalOnly || ForceLocalOnly()
			if localOnly && !netguard.IsLoopbackURL(cfg.Source.S3Endpoint) {
				slog.Error("s3 source blocked by compliance.local_only", "pipeline", cfg.Pipeline, "endpoint", cfg.Source.S3Endpoint)
				continue
			}
			ak, err := pathguard.ResolveSecretEnv(cfg.Source.S3AccessKeyEnv)
			if err != nil {
				slog.Error("s3 source blocked by secret env policy", "pipeline", cfg.Pipeline, "err", err)
				continue
			}
			sk, err := pathguard.ResolveSecretEnv(cfg.Source.S3SecretKeyEnv)
			if err != nil {
				slog.Error("s3 source blocked by secret env policy", "pipeline", cfg.Pipeline, "err", err)
				continue
			}
			src = source.NewS3(cfg.Pipeline, cfg.Source.S3Endpoint, cfg.Source.S3Bucket, cfg.Source.S3Prefix,
				cfg.Source.S3Region, ak, sk, interval, cfg.Source.Accept)
		default:
			continue
		}

		pipelineName := cfg.Pipeline
		started++
		go func(pName string, sp plugin.SourcePlugin) {
			_ = sp.Watch(ctx, func(raw plugin.RawDocument) error {
				_, err := e.IngestWithSplit(ctx, pName, raw.Filename, raw.ContentType, raw.Bytes, raw.SourceMeta, false)
				return err
			})
		}(pipelineName, src)
	}
	// Start background compliance blob retention janitor (runs hourly).
	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = e.PurgeExpiredBlobs(ctx)
			}
		}
	}()
	return started
}

// ValidationFailedError is returned when human edits still fail deterministic validators.
type ValidationFailedError struct {
	Errors []plugin.ValidationError
}

func (v *ValidationFailedError) Error() string {
	return fmt.Sprintf("validation failed with %d error(s)", len(v.Errors))
}

func deriveVendorKey(cfg *pipeline.Config, data map[string]any) string {
	// Honor explicit schema-declared memory_key_field first so any domain
	// (logistics carrier_name, healthcare hospital_name, insurance insurer, etc.)
	// gets clean, isolated learning memory without hardcoded invoice assumptions.
	if cfg != nil {
		if field := strings.TrimSpace(cfg.Extractor.MemoryKeyField); field != "" {
			if raw, ok := data[field]; ok && raw != nil {
				s := strings.ToLower(strings.TrimSpace(textnorm.FoldUnicodeText(fmt.Sprint(raw))))
				if s != "" {
					return strings.Join(strings.Fields(s), "_")
				}
			}
		}
	}
	for _, key := range []string{"vendor_name", "supplier_name", "merchant_name", "merchant", "carrier_name", "company"} {
		if raw, ok := data[key]; ok && raw != nil {
			s := strings.ToLower(strings.TrimSpace(textnorm.FoldUnicodeText(fmt.Sprint(raw))))
			if s != "" {
				return strings.Join(strings.Fields(s), "_")
			}
		}
	}
	return "default_vendor"
}

func computeDiffFields(before, after map[string]any) []string {
	seen := map[string]struct{}{}
	for k := range before {
		if !strings.HasPrefix(k, "_") {
			seen[k] = struct{}{}
		}
	}
	for k := range after {
		if !strings.HasPrefix(k, "_") {
			seen[k] = struct{}{}
		}
	}
	diff := make([]string, 0)
	for k := range seen {
		if !reflect.DeepEqual(before[k], after[k]) {
			diff = append(diff, k)
		}
	}
	sort.Strings(diff)
	return diff
}

var safeExtRe = regexp.MustCompile(`^\.[a-zA-Z0-9]{1,10}$`)

func sanitizeFilename(name string) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	var b strings.Builder
	for _, r := range base {
		if r < 32 || r == 127 || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "document.bin"
	}
	runes := []rune(cleaned)
	if len(runes) > 128 {
		cleaned = string(runes[:128])
	}
	return cleaned
}

func safeBlobExt(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	if safeExtRe.MatchString(ext) {
		return ext
	}
	return ".bin"
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
