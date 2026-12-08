# Public Zero-Key Interactive Demo Sandbox (`demo.tapis.dev`)

This deployment bundle launches a **safe, zero-egress, self-resetting public sandbox** of Tapis Studio so visitors, reviewers, or teammates can experience the full Review Inbox (`Load Sample -> Set Tax -> Approve & Sync -> Vendor Learning Rules -> Sync History`) in a browser in 3 seconds with zero local installation.

## Built-In Safety Controls

- **Zero API keys / zero AI bill**: Uses the built-in deterministic `demo` extractor only.
- **Strict zero egress (`compliance.local_only: true`)**: Blocks remote cloud VLM calls, external compliance webhooks, remote webhook sinks, and external alert webhooks even if someone edits settings.
- **Pre-seeded inbox on boot**: Automatically loads sample invoices immediately on startup so first-time visitors never land on an empty screen.
- **Automatic hourly reset**: Wipes and re-seeds `/data/tapis.db` every `DEMO_RESET_INTERVAL_SECONDS` (default `3600`, set `0` to disable).
- **Hardened non-root container**: Runs as `uid=10001` (`cap_drop: ALL`, `no-new-privileges`).

## Option 1: Run Locally with Docker Compose

```bash
cd examples/demo-sandbox
docker compose up --build
```

Open **http://127.0.0.1:8080**.

## Option 2: Deploy to Fly.io (1 Command from Repo Root)

```bash
fly launch --config examples/demo-sandbox/fly.toml --dockerfile examples/demo-sandbox/Dockerfile
```

## Option 3: Deploy to Railway

1. Create a new Railway service connected to your `tapis` repository.
2. Set **Dockerfile Path** to `examples/demo-sandbox/Dockerfile`.
3. Add env var `DEMO_RESET_INTERVAL_SECONDS=3600` (Railway injects `PORT` automatically).
4. Generate a public domain (for example `demo.tapis.dev`).
