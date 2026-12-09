# LLM & Vision Model Providers Catalog

Tapis is **100% model-independent (BYOK)**. You can switch between native cloud multimodal APIs, OpenAI-compatible gateways, and `$0.00` air-gapped local vision models without changing a single validation rule, database sink, or Studio review screen.

Inspect the live catalog directly from the CLI or API:

```bash
# Tabular catalog of all 28 built-in providers
tapis providers

# Filter by category (cloud | gateway | local | builtin) or dump full JSON
tapis providers --category local
tapis providers --json

# Or query over REST (used automatically by Tapis Studio Settings & Accuracy Benchmark)
curl http://127.0.0.1:8080/api/v1/providers
```

---

## Complete Provider Catalog (28 Built-in Presets)

| Provider ID | Display Name | Protocol | Default Base URL | Default Model | Env Key | Native PDF | `local_only` Safe |
| :--- | :--- | :--- | :--- | :--- | :--- | :---: | :---: |
| `gemini` | Google Gemini | `gemini` | `https://generativelanguage.googleapis.com/v1beta` | `gemini-3.5-flash-lite` | `GEMINI_API_KEY` | Yes | No |
| `anthropic` | Anthropic Claude | `anthropic` | `https://api.anthropic.com` | `claude-haiku-5-5` | `ANTHROPIC_API_KEY` | Yes | No |
| `openai` | OpenAI | `openai_compat` | `https://api.openai.com/v1` | `gpt-6-luna` | `OPENAI_API_KEY` | Via `pdftoppm` / text | No |
| `azure` (`foundry`) | Azure OpenAI / AI Foundry | `openai_compat` | `https://<your-resource>.openai.azure.com/openai/v1` | `gpt-6-luna` | `AZURE_OPENAI_API_KEY` | Via `pdftoppm` / text | No |
| `openrouter` | OpenRouter | `openai_compat` | `https://openrouter.ai/api/v1` | `google/gemini-3.8-flash` | `OPENROUTER_API_KEY` | Via `pdftoppm` / text | No |
| `meta` (`muse`) | Meta AI (Muse) | `openai_compat` | `https://api.meta.ai/v1` | `muse-ember-1.1` | `META_API_KEY` | Via `pdftoppm` / text | No |
| `mistral` | Mistral AI | `openai_compat` | `https://api.mistral.ai/v1` | `mistral-small-latest` | `MISTRAL_API_KEY` | Via `pdftoppm` / text | No |
| `dashscope` (`qwen`) | Alibaba Qwen (DashScope) | `openai_compat` | `https://dashscope-intl.aliyuncs.com/compatible-mode/v1` | `qwen3.6-plus` | `DASHSCOPE_API_KEY` | Via `pdftoppm` / text | No |
| `zhipu` (`glm`, `zai`) | Zhipu AI (GLM / Z.ai) | `openai_compat` | `https://api.z.ai/api/paas/v4` | `glm-4.6v-flash` | `ZHIPU_API_KEY` | Via `pdftoppm` / text | No |
| `moonshot` (`kimi`) | Moonshot AI (Kimi) | `openai_compat` | `https://api.moonshot.ai/v1` | `kimi-k2.5` | `MOONSHOT_API_KEY` | Via `pdftoppm` / text | No |
| `volcengine` (`doubao`, `ark`) | BytePlus / Volcengine Ark | `openai_compat` | `https://ark.ap-southeast.bytepluses.com/api/v3` | `seed-2-0-lite-260428` | `ARK_API_KEY` | Via `pdftoppm` / text | No |
| `minimax` | MiniMax | `openai_compat` | `https://api.minimax.io/v1` | `MiniMax-M3.1-Flash` | `MINIMAX_API_KEY` | Via `pdftoppm` / text | No |
| `cohere` | Cohere | `openai_compat` | `https://api.cohere.ai/compatibility/v1` | `command-a-plus-05-2026` | `COHERE_API_KEY` | Via `pdftoppm` / text | No |
| `deepseek` | DeepSeek | `openai_compat` | `https://api.deepseek.com/v1` | `deepseek-flash` | `DEEPSEEK_API_KEY` | Selectable PDF / Office | No |
| `xai` (`grok`) | xAI Grok | `openai_compat` | `https://api.x.ai/v1` | `grok-4-fast` | `XAI_API_KEY` | Via `pdftoppm` / text | No |
| `groq` | Groq Cloud | `openai_compat` | `https://api.groq.com/openai/v1` | `qwen/qwen3.8-27b` | `GROQ_API_KEY` | Via `pdftoppm` / text | No |
| `siliconflow` | SiliconFlow | `openai_compat` | `https://api.siliconflow.com/v1` | `Qwen/Qwen3-VL-8B-Instruct` | `SILICONFLOW_API_KEY` | Via `pdftoppm` / text | No |
| `together` | Together AI | `openai_compat` | `https://api.together.ai/v1` | `Qwen/Qwen3-VL-32B-Instruct` | `TOGETHER_API_KEY` | Via `pdftoppm` / text | No |
| `fireworks` | Fireworks AI | `openai_compat` | `https://api.fireworks.ai/inference/v1` | `accounts/fireworks/models/qwen3-vl-32b-instruct` | `FIREWORKS_API_KEY` | Via `pdftoppm` / text | No |
| `nvidia` (`nim`) | NVIDIA NIM | `openai_compat` | `https://integrate.api.nvidia.com/v1` | `nvidia/nemotron-3.5-super-vl-120b-a12b` | `NVIDIA_API_KEY` | Via `pdftoppm` / text | No |
| `huggingface` (`hf`) | Hugging Face Inference Providers | `openai_compat` | `https://router.huggingface.co/v1` | `Qwen/Qwen4-35B-A3B` | `HF_TOKEN` | Via `pdftoppm` / text | No |
| `litellm` | LiteLLM Proxy (Bedrock / Vertex) | `openai_compat` | `http://127.0.0.1:4000/v1` | `bedrock/anthropic.claude-haiku-5-5` | `LITELLM_API_KEY` | Via `pdftoppm` / text | **Yes (Loopback)** |
| `ollama` | Ollama (Local) | `openai_compat` | `http://127.0.0.1:11434/v1` | `qwen3-vl:8b-instruct` | None | Via `pdftoppm` / text | **Yes (`$0`)** |
| `lmstudio` | LM Studio (Local) | `openai_compat` | `http://127.0.0.1:1234/v1` | `qwen3-vl-8b` | None | Via `pdftoppm` / text | **Yes (`$0`)** |
| `vllm` (`sglang`) | vLLM / SGLang | `openai_compat` | `http://127.0.0.1:8000/v1` | `Qwen/Qwen3-VL-8B-Instruct` | None | Via `pdftoppm` / text | **Yes (`$0`)** |
| `llamacpp` (`llama-server`) | llama.cpp Server (Local) | `openai_compat` | `http://127.0.0.1:8080/v1` | `qwen3-vl-8b-q4_k_m` | None | Via `pdftoppm` / text | **Yes (`$0`)** |
| `openai_compat` | Custom OpenAI-Compatible | `openai_compat` | Custom `TAPIS_API_BASE` | Custom `TAPIS_MODEL` | `TAPIS_API_KEY` | Via `pdftoppm` / text | Loopback only |
| `demo` | Built-in Demo | `demo` | None (in-process) | `tapis-demo-v1` | None | Yes | **Yes (`$0`)** |

