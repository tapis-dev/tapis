import assert from "node:assert/strict";
import crypto from "node:crypto";
import test from "node:test";
import { createBridgeServer, mapTapisInvoiceToXeroBill, verifyTapisSignature } from "./bridge.mjs";

test("verifyTapisSignature validates matching HMAC-SHA256 and rejects tampered payloads", () => {
  const secret = "whsec_tapis_test_secret";
  const body = Buffer.from(JSON.stringify({ idempotency_key: "acme::inv-1", data: { total: 108 } }));
  const goodSig = "sha256=" + crypto.createHmac("sha256", secret).update(body).digest("hex");

  assert.equal(verifyTapisSignature(body, goodSig, secret), true);
  assert.equal(verifyTapisSignature(Buffer.from(body.toString() + " "), goodSig, secret), false);
  assert.equal(verifyTapisSignature(body, "sha256=deadbeef", secret), false);
  assert.equal(verifyTapisSignature(body, "", secret), false);
});

test("mapTapisInvoiceToXeroBill maps line items and fallback single-line bills cleanly", () => {
  const envelope = {
    idempotency_key: "xero_ap_invoices:abc_trading::inv-2026-01",
    data: {
      vendor_name: "ABC Trading Sdn Bhd",
      invoice_number: "INV-2026-01",
      invoice_date: "2026-12-07",
      due_date: "2027-01-06",
      currency: "myr",
      subtotal: 1240.0,
      tax: 74.4,
      total: 1314.4,
      line_items: [
        { description: "Industrial Bearing Kit", qty: 10, unit_price: 100, amount: 1000 },
        { description: "Express Handling", qty: 1, unit_price: 240, amount: 240 },
      ],
    },
  };
  const payload = mapTapisInvoiceToXeroBill(envelope, { defaultAccountCode: "310" });
  assert.equal(payload.Invoices.length, 1);
  const bill = payload.Invoices[0];
  assert.equal(bill.Type, "ACCPAY");
  assert.equal(bill.Status, "DRAFT");
  assert.equal(bill.Contact.Name, "ABC Trading Sdn Bhd");
  assert.equal(bill.CurrencyCode, "MYR");
  assert.equal(bill.DueDate, "2027-01-06");
  assert.equal(bill.LineItems.length, 2);
  assert.equal(bill.LineItems[0].AccountCode, "310");
  assert.equal(bill.LineItems[0].UnitAmount, 100);
});

test("bridge HTTP server enforces HMAC signature and returns mapped Xero bill in dry-run mode", async () => {
  const secret = "whsec_live_bridge_test";
  const srv = createBridgeServer({ webhookSecret: secret, dryRun: true, defaultAccountCode: "400" });
  await new Promise((resolve) => srv.listen(0, "127.0.0.1", resolve));
  const { port } = srv.address();
  const baseURL = `http://127.0.0.1:${port}`;

  try {
    const body = JSON.stringify({
      idempotency_key: "xero_ap_invoices:acme::inv-99",
      delivered_at: "2026-12-08T00:00:00Z",
      data: {
        vendor_name: "Acme Corp",
        invoice_number: "INV-99",
        invoice_date: "2026-12-08",
        currency: "USD",
        subtotal: 500,
        tax: 0,
        total: 500,
      },
    });

    // Missing/invalid signature -> 401
    const badRes = await fetch(`${baseURL}/tapis/webhook`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Tapis-Signature": "sha256=0000" },
      body,
    });
    assert.equal(badRes.status, 401);

    // Valid HMAC signature -> 200 dry_run with Xero ACCPAY payload
    const sig = "sha256=" + crypto.createHmac("sha256", secret).update(body).digest("hex");
    const okRes = await fetch(`${baseURL}/tapis/webhook`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Tapis-Signature": sig,
        "Idempotency-Key": "xero_ap_invoices:acme::inv-99",
      },
      body,
    });
    assert.equal(okRes.status, 200);
    const json = await okRes.json();
    assert.equal(json.ok, true);
    assert.equal(json.mode, "dry_run");
    assert.equal(json.xero_payload.Invoices[0].Type, "ACCPAY");
    assert.equal(json.xero_payload.Invoices[0].InvoiceNumber, "INV-99");
  } finally {
    await new Promise((resolve) => srv.close(resolve));
  }
});
