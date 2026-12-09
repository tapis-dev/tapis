package extractor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
)

// ModelSpec describes a curated multimodal or document-extraction model within a provider.
type ModelSpec struct {
	ID            string  `json:"id"`
	Label         string  `json:"label"`
	Tier          string  `json:"tier"` // recommended | fast | flagship | local | ocr
	InputPer1M    float64 `json:"input_per_1m_usd"`
	OutputPer1M   float64 `json:"output_per_1m_usd"`
	ContextWindow int     `json:"context_window,omitempty"`
	NativePDF     bool    `json:"native_pdf"`
	Vision        bool    `json:"vision"`
	Notes         string  `json:"notes,omitempty"`
}

// ProviderSpec describes a supported LLM/VLM provider or OpenAI-compatible preset.
type ProviderSpec struct {
	ID             string      `json:"id"`
	Name           string      `json:"name"`
	Protocol       string      `json:"protocol"` // gemini | anthropic | openai_compat | demo
	Category       string      `json:"category"` // cloud | gateway | local | builtin
	DefaultBaseURL string      `json:"default_base_url,omitempty"`
	DefaultModel   string      `json:"default_model"`
	FallbackModel  string      `json:"fallback_model,omitempty"`
	EnvKey         string      `json:"env_key,omitempty"`
	RequiresAPIKey bool        `json:"requires_api_key"`
	LocalOnlySafe  bool        `json:"local_only_safe"`
	NativePDF      bool        `json:"native_pdf"`
	DocsURL        string      `json:"docs_url,omitempty"`
	Description    string      `json:"description"`
	Models         []ModelSpec `json:"models"`
}

var providerAliases = map[string]string{
	"google":         "gemini",
	"google-gemini":  "gemini",
	"claude":         "anthropic",
	"azure-openai":   "azure",
	"azure_openai":   "azure",
	"foundry":        "azure",
	"qwen":           "dashscope",
	"alibaba":        "dashscope",
	"aliyun":         "dashscope",
	"glm":            "zhipu",
	"zai":            "zhipu",
	"kimi":           "moonshot",
	"doubao":         "volcengine",
	"ark":            "volcengine",
	"byteplus":       "volcengine",
	"grok":           "xai",
	"meta-ai":        "meta",
	"meta_ai":        "meta",
	"muse":           "meta",
	"hf":             "huggingface",
	"hugging-face":   "huggingface",
	"nim":            "nvidia",
	"lm-studio":      "lmstudio",
	"sglang":         "vllm",
	"llama.cpp":      "llamacpp",
	"llama-server":   "llamacpp",
	"custom":         "openai_compat",
	"openai-compat":  "openai_compat",
}

