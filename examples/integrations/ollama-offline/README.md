# 100% Air-Gapped Local Ollama Stack (`compliance.local_only: true`)

Runs Tapis with a local Ollama vision model (`qwen3-vl:8b-instruct`) sharing the loopback network namespace so sensitive documents never leave your machine. Tapis's `compliance.local_only: true` guardrail actively blocks any accidental cloud VLM, remote webhook, or remote alert egress, and records `$0.00` AI spend.

## Quick Start

```bash
# 1. Start Ollama + Tapis
docker compose up -d --build

# 2. Pull a local vision model once (example: Qwen3-VL 8B Instruct; or qwen3-vl:4b-instruct for 16GB laptops)
docker compose exec ollama ollama pull qwen3-vl:8b-instruct

# 3. Open Tapis Studio at http://localhost:8080 and drop any PDF or receipt photo
```

Tapis automatically rasterizes multi-page PDFs into PNGs via the preinstalled `poppler-utils` (`pdftoppm`) and sends them to `http://127.0.0.1:11434/v1` with zero external network calls.
