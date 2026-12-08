# LLM & Vision Model Providers Catalog

Tapis is **100% model-independent (BYOK)**. You can switch between native cloud multimodal APIs, OpenAI-compatible gateways, and `$0.00` air-gapped local vision models without changing a single validation rule, database sink, or Studio review screen.

Inspect the live catalog directly from the CLI or API:

```bash
# Tabular catalog of all 16 built-in providers
tapis providers

# Filter by category (cloud | gateway | local | builtin) or dump full JSON
tapis providers --category local
tapis providers --json

# Or query over REST (used automatically by Tapis Studio Settings & Accuracy Benchmark)
curl http://127.0.0.1:8080/api/v1/providers
```

---

## Complete Provider Catalog (16 Built-in Presets)

| Provider ID | Display Name | Protocol | Default Base URL | Default Model | Env Key | Native PDF | `local_only` Safe |
| :--- | :--- | :--- | :--- | :--- | :--- | :---: | :---: |
| `gemini` | Google Gemini | `gemini` | `https://generativelanguage.googleapis.com/v1beta` | `gemini-3.5-flash-lite` | `GEMINI_API_KEY` | Yes | No |
| `anthropic` | Anthropic Claude | `anthropic` | `https://api.anthropic.com` | `claude-haiku-5-5` | `ANTHROPIC_API_KEY` | Yes | No |
| `openai` | OpenAI | `openai_compat` | `https://api.openai.com/v1` | `gpt-6-luna` | `OPENAI_API_KEY` | Via `pdftoppm` / text | No |
| `openrouter` | OpenRouter | `openai_compat` | `https://openrouter.ai/api/v1` | `google/gemini-3.8-flash` | `OPENROUTER_API_KEY` | Via `pdftoppm` / text | No |
| `mistral` | Mistral AI | `openai_compat` | `https://api.mistral.ai/v1` | `mistral-small-latest` | `MISTRAL_API_KEY` | Via `pdftoppm` / text | No |
| `dashscope` (`qwen`) | Alibaba Qwen (DashScope) | `openai_compat` | `https://dashscope-intl.aliyuncs.com/compatible-mode/v1` | `qwen3.6-plus` | `DASHSCOPE_API_KEY` | Via `pdftoppm` / text | No |
| `deepseek` | DeepSeek | `openai_compat` | `https://api.deepseek.com/v1` | `deepseek-chat` | `DEEPSEEK_API_KEY` | Selectable PDF text | No |
| `xai` (`grok`) | xAI Grok | `openai_compat` | `https://api.x.ai/v1` | `grok-4-fast` | `XAI_API_KEY` | Via `pdftoppm` / text | No |
| `groq` | Groq Cloud | `openai_compat` | `https://api.groq.com/openai/v1` | `meta-llama/llama-4-scout-17b-16e-instruct` | `GROQ_API_KEY` | Via `pdftoppm` / text | No |
| `together` | Together AI | `openai_compat` | `https://api.together.xyz/v1` | `Qwen/Qwen3-VL-32B-Instruct` | `TOGETHER_API_KEY` | Via `pdftoppm` / text | No |
| `fireworks` | Fireworks AI | `openai_compat` | `https://api.fireworks.ai/inference/v1` | `accounts/fireworks/models/qwen3-vl-32b-instruct` | `FIREWORKS_API_KEY` | Via `pdftoppm` / text | No |
| `ollama` | Ollama (Local) | `openai_compat` | `http://127.0.0.1:11434/v1` | `qwen3-vl:8b` | None | Via `pdftoppm` / text | **Yes (`$0`)** |
| `lmstudio` | LM Studio (Local) | `openai_compat` | `http://127.0.0.1:1234/v1` | `qwen3-vl-8b` | None | Via `pdftoppm` / text | **Yes (`$0`)** |
| `vllm` (`sglang`) | vLLM / SGLang | `openai_compat` | `http://127.0.0.1:8000/v1` | `Qwen/Qwen3-VL-8B-Instruct` | None | Via `pdftoppm` / text | **Yes (`$0`)** |
| `openai_compat` | Custom OpenAI-Compatible | `openai_compat` | Custom `TAPIS_API_BASE` | Custom `TAPIS_MODEL` | `TAPIS_API_KEY` | Via `pdftoppm` / text | Loopback only |
| `demo` | Built-in Demo | `demo` | None (in-process) | `tapis-demo-v1` | None | Yes | **Yes (`$0`)** |