var providerCatalog = []ProviderSpec{
	{
		ID:             "gemini",
		Name:           "Google Gemini",
		Protocol:       "gemini",
		Category:       "cloud",
		DefaultBaseURL: "https://generativelanguage.googleapis.com/v1beta",
		DefaultModel:   "gemini-3.5-flash-lite",
		FallbackModel:  "gemini-3.8-flash",
		EnvKey:         "GEMINI_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      true,
		DocsURL:        "https://ai.google.dev/gemini-api/docs/models",
		Description:    "Native PDF and multimodal image extraction with 1M context and thinking-part filtering.",
		Models: []ModelSpec{
			{ID: "gemini-3.5-flash-lite", Label: "Gemini 3.5 Flash-Lite (Best Value)", Tier: "recommended", InputPer1M: 0.30, OutputPer1M: 2.50, ContextWindow: 1048576, NativePDF: true, Vision: true, Notes: "Fastest value native-PDF tier (Free Tier eligible); pairs cleanly with a stronger fallback_model."},
			{ID: "gemini-3.8-flash", Label: "Gemini 3.8 Flash", Tier: "fast", InputPer1M: 0.75, OutputPer1M: 3.75, ContextWindow: 1048576, NativePDF: true, Vision: true, Notes: "High-intelligence Flash model with thinking levels (low/medium/high) for complex tables and multilingual PDFs."},
			{ID: "gemini-3.6-flash", Label: "Gemini 3.6 Flash", Tier: "fast", InputPer1M: 0.75, OutputPer1M: 3.75, ContextWindow: 1048576, NativePDF: true, Vision: true, Notes: "Stable previous-increment Flash release (Free Tier eligible)."},
			{ID: "gemini-4-hydrogen", Label: "Gemini 4 Hydrogen", Tier: "fast", InputPer1M: 1.50, OutputPer1M: 7.50, ContextWindow: 1048576, NativePDF: true, Vision: true, Notes: "Next-gen Gemini 4 balanced model (Free Tier eligible) supporting low/medium/high/xhigh reasoning effort."},
			{ID: "gemini-4-neon", Label: "Gemini 4 Neon", Tier: "flagship", InputPer1M: 3.00, OutputPer1M: 15.00, ContextWindow: 1048576, NativePDF: true, Vision: true, Notes: "High-capability Gemini 4 reasoning tier for dense contracts and multi-page BOQs (Paid Tier)."},
			{ID: "gemini-4-carbon", Label: "Gemini 4 Carbon", Tier: "flagship", InputPer1M: 4.00, OutputPer1M: 20.00, ContextWindow: 1048576, NativePDF: true, Vision: true, Notes: "Frontier Gemini 4 reasoning model for maximum extraction accuracy on complex compliance packets (Paid Tier)."},
		},
	},
	{
		ID:             "anthropic",
		Name:           "Anthropic Claude",
		Protocol:       "anthropic",
		Category:       "cloud",
		DefaultBaseURL: "https://api.anthropic.com",
		DefaultModel:   "claude-haiku-5-5",
		FallbackModel:  "claude-sonnet-5-5",
		EnvKey:         "ANTHROPIC_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      true,
		DocsURL:        "https://docs.anthropic.com/en/docs/about-claude/models/overview",
		Description:    "Native PDF document blocks and high-precision visual layout extraction via Messages API.",
		Models: []ModelSpec{
			{ID: "claude-haiku-5-5", Label: "Claude Haiku 5.5 (Best Value)", Tier: "recommended", InputPer1M: 0.10, OutputPer1M: 0.50, ContextWindow: 1000000, NativePDF: true, Vision: true, Notes: "High-volume, low-latency 1M-context tier for receipts, slips, and invoices with adaptive thinking."},
			{ID: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5", Tier: "fast", InputPer1M: 2.00, OutputPer1M: 10.00, ContextWindow: 1000000, NativePDF: true, Vision: true, Notes: "Balanced 1M-context daily document extraction workhorse with strong table & contract accuracy."},
			{ID: "claude-opus-5-5", Label: "Claude Opus 5.5", Tier: "flagship", InputPer1M: 4.00, OutputPer1M: 20.00, ContextWindow: 1000000, NativePDF: true, Vision: true, Notes: "Flagship 1M-context always-on adaptive thinking tier for dense legal & compliance packets."},
			{ID: "claude-fable-5-2", Label: "Claude Fable 5.2", Tier: "flagship", InputPer1M: 8.00, OutputPer1M: 40.00, ContextWindow: 1000000, NativePDF: true, Vision: true, Notes: "Maximum reasoning depth 1M-context model for complex multi-document auditing."},
		},
	},
	{
		ID:             "openai",
		Name:           "OpenAI",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.openai.com/v1",
		DefaultModel:   "gpt-6-luna",
		FallbackModel:  "gpt-6.1-terra",
		EnvKey:         "OPENAI_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://platform.openai.com/docs/models",
		Description:    "Native multimodal vision models via Chat Completions (PDFs auto-rasterized with pdftoppm or pure-Go text bridge).",
		Models: []ModelSpec{
			{ID: "gpt-6-luna", Label: "GPT-6 Luna (Best Value)", Tier: "recommended", InputPer1M: 0.15, OutputPer1M: 0.60, ContextWindow: 400000, NativePDF: false, Vision: true, Notes: "Highest price-performance multimodal tier for high-volume invoice, receipt, and form extraction."},
			{ID: "gpt-6.1-terra", Label: "GPT-6.1 Terra", Tier: "fast", InputPer1M: 0.30, OutputPer1M: 1.50, ContextWindow: 400000, NativePDF: false, Vision: true, Notes: "Fast mid-tier escalation for complex multi-column tables and handwritten scans."},
			{ID: "gpt-6.2-sol", Label: "GPT-6.2 Sol", Tier: "recommended", InputPer1M: 2.00, OutputPer1M: 8.00, ContextWindow: 400000, NativePDF: false, Vision: true, Notes: "Balanced everyday vision and structured JSON workhorse."},
			{ID: "gpt-6.2-astra", Label: "GPT-6.2 Astra", Tier: "flagship", InputPer1M: 5.00, OutputPer1M: 20.00, ContextWindow: 400000, NativePDF: false, Vision: true, Notes: "Flagship visual reasoning tier for dense scans and legal agreements."},
			{ID: "gpt-4.1-mini", Label: "GPT-4.1 Mini", Tier: "fast", InputPer1M: 0.40, OutputPer1M: 1.60, ContextWindow: 1047576, NativePDF: false, Vision: true, Notes: "Lightweight 1M multimodal legacy-compatible tier."},
			{ID: "gpt-4.1", Label: "GPT-4.1 (1M)", Tier: "recommended", InputPer1M: 2.00, OutputPer1M: 8.00, ContextWindow: 1047576, NativePDF: false, Vision: true, Notes: "Long-context 1M multimodal model compatible with existing OpenAI deployments."},
		},
	},
	{
		ID:             "azure",
		Name:           "Azure OpenAI / AI Foundry",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://<your-resource>.openai.azure.com/openai/v1",
		DefaultModel:   "gpt-6-luna",
		FallbackModel:  "gpt-6.1-terra",
		EnvKey:         "AZURE_OPENAI_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://learn.microsoft.com/en-us/azure/ai-foundry/openai/concepts/models",
		Description:    "Enterprise regional-compliance OpenAI deployments on Microsoft Azure (sends api-key + Bearer headers automatically).",
		Models: []ModelSpec{
			{ID: "gpt-6-luna", Label: "GPT-6 Luna (Azure Deployment)", Tier: "recommended", InputPer1M: 0.15, OutputPer1M: 0.60, ContextWindow: 400000, Vision: true, Notes: "Match your Azure deployment name; best value for enterprise document pipelines."},
			{ID: "gpt-6.1-terra", Label: "GPT-6.1 Terra (Azure Deployment)", Tier: "fast", InputPer1M: 0.30, OutputPer1M: 1.50, ContextWindow: 400000, Vision: true},
			{ID: "gpt-4.1-mini", Label: "GPT-4.1 Mini (Azure Deployment)", Tier: "fast", InputPer1M: 0.40, OutputPer1M: 1.60, ContextWindow: 1047576, Vision: true},
			{ID: "gpt-4.1", Label: "GPT-4.1 (Azure Deployment)", Tier: "flagship", InputPer1M: 2.00, OutputPer1M: 8.00, ContextWindow: 1047576, Vision: true},
		},
	},
	{
		ID:             "openrouter",
		Name:           "OpenRouter",
		Protocol:       "openai_compat",
		Category:       "gateway",
		DefaultBaseURL: "https://openrouter.ai/api/v1",
		DefaultModel:   "google/gemini-3.8-flash",
		FallbackModel:  "anthropic/claude-sonnet-5.5",
		EnvKey:         "OPENROUTER_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://openrouter.ai/models",
		Description:    "Unified multi-provider gateway routing 400+ vision and document models under a single API key.",
		Models: []ModelSpec{
			{ID: "google/gemini-3.8-flash", Label: "Gemini 3.8 Flash (via OpenRouter)", Tier: "recommended", InputPer1M: 0.75, OutputPer1M: 3.75, ContextWindow: 1048576, Vision: true},
			{ID: "google/gemini-3.5-flash-lite", Label: "Gemini 3.5 Flash-Lite (via OpenRouter)", Tier: "fast", InputPer1M: 0.30, OutputPer1M: 2.50, ContextWindow: 1048576, Vision: true},
			{ID: "anthropic/claude-sonnet-5.5", Label: "Claude Sonnet 5.5 (via OpenRouter)", Tier: "flagship", InputPer1M: 3.00, OutputPer1M: 15.00, ContextWindow: 200000, Vision: true},
			{ID: "openai/gpt-6-luna", Label: "GPT-6 Luna (via OpenRouter)", Tier: "fast", InputPer1M: 0.15, OutputPer1M: 0.60, ContextWindow: 400000, Vision: true},
			{ID: "openai/gpt-6.2-sol", Label: "GPT-6.2 Sol (via OpenRouter)", Tier: "recommended", InputPer1M: 2.00, OutputPer1M: 8.00, ContextWindow: 400000, Vision: true},
			{ID: "meta/muse-ember", Label: "Meta Muse Ember (via OpenRouter)", Tier: "fast", InputPer1M: 0.07, OutputPer1M: 0.35, ContextWindow: 1048576, Vision: true},
			{ID: "minimax/minimax-m3.1-flash", Label: "MiniMax M3.1 Flash (via OpenRouter)", Tier: "fast", InputPer1M: 0.15, OutputPer1M: 0.60, ContextWindow: 1000000, Vision: true},
			{ID: "qwen/qwen3.7-plus", Label: "Qwen 3.7 Plus (via OpenRouter)", Tier: "recommended", InputPer1M: 0.40, OutputPer1M: 1.20, ContextWindow: 1000000, Vision: true},
			{ID: "mistralai/mistral-large-4-0", Label: "Mistral Large 4.0 (via OpenRouter)", Tier: "flagship", InputPer1M: 2.00, OutputPer1M: 6.00, ContextWindow: 1000000, Vision: true},
		},
	},
	{
		ID:             "meta",
		Name:           "Meta AI (Muse)",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.meta.ai/v1",
		DefaultModel:   "muse-ember-1.1",
		FallbackModel:  "muse-spark-1.3",
		EnvKey:         "META_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://api.meta.ai/docs",
		Description:    "Meta Model API multimodal vision and reasoning models (1M context, flat long-context pricing, no training on standard pay-as-you-go traffic).",
		Models: []ModelSpec{
			{ID: "muse-ember-1.1", Label: "Muse Ember 1.1 (Best Value)", Tier: "recommended", InputPer1M: 0.07, OutputPer1M: 0.35, ContextWindow: 1048576, Vision: true, Notes: "Ultra-low-cost 1M-context multimodal vision workhorse with flat long-context pricing and adjustable reasoning effort."},
			{ID: "muse-spark-1.3", Label: "Muse Spark 1.3", Tier: "fast", InputPer1M: 1.25, OutputPer1M: 4.25, ContextWindow: 1048576, Vision: true, Notes: "High-precision 1M-context multimodal reasoning escalation for dense tables and complex forms."},
			{ID: "muse-wonder-1.0", Label: "Muse Wonder 1.0", Tier: "flagship", InputPer1M: 4.00, OutputPer1M: 20.00, ContextWindow: 1048576, Vision: true, Notes: "Flagship frontier 1M-context reasoning model for legal, financial, and compliance audits."},
			{ID: "muse-ember-1.0", Label: "Muse Ember 1.0", Tier: "fast", InputPer1M: 0.10, OutputPer1M: 0.40, ContextWindow: 1048576, Vision: true, Notes: "Previous Muse Ember generation."},
		},
	},
	{
		ID:             "mistral",
		Name:           "Mistral AI",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.mistral.ai/v1",
		DefaultModel:   "mistral-small-latest",
		FallbackModel:  "mistral-large-latest",
		EnvKey:         "MISTRAL_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://docs.mistral.ai/getting-started/models/",
		Description:    "European multimodal models (Mistral Small 4 / Large 4 / Ministral) with strong EU language & VAT invoice accuracy.",
		Models: []ModelSpec{
			{ID: "mistral-small-latest", Label: "Mistral Small 4", Tier: "recommended", InputPer1M: 0.20, OutputPer1M: 0.60, ContextWindow: 256000, Vision: true, Notes: "Apache-2.0 hybrid MoE with native vision parsing."},
			{ID: "mistral-large-latest", Label: "Mistral Large 4", Tier: "flagship", InputPer1M: 2.00, OutputPer1M: 6.00, ContextWindow: 1000000, Vision: true, Notes: "Flagship 1M context European multimodal reasoning model."},
			{ID: "ministral-8b-latest", Label: "Ministral 3 (8B)", Tier: "fast", InputPer1M: 0.10, OutputPer1M: 0.10, ContextWindow: 128000, Vision: true, Notes: "Edge-speed vision model for high-volume receipts and slips."},
		},
	},
	{
		ID:             "dashscope",
		Name:           "Alibaba Qwen (DashScope)",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
		DefaultModel:   "qwen3.6-plus",
		FallbackModel:  "qwen3.7-plus",
		EnvKey:         "DASHSCOPE_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://www.alibabacloud.com/help/en/model-studio/models",
		Description:    "High-accuracy CJK, APAC, and multilingual vision extraction via DashScope OpenAI-compatible API.",
		Models: []ModelSpec{
			{ID: "qwen3.6-plus", Label: "Qwen 3.6 Plus", Tier: "recommended", InputPer1M: 0.40, OutputPer1M: 1.20, ContextWindow: 1000000, Vision: true, Notes: "Balanced 1M multimodal model with top CJK & Southeast Asian table accuracy."},
			{ID: "qwen3.6-flash", Label: "Qwen 3.6 Flash", Tier: "fast", InputPer1M: 0.10, OutputPer1M: 0.40, ContextWindow: 1000000, Vision: true, Notes: "Ultra-fast, low-cost extraction for high-volume receipts."},
			{ID: "qwen3.7-plus", Label: "Qwen 3.7 Plus", Tier: "flagship", InputPer1M: 0.80, OutputPer1M: 2.40, ContextWindow: 1000000, Vision: true, Notes: "Flagship dense layout and multilingual document understanding."},
			{ID: "qwen4-max", Label: "Qwen 4 Max", Tier: "flagship", InputPer1M: 1.60, OutputPer1M: 6.40, ContextWindow: 1000000, Vision: true, Notes: "Top-tier complex reasoning and multi-document extraction."},
		},
	},
	{
		ID:             "zhipu",
		Name:           "Zhipu AI (GLM / Z.ai)",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.z.ai/api/paas/v4",
		DefaultModel:   "glm-4.6v-flash",
		FallbackModel:  "glm-4.6v",
		EnvKey:         "ZHIPU_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://docs.z.ai/",
		Description:    "GLM multimodal vision & reasoning models via Z.ai global endpoint (China users can set https://open.bigmodel.cn/api/paas/v4).",
		Models: []ModelSpec{
			{ID: "glm-4.6v-flash", Label: "GLM-4.6V Flash (Best Value)", Tier: "recommended", InputPer1M: 0.05, OutputPer1M: 0.20, ContextWindow: 128000, Vision: true, Notes: "Ultra-low-cost multimodal vision model for invoices, fapiao, and receipts."},
			{ID: "glm-4.6v", Label: "GLM-4.6V", Tier: "fast", InputPer1M: 0.30, OutputPer1M: 0.90, ContextWindow: 128000, Vision: true, Notes: "High-precision CJK and English table/layout vision extraction."},
			{ID: "glm-5", Label: "GLM-5", Tier: "flagship", InputPer1M: 1.00, OutputPer1M: 3.20, ContextWindow: 200000, Vision: true, Notes: "Flagship reasoning tier for dense legal and compliance documents."},
		},
	},
	{
		ID:             "moonshot",
		Name:           "Moonshot AI (Kimi)",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.moonshot.ai/v1",
		DefaultModel:   "kimi-k2.5",
		FallbackModel:  "kimi-k3",
		EnvKey:         "MOONSHOT_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://platform.moonshot.ai/docs",
		Description:    "Long-context Kimi multimodal models via Moonshot AI global API (China users can set https://api.moonshot.cn/v1).",
		Models: []ModelSpec{
			{ID: "kimi-k2.5", Label: "Kimi K2.5 Vision", Tier: "recommended", InputPer1M: 0.45, OutputPer1M: 1.80, ContextWindow: 262144, Vision: true, Notes: "Strong long-context Chinese/English contract and multi-page BOQ extraction."},
			{ID: "kimi-k3", Label: "Kimi K3", Tier: "flagship", InputPer1M: 1.20, OutputPer1M: 4.80, ContextWindow: 1000000, Vision: true, Notes: "1M-context flagship multimodal reasoning tier."},
			{ID: "kimi-k3.1-pro", Label: "Kimi K3.1 Pro", Tier: "flagship", InputPer1M: 1.50, OutputPer1M: 6.00, ContextWindow: 1000000, Vision: true, Notes: "Pro-tier multimodal reasoning for dense legal and financial schedules."},
		},
	},
	{
		ID:             "volcengine",
		Name:           "BytePlus / Volcengine Ark (Seed / Doubao)",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://ark.ap-southeast.bytepluses.com/api/v3",
		DefaultModel:   "seed-2-0-lite-260428",
		FallbackModel:  "seed-2-0-pro-260328",
		EnvKey:         "ARK_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://docs.byteplus.com/en/docs/ModelArk",
		Description:    "BytePlus ModelArk APAC endpoint for Seed 2.0/2.1 Vision models (paste your deployed Endpoint ID ep-... or model ID; China mainland Volcengine users can set https://ark.cn-beijing.volces.com/api/v3 with doubao-seed-2-0-pro).",
		Models: []ModelSpec{
			{ID: "seed-2-0-lite-260428", Label: "Seed 2.0 Lite Vision (BytePlus LTS)", Tier: "recommended", InputPer1M: 0.15, OutputPer1M: 0.60, ContextWindow: 256000, Vision: true, Notes: "High-accuracy APAC & CJK multimodal extraction with long-term support."},
			{ID: "seed-2-0-pro-260328", Label: "Seed 2.0 Pro Vision (BytePlus)", Tier: "flagship", InputPer1M: 0.60, OutputPer1M: 2.40, ContextWindow: 256000, Vision: true, Notes: "Deep reasoning multimodal tier for dense tables and complex forms."},
			{ID: "dola-seed-2-1-turbo-260628", Label: "Seed 2.1 Turbo Vision (BytePlus)", Tier: "fast", InputPer1M: 0.25, OutputPer1M: 1.00, ContextWindow: 256000, Vision: true, Notes: "Next-gen Seed 2.1 multimodal turbo model."},
			{ID: "doubao-seed-2-0-pro", Label: "Doubao Seed 2.0 Pro (China Volcengine)", Tier: "flagship", InputPer1M: 0.60, OutputPer1M: 2.40, ContextWindow: 256000, Vision: true, Notes: "Use with China mainland endpoint https://ark.cn-beijing.volces.com/api/v3."},
		},
	},
	{
		ID:             "minimax",
		Name:           "MiniMax",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.minimax.io/v1",
		DefaultModel:   "MiniMax-M3.1-Flash",
		FallbackModel:  "MiniMax-M4",
		EnvKey:         "MINIMAX_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://platform.minimax.io/docs",
		Description:    "Native 1M-context multimodal vision & reasoning models via MiniMax OpenAI-compatible API (China users can set https://api.minimaxi.com/v1).",
		Models: []ModelSpec{
			{ID: "MiniMax-M3.1-Flash", Label: "MiniMax M3.1 Flash (Best Value)", Tier: "recommended", InputPer1M: 0.15, OutputPer1M: 0.60, ContextWindow: 1000000, Vision: true, Notes: "1M-context multimodal model with tunable reasoning depth for high-volume extraction."},
			{ID: "MiniMax-M4", Label: "MiniMax M4", Tier: "flagship", InputPer1M: 0.80, OutputPer1M: 3.20, ContextWindow: 1000000, Vision: true, Notes: "Flagship 1M-context multimodal reasoning model."},
			{ID: "MiniMax-M3", Label: "MiniMax M3", Tier: "fast", InputPer1M: 0.30, OutputPer1M: 1.20, ContextWindow: 1000000, Vision: true},
		},
	},
	{
		ID:             "cohere",
		Name:           "Cohere",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.cohere.ai/compatibility/v1",
		DefaultModel:   "command-a-plus-05-2026",
		FallbackModel:  "command-a-vision-07-2025",
		EnvKey:         "COHERE_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://docs.cohere.com/docs/compatibility-api",
		Description:    "Enterprise multilingual document & vision models via Cohere OpenAI-compatible Compatibility API.",
		Models: []ModelSpec{
			{ID: "command-a-plus-05-2026", Label: "Command A Plus (Multimodal)", Tier: "recommended", InputPer1M: 2.50, OutputPer1M: 10.00, ContextWindow: 256000, Vision: true, Notes: "Enterprise multilingual text & vision model via Cohere Compatibility API."},
			{ID: "command-a-vision-07-2025", Label: "Command A Vision", Tier: "fast", InputPer1M: 2.50, OutputPer1M: 10.00, ContextWindow: 128000, Vision: true, Notes: "Dedicated enterprise document, chart, and OCR vision specialist."},
		},
	},
	{
		ID:             "deepseek",
		Name:           "DeepSeek",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.deepseek.com/v1",
		DefaultModel:   "deepseek-flash",
		FallbackModel:  "deepseek-v4-pro",
		EnvKey:         "DEEPSEEK_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://api-docs.deepseek.com/",
		Description:    "Ultra-low-cost structured JSON extraction for digital text PDFs, Office docs, emails, and OCR pipelines.",
		Models: []ModelSpec{
			{ID: "deepseek-flash", Label: "DeepSeek Flash", Tier: "recommended", InputPer1M: 0.14, OutputPer1M: 0.42, ContextWindow: 128000, Vision: false, Notes: "Primary high-speed, ultra-low-cost tier for selectable-text PDFs, Office docs, emails, and structured JSON extraction."},
			{ID: "deepseek-v4-pro", Label: "DeepSeek V4 Pro", Tier: "flagship", InputPer1M: 0.55, OutputPer1M: 2.19, ContextWindow: 128000, Vision: false, Notes: "Flagship reasoning fallback tier for complex tax, compliance, and contract clauses."},
		},
	},
	{
		ID:             "xai",
		Name:           "xAI Grok",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.x.ai/v1",
		DefaultModel:   "grok-4-fast",
		FallbackModel:  "grok-4",
		EnvKey:         "XAI_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://docs.x.ai/docs/models",
		Description:    "xAI Grok multimodal vision models via OpenAI-compatible Chat Completions.",
		Models: []ModelSpec{
			{ID: "grok-4-fast", Label: "Grok 4 Fast", Tier: "recommended", InputPer1M: 0.20, OutputPer1M: 0.50, ContextWindow: 256000, Vision: true, Notes: "Fast, low-cost vision & structured extraction."},
			{ID: "grok-4", Label: "Grok 4", Tier: "flagship", InputPer1M: 3.00, OutputPer1M: 15.00, ContextWindow: 256000, Vision: true, Notes: "Flagship reasoning and dense visual understanding."},
			{ID: "grok-4.7", Label: "Grok 4.7", Tier: "flagship", InputPer1M: 3.00, OutputPer1M: 15.00, ContextWindow: 256000, Vision: true, Notes: "Latest xAI flagship reasoning and multimodal model."},
		},
	},
	{
		ID:             "groq",
		Name:           "Groq Cloud",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.groq.com/openai/v1",
		DefaultModel:   "qwen/qwen3.8-27b",
		EnvKey:         "GROQ_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://console.groq.com/docs/models",
		Description:    "Sub-second LPU inference for open-weight multimodal vision models (Qwen 3.8, Llama).",
		Models: []ModelSpec{
			{ID: "qwen/qwen3.8-27b", Label: "Qwen 3.8 27B Vision (Groq)", Tier: "recommended", InputPer1M: 0.20, OutputPer1M: 0.60, ContextWindow: 131072, Vision: true, Notes: "Ultra-low-latency multimodal vision & JSON extraction on Groq LPU."},
			{ID: "meta-llama/llama-4-scout-17b-16e-instruct", Label: "Llama 4 Scout 17B Vision (Legacy)", Tier: "fast", InputPer1M: 0.11, OutputPer1M: 0.34, ContextWindow: 131072, Vision: true, Notes: "Optional lightweight vision tier if enabled in your Groq console."},
		},
	},
	{
		ID:             "together",
		Name:           "Together AI",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.together.ai/v1",
		DefaultModel:   "Qwen/Qwen3-VL-32B-Instruct",
		EnvKey:         "TOGETHER_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://docs.together.ai/docs/serverless-models",
		Description:    "Serverless open-weight vision models (Qwen3-VL, Kimi K3, Llama 4) with strict JSON mode.",
		Models: []ModelSpec{
			{ID: "Qwen/Qwen3-VL-32B-Instruct", Label: "Qwen3-VL 32B Instruct", Tier: "recommended", InputPer1M: 0.40, OutputPer1M: 1.20, ContextWindow: 131072, Vision: true},
			{ID: "moonshotai/Kimi-K3", Label: "Kimi K3 (Together)", Tier: "flagship", InputPer1M: 1.20, OutputPer1M: 4.80, ContextWindow: 262144, Vision: true},
			{ID: "meta-llama/Llama-4-Maverick-17B-128E-Instruct-FP8", Label: "Llama 4 Maverick FP8", Tier: "fast", InputPer1M: 0.27, OutputPer1M: 0.85, ContextWindow: 131072, Vision: true},
		},
	},
	{
		ID:             "fireworks",
		Name:           "Fireworks AI",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.fireworks.ai/inference/v1",
		DefaultModel:   "accounts/fireworks/models/qwen3-vl-32b-instruct",
		EnvKey:         "FIREWORKS_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://fireworks.ai/models",
		Description:    "High-throughput serverless open-weight vision inference (Qwen3-VL, Kimi K2.5).",
		Models: []ModelSpec{
			{ID: "accounts/fireworks/models/qwen3-vl-32b-instruct", Label: "Qwen3-VL 32B Instruct", Tier: "recommended", InputPer1M: 0.40, OutputPer1M: 1.20, ContextWindow: 131072, Vision: true},
			{ID: "accounts/fireworks/models/kimi-k2p5", Label: "Kimi K2.5 Vision (Fireworks)", Tier: "flagship", InputPer1M: 0.60, OutputPer1M: 2.40, ContextWindow: 262144, Vision: true},
			{ID: "accounts/fireworks/models/llama4-maverick-instruct-basic", Label: "Llama 4 Maverick", Tier: "fast", InputPer1M: 0.22, OutputPer1M: 0.88, ContextWindow: 131072, Vision: true},
		},
	},
	{
		ID:             "siliconflow",
		Name:           "SiliconFlow",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://api.siliconflow.com/v1",
		DefaultModel:   "Qwen/Qwen3-VL-8B-Instruct",
		FallbackModel:  "Qwen/Qwen3-VL-32B-Instruct",
		EnvKey:         "SILICONFLOW_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://docs.siliconflow.com/",
		Description:    "High-speed serverless open-weight VLM hosting (China users can set https://api.siliconflow.cn/v1).",
		Models: []ModelSpec{
			{ID: "Qwen/Qwen3-VL-8B-Instruct", Label: "Qwen3-VL 8B (Best Value)", Tier: "recommended", InputPer1M: 0.12, OutputPer1M: 0.36, ContextWindow: 131072, Vision: true},
			{ID: "Qwen/Qwen3-VL-32B-Instruct", Label: "Qwen3-VL 32B Instruct", Tier: "flagship", InputPer1M: 0.40, OutputPer1M: 1.20, ContextWindow: 131072, Vision: true},
			{ID: "deepseek-ai/DeepSeek-V3.2", Label: "DeepSeek V3.2 (Text/Office)", Tier: "fast", InputPer1M: 0.27, OutputPer1M: 1.10, ContextWindow: 128000, Vision: false},
		},
	},
	{
		ID:             "nvidia",
		Name:           "NVIDIA NIM",
		Protocol:       "openai_compat",
		Category:       "cloud",
		DefaultBaseURL: "https://integrate.api.nvidia.com/v1",
		DefaultModel:   "nvidia/nemotron-3.5-super-vl-120b-a12b",
		FallbackModel:  "mistralai/mistral-large-4-1t-a52b",
		EnvKey:         "NVIDIA_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://build.nvidia.com/models",
		Description:    "GPU-optimized NVIDIA NIM cloud and self-hosted enterprise microservices with Nemotron 3.5 VL and Mistral Large 4.",
		Models: []ModelSpec{
			{ID: "nvidia/nemotron-3.5-super-vl-120b-a12b", Label: "Nemotron 3.5 Super VL 120B (NIM)", Tier: "recommended", InputPer1M: 0.40, OutputPer1M: 1.20, ContextWindow: 131072, Vision: true, Notes: "Live NVIDIA NIM multimodal vision-language MoE for invoices, tables, and dense scans."},
			{ID: "nvidia/nemotron-3-nano-omni-30b-a3b-reasoning", Label: "Nemotron 3 Nano Omni 30B (NIM)", Tier: "fast", InputPer1M: 0.15, OutputPer1M: 0.45, ContextWindow: 131072, Vision: true},
			{ID: "mistralai/mistral-large-4-1t-a52b", Label: "Mistral Large 4 1T (NIM)", Tier: "flagship", InputPer1M: 2.00, OutputPer1M: 6.00, ContextWindow: 262144, Vision: true},
			{ID: "google/gemma-3-12b-it", Label: "Gemma 3 12B (NIM)", Tier: "fast", InputPer1M: 0.10, OutputPer1M: 0.30, ContextWindow: 131072, Vision: true},
		},
	},
	{
		ID:             "ollama",
		Name:           "Ollama (Local)",
		Protocol:       "openai_compat",
		Category:       "local",
		DefaultBaseURL: "http://127.0.0.1:11434/v1",
		DefaultModel:   "qwen3-vl:8b-instruct",
		FallbackModel:  "gemma4:12b",
		RequiresAPIKey: false,
		LocalOnlySafe:  true,
		NativePDF:      false,
		DocsURL:        "https://ollama.com/search?c=vision",
		Description:    "100% private air-gapped local vision models ($0.00/doc, compatible with compliance.local_only: true).",
		Models: []ModelSpec{
			{ID: "qwen3-vl:8b-instruct", Label: "Qwen3-VL 8B Instruct", Tier: "recommended", InputPer1M: 0, OutputPer1M: 0, Vision: true, Notes: "Fast non-thinking multilingual document & invoice VLM for 16GB+ VRAM / Apple Silicon."},
			{ID: "qwen3-vl:4b-instruct", Label: "Qwen3-VL 4B Instruct (Compact)", Tier: "fast", InputPer1M: 0, OutputPer1M: 0, Vision: true, Notes: "Compact 3.3GB fast non-thinking vision model verified live on Apple M4 16GB."},
			{ID: "gemma4:12b", Label: "Google Gemma 4 12B", Tier: "local", InputPer1M: 0, OutputPer1M: 0, Vision: true, Notes: "Native multimodal open-weight architecture with strong VRAM efficiency."},
			{ID: "glm-ocr", Label: "GLM-OCR", Tier: "ocr", InputPer1M: 0, OutputPer1M: 0, Vision: true, Notes: "Lightweight dedicated document OCR & layout specialist."},
			{ID: "qwen3.8:27b", Label: "Qwen 3.8 27B", Tier: "flagship", InputPer1M: 0, OutputPer1M: 0, Vision: true, Notes: "Workstation-grade local vision accuracy (24GB+ VRAM / unified memory)."},
			{ID: "minicpm-v:8b", Label: "MiniCPM-V 8B", Tier: "ocr", InputPer1M: 0, OutputPer1M: 0, Vision: true, Notes: "Strong compact multilingual OCR & receipt vision model for edge laptops."},
		},
	},
	{
		ID:             "lmstudio",
		Name:           "LM Studio (Local)",
		Protocol:       "openai_compat",
		Category:       "local",
		DefaultBaseURL: "http://127.0.0.1:1234/v1",
		DefaultModel:   "qwen3-vl-8b",
		RequiresAPIKey: false,
		LocalOnlySafe:  true,
		NativePDF:      false,
		DocsURL:        "https://lmstudio.ai/docs/api/openai-api",
		Description:    "Local desktop OpenAI-compatible server ($0.00/doc, compatible with compliance.local_only: true).",
		Models: []ModelSpec{
			{ID: "qwen3-vl-8b", Label: "Qwen3-VL 8B", Tier: "recommended", InputPer1M: 0, OutputPer1M: 0, Vision: true},
			{ID: "gemma-4-12b-it", Label: "Gemma 4 12B IT", Tier: "local", InputPer1M: 0, OutputPer1M: 0, Vision: true},
		},
	},
	{
		ID:             "vllm",
		Name:           "vLLM / SGLang (Self-Hosted)",
		Protocol:       "openai_compat",
		Category:       "local",
		DefaultBaseURL: "http://127.0.0.1:8000/v1",
		DefaultModel:   "Qwen/Qwen3-VL-8B-Instruct",
		RequiresAPIKey: false,
		LocalOnlySafe:  true,
		NativePDF:      false,
		DocsURL:        "https://docs.vllm.ai/en/latest/serving/openai_compatible_server.html",
		Description:    "High-throughput self-hosted GPU cluster serving OpenAI-compatible vision endpoints.",
		Models: []ModelSpec{
			{ID: "Qwen/Qwen3-VL-8B-Instruct", Label: "Qwen3-VL 8B Instruct", Tier: "recommended", InputPer1M: 0, OutputPer1M: 0, Vision: true},
			{ID: "google/gemma-4-12b-it", Label: "Gemma 4 12B IT", Tier: "local", InputPer1M: 0, OutputPer1M: 0, Vision: true},
		},
	},
	{
		ID:             "llamacpp",
		Name:           "llama.cpp Server (Local)",
		Protocol:       "openai_compat",
		Category:       "local",
		DefaultBaseURL: "http://127.0.0.1:8080/v1",
		DefaultModel:   "qwen3-vl-8b-q4_k_m",
		RequiresAPIKey: false,
		LocalOnlySafe:  true,
		NativePDF:      false,
		DocsURL:        "https://github.com/ggml-org/llama.cpp/tree/master/tools/server",
		Description:    "Ultra-lightweight C++/Metal/CUDA local OpenAI-compatible server ($0.00/doc, compatible with compliance.local_only: true).",
		Models: []ModelSpec{
			{ID: "qwen3-vl-8b-q4_k_m", Label: "Qwen3-VL 8B GGUF", Tier: "recommended", InputPer1M: 0, OutputPer1M: 0, Vision: true},
			{ID: "gemma-4-12b-it-q4_k_m", Label: "Gemma 4 12B GGUF", Tier: "local", InputPer1M: 0, OutputPer1M: 0, Vision: true},
		},
	},
	{
		ID:             "huggingface",
		Name:           "Hugging Face Inference Providers",
		Protocol:       "openai_compat",
		Category:       "gateway",
		DefaultBaseURL: "https://router.huggingface.co/v1",
		DefaultModel:   "Qwen/Qwen4-35B-A3B",
		FallbackModel:  "Qwen/Qwen3.8-27B",
		EnvKey:         "HF_TOKEN",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		DocsURL:        "https://huggingface.co/docs/inference-providers/index",
		Description:    "Zero-markup multi-provider router for 100+ open-weight VLMs on the Hub (append :fastest or :cheapest to any model ID).",
		Models: []ModelSpec{
			{ID: "Qwen/Qwen4-35B-A3B", Label: "Qwen4 35B-A3B Vision (HF Router)", Tier: "recommended", InputPer1M: 0.25, OutputPer1M: 0.90, ContextWindow: 262144, Vision: true, Notes: "Live multimodal open-weight MoE via Hugging Face Inference Providers."},
			{ID: "google/gemma-4-26B-A4B-it", Label: "Gemma 4 26B-A4B Vision (HF Router)", Tier: "fast", InputPer1M: 0.15, OutputPer1M: 0.50, ContextWindow: 131072, Vision: true},
			{ID: "Qwen/Qwen3.8-27B", Label: "Qwen 3.8 27B Vision (HF Router)", Tier: "flagship", InputPer1M: 0.30, OutputPer1M: 1.00, ContextWindow: 131072, Vision: true},
			{ID: "MiniMaxAI/MiniMax-M3.1-Flash", Label: "MiniMax M3.1 Flash (HF Router)", Tier: "fast", InputPer1M: 0.15, OutputPer1M: 0.60, ContextWindow: 1000000, Vision: true},
		},
	},
	{
		ID:             "litellm",
		Name:           "LiteLLM Proxy (Bedrock / Vertex / Multi-Cloud)",
		Protocol:       "openai_compat",
		Category:       "gateway",
		DefaultBaseURL: "http://127.0.0.1:4000/v1",
		DefaultModel:   "bedrock/anthropic.claude-haiku-5-5",
		FallbackModel:  "bedrock/anthropic.claude-sonnet-5-5",
		EnvKey:         "LITELLM_API_KEY",
		RequiresAPIKey: false,
		LocalOnlySafe:  true,
		NativePDF:      false,
		DocsURL:        "https://docs.litellm.ai/docs/proxy/quick_start",
		Description:    "Self-hosted enterprise proxy bridging AWS Bedrock, Google Cloud Vertex AI, Azure, and internal VPC models.",
		Models: []ModelSpec{
			{ID: "bedrock/anthropic.claude-haiku-5-5", Label: "AWS Bedrock Claude Haiku 5.5", Tier: "recommended", InputPer1M: 0.80, OutputPer1M: 4.00, ContextWindow: 200000, Vision: true},
			{ID: "bedrock/anthropic.claude-sonnet-5-5", Label: "AWS Bedrock Claude Sonnet 5.5", Tier: "flagship", InputPer1M: 3.00, OutputPer1M: 15.00, ContextWindow: 200000, Vision: true},
			{ID: "vertex_ai/gemini-3.5-flash-lite", Label: "GCP Vertex AI Gemini 3.5 Flash-Lite", Tier: "fast", InputPer1M: 0.30, OutputPer1M: 2.50, ContextWindow: 1048576, Vision: true},
			{ID: "vertex_ai/gemini-3.8-flash", Label: "GCP Vertex AI Gemini 3.8 Flash", Tier: "recommended", InputPer1M: 0.75, OutputPer1M: 3.75, ContextWindow: 1048576, Vision: true},
		},
	},
	{
		ID:             "openai_compat",
		Name:           "Custom OpenAI-Compatible",
		Protocol:       "openai_compat",
		Category:       "gateway",
		DefaultBaseURL: "https://api.openai.com/v1",
		DefaultModel:   "gpt-6-luna",
		EnvKey:         "TAPIS_API_KEY",
		RequiresAPIKey: true,
		LocalOnlySafe:  false,
		NativePDF:      false,
		Description:    "Connect any OpenAI-compatible endpoint (Azure AI Foundry, Vertex AI OpenAI endpoint, LiteLLM Proxy, Bedrock Gateway).",
		Models: []ModelSpec{
			{ID: "gpt-6-luna", Label: "Custom / Default Model", Tier: "recommended", InputPer1M: 0.15, OutputPer1M: 0.60, Vision: true, Notes: "Set any model ID supported by your custom endpoint or click Fetch Live Models."},
		},
	},
	{
		ID:             "demo",
		Name:           "Built-in Demo (No Key)",
		Protocol:       "demo",
		Category:       "builtin",
		DefaultModel:   "tapis-demo-v1",
		RequiresAPIKey: false,
		LocalOnlySafe:  true,
		NativePDF:      true,
		Description:    "Zero-key deterministic local extractor for instant trials, sandboxes, and CI fixtures.",
		Models: []ModelSpec{
			{ID: "tapis-demo-v1", Label: "Tapis Demo Extractor", Tier: "local", InputPer1M: 0, OutputPer1M: 0, NativePDF: true, Vision: true},
		},
	},
}

// Catalog returns a defensive copy of all built-in LLM/VLM providers and curated models.
func Catalog() []ProviderSpec {
	out := make([]ProviderSpec, len(providerCatalog))
	for i, p := range providerCatalog {
		cp := p
		cp.Models = append([]ModelSpec(nil), p.Models...)
		out[i] = cp
	}
	return out
}

// CanonicalProviderID resolves aliases (e.g. "qwen" -> "dashscope", "claude" -> "anthropic").
func CanonicalProviderID(id string) string {
	key := strings.ToLower(strings.TrimSpace(id))
	if key == "" || key == "auto" {
		return key
	}
	if canon, ok := providerAliases[key]; ok {
		return canon
	}
	return key
}

// LookupProvider finds a ProviderSpec by canonical ID or alias.
func LookupProvider(id string) (ProviderSpec, bool) {
	canon := CanonicalProviderID(id)
	for _, p := range providerCatalog {
		if p.ID == canon {
			cp := p
			cp.Models = append([]ModelSpec(nil), p.Models...)
			return cp, true
		}
	}
	return ProviderSpec{}, false
}

// IsSupportedProvider returns true for "auto" and every provider ID / alias in the catalog.
func IsSupportedProvider(id string) bool {
	canon := CanonicalProviderID(id)
	if canon == "auto" {
		return true
	}
	_, ok := LookupProvider(canon)
	return ok
}

// LookupModelPricing returns curated USD per-1M token input/output rates if the model ID matches the catalog.
func LookupModelPricing(modelID string) (inPerM, outPerM float64, ok bool) {
	target := strings.ToLower(strings.TrimSpace(modelID))
	if target == "" {
		return 0, 0, false
	}
	for _, p := range providerCatalog {
		for _, m := range p.Models {
			if strings.EqualFold(m.ID, target) {
				return m.InputPer1M, m.OutputPer1M, true
			}
		}
	}
	return 0, 0, false
}

// LiveModel represents a model dynamically discovered from a provider's live /models endpoint.
type LiveModel struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
}

