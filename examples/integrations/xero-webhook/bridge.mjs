import crypto from "node:crypto";
import http from "node:http";
import { fileURLToPath } from "node:url";

const MAX_BODY_BYTES = 1024 * 1024; // 1 MiB safety cap

/**
 * Verifies Tapis's `X-Tapis-Signature: sha256=<hex>` header using constant-time comparison.
 */
export function verifyTapisSignature(rawBody, signatureHeader, secret) {
  if (!secret || !signatureHeader || !signatureHeader.startsWith("sha256=")) {
    return false;
  }
  const expectedHex = crypto.createHmac("sha256", secret).update(rawBody).digest("hex");
  const actualHex = signatureHeader.slice("sha256=".length).trim().toLowerCase();
  if (actualHex.length !== expectedHex.length || !/^[0-9a-f]+$/.test(actualHex)) {
    return false;
  }
  return crypto.timingSafeEqual(Buffer.from(expectedHex, "hex"), Buffer.from(actualHex, "hex"));
}

/**
 * Maps a Tapis webhook envelope (`{ idempotency_key, delivered_at, data }`)
 * into a Xero Accounting API ACCPAY Draft Bill payload.
 */
export function mapTapisInvoiceToXeroBill(envelope, opts = {}) {
  const data = envelope?.data ?? {};
  const accountCode = opts.defaultAccountCode || "400";
  const rawItems = Array.isArray(data.line_items) ? data.line_items : [];

  const lineItems =
    rawItems.length > 0
      ? rawItems.map((item) => {
          const qty = Number(item.qty) || 1;
          const unitAmount =
            item.unit_price !== undefined && item.unit_price !== null
              ? Number(item.unit_price)
              : Number(item.amount || 0) / qty;
          return {
            Description: String(item.description || "Supplier Line Item").trim(),
            Quantity: qty,
            UnitAmount: Number(unitAmount.toFixed(2)),
            AccountCode: accountCode,
          };
        })
      : [
          {
            Description: `Invoice ${data.invoice_number || data.invoice_no || "N/A"}`,
            Quantity: 1,
            UnitAmount: Number(Number(data.subtotal ?? data.total ?? 0).toFixed(2)),
            AccountCode: accountCode,
          },
        ];

  const bill = {
    Type: "ACCPAY",
    Status: "DRAFT",
    Contact: {
      Name: String(data.vendor_name || "Unknown Supplier").trim(),
    },
    InvoiceNumber: String(data.invoice_number || data.invoice_no || "").trim(),
    Reference: String(envelope?.idempotency_key || "").trim(),
    Date: String(data.invoice_date || "").trim(),
    CurrencyCode: String(data.currency || "USD").trim().toUpperCase(),
    LineAmountTypes: "Exclusive",
    LineItems: lineItems,
  };
  if (data.due_date) {
    bill.DueDate = String(data.due_date).trim();
  }
  return { Invoices: [bill] };
}

/**
 * Creates the zero-dependency HTTP bridge server.
 */
export function createBridgeServer(config = {}) {
  const webhookSecret = config.webhookSecret ?? process.env.TAPIS_XERO_WEBHOOK_SECRET ?? "";
  const xeroAccessToken = config.xeroAccessToken ?? process.env.XERO_ACCESS_TOKEN ?? "";
  const xeroTenantId = config.xeroTenantId ?? process.env.XERO_TENANT_ID ?? "";
  const defaultAccountCode = config.defaultAccountCode ?? process.env.XERO_DEFAULT_ACCOUNT_CODE ?? "400";
  const dryRun = config.dryRun ?? (process.env.XERO_DRY_RUN === "true" || !xeroAccessToken || !xeroTenantId);
  const xeroBaseURL = (config.xeroBaseURL ?? "https://api.xero.com/api.xro/2.0").replace(/\/+$/, "");

  return http.createServer(async (req, res) => {
    if (req.method === "GET" && req.url === "/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ ok: true, dry_run: dryRun }));
      return;
    }
    if (req.method !== "POST" || req.url !== "/tapis/webhook") {
      res.writeHead(404, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ error: "not found" }));
      return;
    }

    const chunks = [];
    let totalBytes = 0;
    for await (const chunk of req) {
      totalBytes += chunk.length;
      if (totalBytes > MAX_BODY_BYTES) {
        res.writeHead(413, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ error: "payload too large" }));
        return;
      }
      chunks.push(chunk);
    }
    const rawBody = Buffer.concat(chunks);

    if (webhookSecret) {
      const sig = String(req.headers["x-tapis-signature"] || "");
      if (!verifyTapisSignature(rawBody, sig, webhookSecret)) {
        res.writeHead(401, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ error: "invalid X-Tapis-Signature" }));
        return;
      }
    }

    let envelope;
    try {
      envelope = JSON.parse(rawBody.toString("utf8"));
    } catch {
      res.writeHead(400, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ error: "invalid JSON body" }));
      return;
    }

    const idemKey = String(req.headers["idempotency-key"] || envelope.idempotency_key || "");
    const xeroPayload = mapTapisInvoiceToXeroBill(envelope, { defaultAccountCode });

    if (dryRun) {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          ok: true,
          mode: "dry_run",
          idempotency_key: idemKey,
          xero_payload: xeroPayload,
        }),
      );
      return;
    }

    try {
      const upstream = await fetch(`${xeroBaseURL}/Invoices`, {
        method: "POST",
        headers: {
          Authorization: `Bearer ${xeroAccessToken}`,
          "Xero-tenant-id": xeroTenantId,
          "Content-Type": "application/json",
          Accept: "application/json",
          "Idempotency-Key": idemKey,
        },
        body: JSON.stringify(xeroPayload),
      });
      const text = await upstream.text();
      res.writeHead(upstream.ok ? 200 : upstream.status, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          ok: upstream.ok,
          status: upstream.status,
          idempotency_key: idemKey,
          upstream_response: text.slice(0, 1024),
        }),
      );
    } catch (err) {
      res.writeHead(502, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ error: `xero upstream failed: ${err instanceof Error ? err.message : String(err)}` }));
    }
  });
}

const isMain = process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1];
if (isMain) {
  const port = Number(process.env.PORT || 8095);
  const srv = createBridgeServer();
  srv.listen(port, "0.0.0.0", () => {
    const mode = process.env.XERO_ACCESS_TOKEN && process.env.XERO_TENANT_ID && process.env.XERO_DRY_RUN !== "true" ? "live" : "dry-run";
    console.log(`[tapis-xero-bridge] listening on :${port} (mode=${mode})`);
  });
}
