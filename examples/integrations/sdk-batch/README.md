# Zero-Dependency SDK Batch Ingestion Examples

End-to-end scripts using the built-in Python (`sdk/python/tapis_sdk.py`) and TypeScript (`sdk/typescript/index.ts`) SDKs.

## Python

```bash
export TAPIS_URL="http://localhost:8080"
# Optional when TAPIS_AUTH_TOKEN or TAPIS_USERS is enabled:
# export TAPIS_AUTH_TOKEN="..."
# export TAPIS_USER="alice"

PYTHONPATH=../../../sdk/python python3 ingest_and_review.py ./sample.pdf
```

## TypeScript (Node 22+)

```bash
export TAPIS_URL="http://localhost:8080"
# Build sdk/typescript once, then run:
node --experimental-strip-types ingest_and_review.ts ./sample.pdf
```