// FetchLiveModels queries the provider's live /models API so operators can discover newly launched
// models immediately without waiting for a Tapis release. Uses netguard.SafeHTTPClient by default.
func FetchLiveModels(ctx context.Context, providerID, baseURL, apiKey string, client *http.Client) ([]LiveModel, error) {
	spec, ok := LookupProvider(providerID)
	if !ok {
		spec = ProviderSpec{ID: "openai_compat", Protocol: "openai_compat", DefaultBaseURL: "https://api.openai.com/v1"}
	}
	if spec.Protocol == "demo" {
		return []LiveModel{{ID: "tapis-demo-v1", DisplayName: "Tapis Demo Extractor"}}, nil
	}

	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = strings.TrimRight(spec.DefaultBaseURL, "/")
	}
	if base == "" {
		return nil, fmt.Errorf("base URL is required for provider %q", spec.ID)
	}

	httpClient := client
	if httpClient == nil {
		httpClient = netguard.SafeHTTPClient(15 * time.Second)
	}

	var endpoint string
	switch spec.Protocol {
	case "gemini":
		endpoint = base + "/models"
	case "anthropic":
		endpoint = strings.TrimSuffix(base, "/v1") + "/v1/models"
	default:
		endpoint = base + "/models"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build live models request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	key := strings.TrimSpace(apiKey)
	switch spec.Protocol {
	case "gemini":
		if key != "" {
			req.Header.Set("x-goog-api-key", key)
		}
	case "anthropic":
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
		req.Header.Set("anthropic-version", "2023-06-01")
	default:
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
			if strings.Contains(strings.ToLower(endpoint), ".azure.com") {
				req.Header.Set("api-key", key)
			}
		}
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, sanitizeSecretError(fmt.Errorf("fetch live models from %s: %w", spec.Name, err), key)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, sanitizeSecretError(fmt.Errorf("read live models response: %w", err), key)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(raw))
		if len(snippet) > 256 {
			snippet = snippet[:256] + "..."
		}
		return nil, sanitizeSecretError(fmt.Errorf("%s /models returned HTTP %d: %s", spec.ID, resp.StatusCode, snippet), key)
	}

	var out []LiveModel
	switch spec.Protocol {
	case "gemini":
		var parsed struct {
			Models []struct {
				Name                       string   `json:"name"`
				DisplayName                string   `json:"displayName"`
				SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
			} `json:"models"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("decode gemini models: %w", err)
		}
		for _, m := range parsed.Models {
			if len(m.SupportedGenerationMethods) > 0 && !containsString(m.SupportedGenerationMethods, "generateContent") {
				continue
			}
			id := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
			if id == "" {
				continue
			}
			out = append(out, LiveModel{ID: id, DisplayName: strings.TrimSpace(m.DisplayName)})
		}
	default: // anthropic & openai_compat share { "data": [ { "id": ..., "display_name": ... } ] }
		var parsed struct {
			Data []struct {
				ID          string `json:"id"`
				DisplayName string `json:"display_name"`
				Name        string `json:"name"`
			} `json:"data"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("decode %s models: %w", spec.ID, err)
		}
		if len(parsed.Data) == 0 && strings.TrimSpace(parsed.Message) != "" {
			return nil, sanitizeSecretError(fmt.Errorf("%s /models error: %s", spec.ID, strings.TrimSpace(parsed.Message)), key)
		}
		for _, m := range parsed.Data {
			id := strings.TrimSpace(m.ID)
			if id == "" {
				continue
			}
			label := strings.TrimSpace(m.DisplayName)
			if label == "" {
				label = strings.TrimSpace(m.Name)
			}
			out = append(out, LiveModel{ID: id, DisplayName: label})
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if strings.EqualFold(strings.TrimSpace(s), target) {
			return true
		}
	}
	return false
}