---

## Curated Reference Models, Effort Control & Two-Tier Cost Escalation

Tapis never locks you into a model allowlist: **you own the API bill, so any model ID you specify in Studio Settings, `TAPIS_MODEL` / `TAPIS_FALLBACK_MODEL`, or pipeline YAML is forwarded verbatim to your provider endpoint.** All 28 embedded templates default to `provider: auto` with no hardcoded model names so they immediately honor your chosen provider and model.

- **Optional Reasoning / Thinking Effort (`reasoning_effort`, `fallback_reasoning_effort`)**: Defaults to `auto` (provider default). Set `none`, `minimal`, `low`, `medium`, `high`, or `xhigh` in Studio Settings, `.env` (`TAPIS_REASONING_EFFORT` / `TAPIS_FALLBACK_REASONING_EFFORT`), or pipeline YAML. Tapis translates it automatically across OpenAI-compatible `reasoning_effort`, Gemini `thinkingConfig` (`thinkingLevel` / `thinkingBudget: 0`), and Anthropic `output_config.effort` + adaptive thinking (or legacy `thinking.budget_tokens` on Claude 4.5 / 3.7), and auto-strips the field if a custom or legacy model rejects it.
- **Single-Pass Budget Control (`fallback_model: none`)**: Escalate failed extractions to a stronger `fallback_model` (optionally with a higher `fallback_reasoning_effort`), leave `fallback_model` blank to self-correct once on the same model, or set `fallback_model: none` (`off`) to disable automatic second-pass API calls completely.

