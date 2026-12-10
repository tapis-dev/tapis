# Tapis TypeScript SDK (Zero Dependencies)

Zero-dependency TypeScript / JavaScript client for the Tapis REST API using standard Web `fetch` and `FormData` (Node.js 20+, Deno, Bun, and browsers).

## Quick Usage

Copy or import directly from `sdk/typescript/index.ts` (or build with `tsc -p sdk/typescript/tsconfig.json`):

```ts
import { TapisClient } from "./dist/index.js";
import { readFile } from "node:fs/promises";

const client = new TapisClient({
  baseUrl: "http://127.0.0.1:8080",
  token: process.env.TAPIS_AUTH_TOKEN,
  // Or multi-user RBAC:
  // username: "finance_mgr",
  // token: process.env.MANAGER_PASS,
});

const health = await client.readyz();
const pdf = await readFile("./invoice.pdf");
const res = await client.ingestBlob("supplier_invoices", "invoice.pdf", pdf);
console.log(res.document.status, res.extraction?.model);

// Export validated records for accounting import
const csv = await client.exportPipeline("supplier_invoices", "csv_flat");

// Compiler-verified AI YAML draft generation (admin)
const draft = await client.draftPipeline({
  description: "Extract Singapore GST tax invoices with 9% GST ratio check",
});
console.log(draft.yaml);
```

## Run Tests

```bash
./web/node_modules/.bin/tsc -p sdk/typescript/tsconfig.json
node --test sdk/typescript/index.test.mjs
```
