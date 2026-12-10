"""Zero-dependency unit tests for the Tapis Python SDK."""

from __future__ import annotations

import http.server
import json
import threading
import unittest
from typing import Any

from tapis_sdk import TapisAPIError, TapisClient


class _MockServer:
    def __init__(self, handler_fn: Any) -> None:
        self.seen: list[dict[str, Any]] = []

        class _Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self) -> None:  # noqa: N802
                self._dispatch()

            def do_POST(self) -> None:  # noqa: N802
                self._dispatch()

            def do_PUT(self) -> None:  # noqa: N802
                self._dispatch()

            def do_DELETE(self) -> None:  # noqa: N802
                self._dispatch()

            def _dispatch(self) -> None:
                length = int(self.headers.get("Content-Length") or "0")
                raw = self.rfile.read(length) if length > 0 else b""
                record = {
                    "method": self.command,
                    "path": self.path,
                    "auth": self.headers.get("Authorization"),
                    "user": self.headers.get("X-Tapis-User"),
                    "token": self.headers.get("X-Tapis-Token"),
                    "body": raw,
                }
                outer.seen.append(record)
                status, ctype, payload = handler_fn(record)
                self.send_response(status)
                self.send_header("Content-Type", ctype)
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
                return

        outer = self
        self._httpd = http.server.ThreadingHTTPServer(("127.0.0.1", 0), _Handler)
        self.base_url = f"http://127.0.0.1:{self._httpd.server_address[1]}"
        self._thread = threading.Thread(target=self._httpd.serve_forever, daemon=True)
        self._thread.start()

    def close(self) -> None:
        self._httpd.shutdown()
        self._httpd.server_close()


class TestTapisPythonSDK(unittest.TestCase):
    def test_bearer_auth_health_and_export(self) -> None:
        def handle(req: dict[str, Any]) -> tuple[int, str, bytes]:
            if req["path"] == "/api/v1/health":
                return 200, "application/json", json.dumps({"status": "ok"}).encode("utf-8")
            if req["path"] == "/api/v1/pipelines/a%2Fb/export?format=csv_flat":
                return 200, "text/csv", b"doc_id,total\ndoc_1,12.50\n"
            return 404, "application/json", b'{"error":"not found"}'

        srv = _MockServer(handle)
        try:
            client = TapisClient(srv.base_url, token="tok-123")
            self.assertEqual(client.health()["status"], "ok")
            csv_text = client.export_pipeline("a/b", "csv_flat")
            self.assertIn("doc_1,12.50", csv_text)
            self.assertEqual(srv.seen[0]["auth"], "Bearer tok-123")
        finally:
            srv.close()

    def test_rbac_headers_filename_sanitization_and_422_error(self) -> None:
        def handle(req: dict[str, Any]) -> tuple[int, str, bytes]:
            if req["path"] == "/api/v1/pipelines/supplier_invoices/ingest?split=true":
                return 201, "application/json", json.dumps({"split_count": 2}).encode("utf-8")
            if req["path"] == "/api/v1/documents/doc_9/approve":
                body = json.dumps(
                    {
                        "error": "validation failed",
                        "validation_errors": [{"rule": "grand_total", "field": "total", "message": "diff"}],
                    }
                ).encode("utf-8")
                return 422, "application/json", body
            return 404, "application/json", b'{"error":"not found"}'

        srv = _MockServer(handle)
        try:
            client = TapisClient(srv.base_url, username="alice", token="admin-pass")
            res = client.ingest_bytes("supplier_invoices", 'evil"\r\nname.pdf', b"%PDF-1.4", split=True)
            self.assertEqual(res["split_count"], 2)
            self.assertEqual(srv.seen[0]["user"], "alice")
            self.assertEqual(srv.seen[0]["token"], "admin-pass")
            # Ensure CR/LF/quote injection was neutralized in Content-Disposition
            self.assertIn(b'filename="evil___name.pdf"', srv.seen[0]["body"])
            self.assertNotIn(b'filename="evil"', srv.seen[0]["body"])

            with self.assertRaises(TapisAPIError) as ctx:
                client.approve("doc_9", {"total": 10}, note="override", force=True, save_memory=True)
            self.assertEqual(ctx.exception.status_code, 422)
            self.assertEqual(len(ctx.exception.validation_errors), 1)
            self.assertEqual(ctx.exception.validation_errors[0]["rule"], "grand_total")
            sent = json.loads(srv.seen[1]["body"].decode("utf-8"))
            self.assertTrue(sent["force"])
            self.assertTrue(sent["save_memory"])
        finally:
            srv.close()

    def test_audit_409_async_ingest_and_insights(self) -> None:
        def handle(req: dict[str, Any]) -> tuple[int, str, bytes]:
            if req["path"] == "/api/v1/audit/verify":
                return (
                    409,
                    "application/json",
                    json.dumps(
                        {
                            "valid": False,
                            "total_events": 4,
                            "head_hash": "deadbeef",
                            "first_tampered_seq": 2,
                            "failure_reason": "hash mismatch",
                        }
                    ).encode("utf-8"),
                )
            if req["path"] == "/api/v1/pipelines/inv/ingest?async=true":
                return 202, "application/json", json.dumps({"document": {"id": "doc_async", "status": "EXTRACTING"}}).encode("utf-8")
            if req["path"] == "/api/v1/pipelines/inv/insights":
                return 200, "application/json", json.dumps({"pipeline": "inv", "insights": [{"field": "tax", "recurring": True}]}).encode("utf-8")
            return 404, "application/json", b'{"error":"not found"}'

        srv = _MockServer(handle)
        try:
            client = TapisClient(srv.base_url, token="tok")
            report = client.verify_audit_chain()
            self.assertFalse(report["valid"])
            self.assertEqual(report["first_tampered_seq"], 2)

            async_res = client.ingest_bytes("inv", "a.pdf", b"%PDF", async_mode=True)
            self.assertEqual(async_res["document"]["id"], "doc_async")

            ins = client.get_pipeline_insights("inv")
            self.assertTrue(ins["insights"][0]["recurring"])
        finally:
            srv.close()


if __name__ == "__main__":
    unittest.main()