### Google Gemini (`provider: gemini`)
- `gemini-3.5-flash-lite` (fast, ultra-low-cost native-PDF workhorse, Free Tier eligible: `$0.30 / $2.50` per 1M tokens)
- `gemini-3.8-flash` (high-intelligence Flash with `low`/`medium`/`high` thinking levels: `$0.75 / $3.75` per 1M tokens)
- `gemini-3.6-flash` (stable previous-increment Flash, Free Tier eligible)
- `gemini-4-hydrogen` (next-gen Gemini 4 balanced tier, Free Tier eligible: `$1.50 / $7.50` per 1M tokens)
- `gemini-4-neon` / `gemini-4-carbon` (Gemini 4 flagship reasoning tiers for dense contracts & compliance packets, Paid Tier: `$3 / $15` and `$4 / $20` per 1M tokens)
- Any other live Google AI Studio model (such as `gemma-4-*` or fine-tuned models) can also be typed directly.

### Anthropic Claude (`provider: anthropic`)
- `claude-haiku-5-5` (fast, ultra-low-cost 1M-context high-volume tier: `$0.10 / $0.50` per 1M tokens)
- `claude-sonnet-5-5` (recommended balanced 1M-context daily document & table workhorse: `$2.00 / $10.00` per 1M tokens)
- `claude-opus-5-5` (flagship 1M-context always-on adaptive thinking tier for dense legal & compliance packets: `$4.00 / $20.00` per 1M tokens)
- `claude-fable-5-2` (maximum reasoning depth 1M-context model: `$8.00 / $40.00` per 1M tokens)
- Note: On Claude 5.x / 4.7+ adaptive thinking models, Tapis automatically omits `temperature=0` and translates `reasoning_effort` into `output_config.effort` + `thinking: {type: "adaptive"}` (while preserving legacy `budget_tokens` for Claude 4.5 / 3.7).

### OpenAI (`provider: openai`)
- `gpt-6-luna` (recommended best-value default for high-volume invoices, receipts, and vision extraction; live-verified 100% golden accuracy at ~$0.0003-$0.0004/doc)
- `gpt-6.1-terra` (fast mid-tier escalation for complex multi-column tables)
- `gpt-6.2-sol` (balanced everyday multimodal workhorse)
- `gpt-6.2-astra` (flagship visual reasoning)
- `gpt-4.1` / `gpt-4.1-mini` (1M context legacy-compatible vision)
- Note: Tapis automatically omits `temperature=0` on OpenAI GPT-5/GPT-6/o3/o4, Qwen3/Qwen4, Kimi K2/K3, GLM-5, and MiniMax reasoning/strict-range models, and auto-retries without `temperature`, `reasoning_effort`, or `response_format` if any OpenAI-compatible provider rejects them with HTTP 400/422.

