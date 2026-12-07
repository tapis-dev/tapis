# Security Policy

## Reporting a Vulnerability

We take security issues in Tapis seriously, especially because document pipelines frequently handle sensitive financial and business files.

**Please do not open public GitHub issues for security vulnerabilities.**

Instead, please report them privately via GitHub Security Advisories (or email `security@tapis.dev`) with:

- A clear description of the vulnerability and its impact
- Reproduction steps or a minimal proof of concept
- Affected version / commit hash

We will acknowledge receipt within 48 hours and coordinate a fix and disclosure timeline with you.

## Security Design Practices

- Tapis stores uploaded files and SQLite state locally inside your configured data directory; no telemetry or document content is ever sent to third parties other than the BYOK model provider you explicitly configure.
- Never commit real API keys or unredacted production invoices to repositories or public issues.
