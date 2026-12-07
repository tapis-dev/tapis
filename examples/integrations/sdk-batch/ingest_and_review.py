"""Example: auto-route a PDF batch, inspect review items, and export flat CSV."""

from __future__ import annotations

import os
import sys

from tapis_sdk import TapisAPIError, TapisClient


def main() -> None:
    if len(sys.argv) < 2:
        print("Usage: python3 ingest_and_review.py <file_path>")
        sys.exit(1)

    client = TapisClient(
        os.getenv("TAPIS_URL", "http://localhost:8080"),
        token=os.getenv("TAPIS_AUTH_TOKEN", ""),
        username=os.getenv("TAPIS_USER", ""),
    )

    print("Health:", client.health())

    try:
        routed = client.route_ingest(file_path=sys.argv[1], split=True)
    except TapisAPIError as exc:
        print(f"Ingest failed (HTTP {exc.status_code}): {exc.message}")
        sys.exit(1)

    pipeline_name = routed["routed_pipeline"]
    print(f"Routed to pipeline={pipeline_name}, split_count={routed.get('split_count', 1)}")

    pending = client.list_documents(pipeline=pipeline_name, status="NEEDS_REVIEW")
    print(f"Documents awaiting visual review in {pipeline_name}: {len(pending['documents'])}")

    csv_export = client.export_pipeline(pipeline_name, fmt="csv_flat")
    print("Latest flat CSV export preview:\n" + "\n".join(csv_export.splitlines()[:5]))


if __name__ == "__main__":
    main()
