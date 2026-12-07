import fs from "node:fs";
import path from "node:path";
import { TapisClient, TapisError } from "../../../sdk/typescript/index.ts";

async function main() {
  const filePath = process.argv[2];
  if (!filePath) {
    console.error("Usage: node --experimental-strip-types ingest_and_review.ts <file_path>");
    process.exit(1);
  }

  const client = new TapisClient({
    baseUrl: process.env.TAPIS_URL ?? "http://localhost:8080",
    token: process.env.TAPIS_AUTH_TOKEN ?? "",
    username: process.env.TAPIS_USER ?? "",
  });

  console.log("Health:", await client.health());

  try {
    const raw = fs.readFileSync(filePath);
    const routed = await client.routeIngest(path.basename(filePath), new Uint8Array(raw), {
      split: true,
    });
    console.log(
      `Routed to pipeline=${routed.routed_pipeline}, split_count=${routed.split_count ?? 1}`,
    );

    const pending = await client.listDocuments(routed.routed_pipeline, "NEEDS_REVIEW");
    console.log(`Documents awaiting review: ${pending.documents.length}`);

    const csv = await client.exportPipeline(routed.routed_pipeline, "csv_flat");
    console.log("Flat CSV preview:\n" + csv.split("\n").slice(0, 5).join("\n"));
  } catch (err) {
    if (err instanceof TapisError) {
      console.error(`Tapis API error (HTTP ${err.status}): ${err.message}`, err.validationErrors);
      process.exit(1);
    }
    throw err;
  }
}

void main();