---

## Curated Current Models & Two-Tier Cost Escalation

Tapis supports automatic `fallback_model` escalation: extract fast and cheaply first, and only escalate to a stronger reasoning model if deterministic math, regex, or CEL checks fail (or confidence falls below `routing.min_confidence`).

### Google Gemini (`provider: gemini`)
- `gemini-3.5-flash-lite` (fast, ultra-low-cost workhorse: `$0.30 / $2.50` per 1M tokens)
- `gemini-3.8-flash` (recommended primary stable Flash model: `$0.75 / $3.75` per 1M tokens)
- `gemini-3.6-flash` (balanced stable Flash)
- `gemini-3.1-pro-preview` (heavy reasoning escalation for dense contracts & compliance packets)
- Note: Legacy `gemini-2.5-flash` / `gemini-2.5-pro` models were deprecated effective December 1, 2026; Tapis defaults and all 18 embedded templates use the active Gemini 3.5 / 3.8 series.

### Anthropic Claude (`provider: anthropic`)
- `claude-haiku-5-5` (fast, cost-efficient high-volume tier)
- `claude-sonnet-5-5` (recommended balanced daily document & table workhorse)
- `claude-opus-5-5` (flagship legal & complex compliance reasoning tier)

### OpenAI (`provider: openai`)
- `gpt-6-luna` (recommended best-value default for high-volume invoices, receipts, and vision extraction; live-verified 100% golden accuracy at ~$0.0003-$0.0004/doc)
- `gpt-6.1-terra` (fast mid-tier escalation for complex multi-column tables)
- `gpt-6.2-sol` (balanced everyday multimodal workhorse)
- `gpt-6.2-astra` (flagship visual reasoning)
- `gpt-4.1` / `gpt-4.1-mini` (1M context legacy-compatible vision)
- Note: Tapis automatically omits `temperature=0` on OpenAI GPT-5/GPT-6/o3/o4 and reasoning models (and auto-retries without `temperature` if any future endpoint rejects it).

### European, APAC & Local Open-Weight Models
- **Mistral AI (`provider: mistral`)**: `mistral-small-latest` (Apache-2.0 hybrid MoE vision), `mistral-large-latest` (1M context), `ministral-8b-latest`
- **Alibaba Qwen / DashScope (`provider: dashscope` or `qwen`)**: `qwen3.6-plus`, `qwen3.6-flash`, `qwen3.7-plus`, `qwen4-max`
- **Local Air-Gapped (`provider: ollama` / `lmstudio` / `vllm`)**: `qwen3-vl:8b`, `gemma4:12b`, `glm-ocr`, `qwen3.8:27b` (`$0.00/doc`, works with `compliance.local_only: true`)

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
- `internal/pathguard` hard-denies all AI provider environment variables (`GEMINI_API_KEY`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `OPENROUTER_API_KEY`, `MISTRAL_API_KEY`, `DASHSCOPE_API_KEY`, `DEEPSEEK_API_KEY`, `XAI_API_KEY`, `GROQ_API_KEY`, `TOGETHER_API_KEY`, `FIREWORKS_API_KEY`, `AZURE_OPENAI_API_KEY`, `TAPIS_API_KEY`) from being referenced inside untrusted YAML `secret_env` / `headers_env` / `dsn_env` fields.
- When `extractor.provider: auto`, Tapis only checks explicitly configured Tapis credentials (`GEMINI_API_KEY`, `ANTHROPIC_API_KEY`, `TAPIS_API_KEY`, or saved Settings) so unrelated keys in your shell never incur surprise API charges unless you explicitly select that provider.
