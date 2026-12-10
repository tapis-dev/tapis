import assert from "node:assert/strict";
import http from "node:http";
import test from "node:test";
import { TapisClient, TapisError } from "./dist/index.js";

function startMockServer(handler) {
  return new Promise((resolve) => {
    const server = http.createServer((req, res) => {
      const chunks = [];
      req.on("data", (c) => chunks.push(c));
      req.on("end", () => {
        const body = Buffer.concat(chunks);
        handler(req, res, body);
      });
    });
    server.listen(0, "127.0.0.1", () => {
      const addr = server.address();
      resolve({
        server,
        url: `http://127.0.0.1:${addr.port}`,
      });
    });
  });
}

test("TapisClient sends single-token Bearer auth and handles health/export", async () => {
  const seen = [];
  const { server, url } = await startMockServer((req, res) => {
    seen.push({ method: req.method, url: req.url, auth: req.headers.authorization });
    if (req.url === "/api/v1/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ status: "ok", service: "tapis", version: "test" }));
      return;
    }
    if (req.url === "/api/v1/pipelines/supplier_invoices/export?format=csv_flat") {
      res.writeHead(200, { "Content-Type": "text/csv" });
      res.end("doc_id,total\ndoc_1,100.00\n");
      return;
    }
    res.writeHead(404);
    res.end();
  });

  try {
    const client = new TapisClient({ baseUrl: url, token: "secret-admin-tok" });
    const h = await client.health();
    assert.equal(h.status, "ok");
    const csv = await client.exportPipeline("supplier_invoices", "csv_flat");
    assert.match(csv, /doc_1,100\.00/);
    assert.equal(seen[0].auth, "Bearer secret-admin-tok");
    assert.equal(seen[1].auth, "Bearer secret-admin-tok");
  } finally {
    server.close();
  }
});

test("TapisClient sends multi-user RBAC headers, Uint8Array upload, and structured 422 TapisError", async () => {
  const seen = [];
  const { server, url } = await startMockServer((req, res, body) => {
    seen.push({
      method: req.method,
      url: req.url,
      user: req.headers["x-tapis-user"],
      token: req.headers["x-tapis-token"],
      bodyText: body.toString("utf8"),
    });
    if (req.url === "/api/v1/route/ingest?split=true") {
      res.writeHead(201, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ routed_pipeline: "supplier_invoices", split_count: 2 }));
      return;
    }
    if (req.url === "/api/v1/documents/doc_1/approve") {
      res.writeHead(422, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          error: "validation failed",
          validation_errors: [{ rule: "total_math", field: "total", message: "mismatch" }],
        }),
      );
      return;
    }
    res.writeHead(404);
    res.end();
  });

  try {
    const client = new TapisClient({ baseUrl: url, username: "bob", token: "mgr-secret" });
    const routed = await client.routeIngest("batch.pdf", new Uint8Array([37, 80, 68, 70]), { split: true });
    assert.equal(routed.routed_pipeline, "supplier_invoices");
    assert.equal(routed.split_count, 2);
    assert.equal(seen[0].user, "bob");
    assert.equal(seen[0].token, "mgr-secret");
    assert.match(seen[0].bodyText, /filename="batch\.pdf"/);

    await assert.rejects(
      () => client.approve("doc_1", { total: 99 }, { note: "fix", force: true, saveMemory: true }),
      (err) => {
        assert.ok(err instanceof TapisError);
        assert.equal(err.status, 422);
        assert.equal(err.validationErrors.length, 1);
        assert.equal(err.validationErrors[0].rule, "total_math");
        return true;
      },
    );
    const approvePayload = JSON.parse(seen[1].bodyText);
    assert.equal(approvePayload.force, true);
    assert.equal(approvePayload.save_memory, true);
  } finally {
    server.close();
  }
});

test("TapisClient handles preview, live models, tampered 409 audit verify, async ingest, insights and optimizer", async () => {
  const { server, url } = await startMockServer((req, res) => {
    if (req.url === "/api/v1/documents/doc_1/preview") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ kind: "text", content_type: "text/csv", format_label: "CSV", preview_text: "a,b\n1,2" }));
      return;
    }
    if (req.url === "/api/v1/settings/models") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ ok: true, provider: "openai", base_url: "https://api.openai.com/v1", models: [{ id: "gpt-6-luna", display_name: "GPT 6 Luna" }] }));
      return;
    }
    if (req.url === "/api/v1/audit/verify") {
      res.writeHead(409, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ valid: false, total_events: 5, head_hash: "abc", first_tampered_seq: 3, failure_reason: "hash mismatch" }));
      return;
    }
    if (req.url === "/api/v1/pipelines/inv/ingest?async=true") {
      res.writeHead(202, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ document: { id: "doc_async", pipeline_name: "inv", filename: "a.pdf", status: "EXTRACTING", vendor_key: "", idempotency_key: "", final_data: {} } }));
      return;
    }
    if (req.url === "/api/v1/pipelines/inv/insights") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ pipeline: "inv", insights: [{ field: "tax", correction_count: 4, distinct_vendors: 3, recurring: true, suggested_action: "Add rule" }] }));
      return;
    }
    res.writeHead(404);
    res.end();
  });

  try {
    const client = new TapisClient({ baseUrl: url, token: "tok" });
    const prev = await client.getDocumentPreview("doc_1");
    assert.equal(prev.kind, "text");
    assert.equal(prev.preview_text, "a,b\n1,2");

    const live = await client.fetchLiveModels("openai");
    assert.equal(live.ok, true);
    assert.equal(live.models[0].id, "gpt-6-luna");

    const audit = await client.verifyAuditChain();
    assert.equal(audit.valid, false);
    assert.equal(audit.first_tampered_seq, 3);

    const asyncRes = await client.ingestBlob("inv", "a.pdf", new Uint8Array([1, 2, 3]), { async: true });
    assert.equal(asyncRes.document.id, "doc_async");

    const ins = await client.getPipelineInsights("inv");
    assert.equal(ins.insights[0].recurring, true);
  } finally {
    server.close();
  }
});