### Enterprise Clouds, European/APAC & Local Open-Weight Models
- **Azure OpenAI / AI Foundry (`provider: azure`)**: Enterprise regional deployments (`gpt-6-luna`, `gpt-6.1-terra`, `gpt-4.1`); Tapis sends both `api-key` and `Authorization: Bearer` headers automatically on `*.azure.com` endpoints.
- **AWS Bedrock & Google Vertex AI (`provider: litellm`)**: Connect via a self-hosted LiteLLM Proxy (`http://127.0.0.1:4000/v1`) for multi-cloud IAM governance.
- **Mistral AI (`provider: mistral`)**: `mistral-small-latest` (Apache-2.0 hybrid MoE vision), `mistral-large-latest` (1M context), `ministral-8b-latest`
- **Meta AI (`provider: meta`)**: `muse-ember-1.1` (1M context, flat long-context pricing `$0.07 / $0.35` per 1M tokens, live-verified on PDF & PNG vision with native `reasoning_effort`), `muse-spark-1.3`, `muse-wonder-1.0`
- **Cohere (`provider: cohere`)**: `command-a-plus-05-2026`, `command-a-vision-07-2025` (multilingual enterprise document & vision API)
- **xAI Grok (`provider: xai`)**: `grok-4-fast`, `grok-4`, `grok-4.7`
- **Serverless Open-Weight Inference & Routers**: **Hugging Face Inference Providers** (`huggingface` / `hf`: `https://router.huggingface.co/v1`, `Qwen/Qwen4-35B-A3B`, `google/gemma-4-26B-A4B-it`, `:fastest`/`:cheapest` routing), **Groq Cloud** (`groq`: `qwen/qwen3.8-27b`), **Together AI** (`together`: `https://api.together.ai/v1`, `Qwen/Qwen3-VL-32B-Instruct`, `moonshotai/Kimi-K3`), **Fireworks AI** (`fireworks`: `accounts/fireworks/models/qwen3-vl-32b-instruct`, `accounts/fireworks/models/kimi-k2p5`), **SiliconFlow** (`siliconflow`), and **NVIDIA NIM** (`nvidia` / `nim`: `nvidia/nemotron-3.5-super-vl-120b-a12b`, `nvidia/nemotron-3-nano-omni-30b-a3b-reasoning`, `mistralai/mistral-large-4-1t-a52b`).
- **APAC & CJK Vision Specialists**: **Alibaba Qwen / DashScope** (`dashscope` / `qwen`: `qwen3.6-plus`, `qwen3.7-plus`, `qwen4-max`), **Zhipu AI** (`zhipu` / `glm`: `glm-4.6v-flash`, `glm-4.6v`, `glm-5`), **Moonshot AI** (`moonshot` / `kimi`: `kimi-k2.5`, `kimi-k3`, `kimi-k3.1-pro`, automatic fixed-temperature compliance), **MiniMax** (`minimax`: `MiniMax-M3.1-Flash`, `MiniMax-M4`, `MiniMax-M3`, 1M-context multimodal), and **BytePlus / Volcengine Ark** (`volcengine` / `doubao`: `seed-2-0-lite-260428`, `seed-2-0-pro-260328`, `dola-seed-2-1-turbo-260628`, `doubao-seed-2-0-pro`, plus deployed `ep-...` Endpoint IDs).
- **Local Air-Gapped (`provider: ollama` / `lmstudio` / `vllm` / `llamacpp`)**: `qwen3-vl:8b-instruct`, `qwen3-vl:4b-instruct` (live-verified on Apple M4 16GB), `gemma4:12b`, `glm-ocr`, `minicpm-v:8b`, `qwen3.8:27b` (`$0.00/doc`, automatic 180s loopback timeout, works with `compliance.local_only: true`).

---

## Live Model Discovery (Never Blocked by Stale Catalogs)

AI vendors launch and retire models frequently. You can always type **any** model string in YAML (`extractor.model`) or Studio Settings, or query your provider's live `/models` endpoint directly:

- **In Tapis Studio**: Open **AI Models & Settings**, pick your provider, and click **Fetch Live Models**.
- **Via REST API** (admin):
  ```bash
  curl -X POST http://127.0.0.1:8080/api/v1/settings/models \
    -H "Content-Type: application/json" \
    -d '{"provider":"gemini"}'
  ```
- Outbound discovery calls pass through `internal/netguard` (`SafeHTTPClient`) and respect `compliance.local_only` when all registered pipelines are air-gapped.

---

## Security Note on Provider API Keys

- Provider API keys stored through **AI Models & Settings** are encrypted at rest in SQLite with AES-256-GCM when `TAPIS_MASTER_KEY` is configured.
- `internal/pathguard` hard-denies all AI provider environment variables (`GEMINI_API_KEY`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `META_API_KEY`, `AZURE_OPENAI_API_KEY`, `OPENROUTER_API_KEY`, `MISTRAL_API_KEY`, `DASHSCOPE_API_KEY`, `ZHIPU_API_KEY`, `MOONSHOT_API_KEY`, `ARK_API_KEY`, `MINIMAX_API_KEY`, `COHERE_API_KEY`, `HF_TOKEN`, `DEEPSEEK_API_KEY`, `XAI_API_KEY`, `GROQ_API_KEY`, `SILICONFLOW_API_KEY`, `TOGETHER_API_KEY`, `FIREWORKS_API_KEY`, `NVIDIA_API_KEY`, `LITELLM_API_KEY`, `TAPIS_API_KEY`) from being referenced inside untrusted YAML `secret_env` / `headers_env` / `dsn_env` fields.
- When `extractor.provider: auto`, Tapis only checks explicitly configured Tapis credentials (`GEMINI_API_KEY`, `ANTHROPIC_API_KEY`, `TAPIS_API_KEY`, or saved Settings) so unrelated keys in your shell never incur surprise API charges unless you explicitly select that provider.
