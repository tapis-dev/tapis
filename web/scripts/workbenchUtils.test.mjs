import test from "node:test";
import assert from "node:assert/strict";
import {
  humanizeField,
  isValidISODate,
  parseLocaleNumber,
  computeMathProof,
  isModifiedValue,
} from "../src/lib/workbenchUtils.ts";

test("parseLocaleNumber parses Anglo, EU, Swiss, and dash-cents formats without corruption", () => {
  assert.equal(parseLocaleNumber("1,240.50", false), 1240.5);
  assert.equal(parseLocaleNumber("1.240,50 €", true), 1240.5);
  assert.equal(parseLocaleNumber("CHF 1'250.00", false), 1250);
  assert.equal(parseLocaleNumber("1.250,- €", true), 1250);
  assert.equal(parseLocaleNumber("(42.50)", false), -42.5);
  assert.equal(parseLocaleNumber("not-a-number", false), null);
});

test("humanizeField preserves financial/compliance acronyms and isValidISODate validates ISO dates", () => {
  assert.equal(humanizeField("supplier_tin"), "Supplier TIN");
  assert.equal(humanizeField("sepa_iban"), "Sepa IBAN");
  assert.equal(isValidISODate("2026-12-09"), true);
  assert.equal(isValidISODate("09/12/2026"), false);
});

test("computeMathProof verifies add_match with subtract_fields and detects mismatches", () => {
  const pipeline = {
    pipeline: "claim_test",
    version: 1,
    schema: {
      claimed_gross: { type: "number" },
      deductible: { type: "number" },
      net_payable: { type: "number" },
    },
    validators: [
      {
        name: "net_claim_math",
        type: "add_match",
        left_fields: ["claimed_gross"],
        subtract_fields: ["deductible"],
        target_field: "net_payable",
        tolerance: 0.01,
      },
    ],
  };

  const pass = computeMathProof(pipeline, {
    claimed_gross: 1000,
    deductible: 250,
    net_payable: 750,
  });
  assert.ok(pass);
  assert.equal(pass.matched, true);

  const fail = computeMathProof(pipeline, {
    claimed_gross: 1000,
    deductible: 250,
    net_payable: 800,
  });
  assert.ok(fail);
  assert.equal(fail.matched, false);
  assert.equal(fail.fixField, "deductible");
  assert.equal(fail.suggestedValue, 200);
});

test("isModifiedValue ignores formatting-only differences for numbers", () => {
  assert.equal(isModifiedValue("1,200.00", 1200, false), false);
  assert.equal(isModifiedValue("1,200.50", 1200, false), true);
});
