# Tapis Python SDK (Zero Dependencies)

Zero-dependency Python 3.10+ client for the Tapis REST API built strictly on Python's standard library (`urllib.request`, `json`, `pathlib`).

## Quick Usage

Copy or import `sdk/python/tapis_sdk.py` directly into your Python project:

```python
import os
from tapis_sdk import TapisClient

client = TapisClient(
    "http://127.0.0.1:8080",
    token=os.getenv("TAPIS_AUTH_TOKEN", ""),
    # Or multi-user RBAC:
    # username="finance_mgr",
)

print(client.readyz())
res = client.ingest_file("supplier_invoices", "./invoice.pdf")
print(res["document"]["status"])

# Verify tamper-evident SHA-256 audit ledger (admin)
print(client.verify_audit_chain())

# Compiler-verified AI YAML draft generation (admin)
draft = client.draft_pipeline(
    description="Extract Malaysia SST tax invoices with line-item sum reconciliation"
)
print(draft["yaml"])
```

## Run Tests

```bash
python3 -m unittest discover -s sdk/python -p "test_*.py" -v
```
