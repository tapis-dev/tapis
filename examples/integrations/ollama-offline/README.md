# 100% Air-Gapped Local Ollama Stack (`compliance.local_only: true`)

Runs Tapis with a local Ollama vision model (`qwen2.5vl:7b`) sharing the loopback network namespace so sensitive documents never leave your machine. Tapis's `compliance.local_only: true` guardrail actively blocks any accidental cloud VLM, remote webhook, or remote alert egress, and records `$0.00` AI spend.

## Quick Start

```bash
# 1. Start Ollama + Tapis
docker compose up -d --build

# 2. Pull a local vision model once (example: Qwen2.5-VL 7B)
docker compose exec ollama ollama pull qwen2.5vl:7b

# 3. Open Tapis Studio at http://localhost:8080 and drop any PDF or receipt photo
```

Tapis automatically rasterizes multi-page PDFs into PNGs via the preinstalled `poppler-utils` (`pdftoppm`) and sends them to `http://127.0.0.1:11434/v1` with zero external network calls.
