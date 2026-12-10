"""Zero-dependency Python SDK for Tapis (https://tapis.dev)."""

from __future__ import annotations

import json
import mimetypes
import os
import re
import urllib.error
import urllib.parse
import urllib.request
import uuid
from pathlib import Path
from typing import Any


class TapisAPIError(RuntimeError):
    """Raised when the Tapis server returns a non-2xx HTTP response."""

    def __init__(self, status_code: int, message: str, payload: Any = None) -> None:
        super().__init__(f"HTTP {status_code}: {message}")
        self.status_code = status_code
        self.message = message
        self.payload = payload

    @property
    def validation_errors(self) -> list[dict[str, Any]]:
        if isinstance(self.payload, dict) and isinstance(self.payload.get("validation_errors"), list):
            return self.payload["validation_errors"]
        return []


def _safe_filename(name: str) -> str:
    cleaned = re.sub(r'["\r\n\\]', "_", os.path.basename(name or "upload.bin")).strip()
    return cleaned or "upload.bin"


class TapisClient:
    def __init__(
        self,
        base_url: str = "http://localhost:8080",
        *,
        token: str = "",
        username: str = "",
        timeout: float = 60.0,
    ) -> None:
        self.base_url = base_url.rstrip("/")
        self.token = token.strip()
        self.username = username.strip()
        self.timeout = timeout

    # ---- Health & Metrics ----

    def health(self) -> dict[str, Any]:
        return self._json_request("GET", "/api/v1/health")

    def metrics(self, pipeline: str = "") -> dict[str, Any]:
        qs = f"?{urllib.parse.urlencode({'pipeline': pipeline})}" if pipeline else ""
        return self._json_request("GET", f"/api/v1/metrics{qs}")

    # ---- Pipelines & Templates ----

    def list_pipelines(self) -> dict[str, Any]:
        return self._json_request("GET", "/api/v1/pipelines")

    def upsert_pipeline(self, yaml_text: str) -> dict[str, Any]:
        return self._json_request("POST", "/api/v1/pipelines", {"yaml": yaml_text})

    def delete_pipeline(self, name: str) -> dict[str, Any]:
        return self._json_request("DELETE", f"/api/v1/pipelines/{urllib.parse.quote(name, safe='')}")

    def dry_run(
        self,
        yaml_text: str,
        *,
        file_path: str | None = None,
        file_bytes: bytes | None = None,
        filename: str = "sample.pdf",
    ) -> dict[str, Any]:
        if file_path is not None:
            filename = os.path.basename(file_path)
            with open(file_path, "rb") as f:
                file_bytes = f.read()
        if file_bytes is not None:
            return self._multipart_request(
                "/api/v1/pipelines/dry-run",
                filename=filename,
                raw=file_bytes,
                fields={"yaml": yaml_text},
                timeout=max(self.timeout, 90.0),
            )
        return self._json_request("POST", "/api/v1/pipelines/dry-run", {"yaml": yaml_text, "use_sample": True})

    def list_templates(self) -> dict[str, Any]:
        return self._json_request("GET", "/api/v1/templates")

    # ---- Ingestion & Exports ----

    def ingest_file(
        self,
        pipeline: str,
        file_path: str,
        *,
        split: bool = False,
        async_mode: bool = False,
    ) -> dict[str, Any]:
        with open(file_path, "rb") as f:
            raw = f.read()
        return self.ingest_bytes(
            pipeline,
            os.path.basename(file_path),
            raw,
            split=split,
            async_mode=async_mode,
        )

    def ingest_bytes(
        self,
        pipeline: str,
        filename: str,
        raw: bytes,
        *,
        split: bool = False,
        async_mode: bool = False,
    ) -> dict[str, Any]:
        params: dict[str, str] = {}
        if split:
            params["split"] = "true"
        if async_mode:
            params["async"] = "true"
        qs = f"?{urllib.parse.urlencode(params)}" if params else ""
        path = f"/api/v1/pipelines/{urllib.parse.quote(pipeline, safe='')}/ingest{qs}"
        return self._multipart_request(path, filename=filename, raw=raw, timeout=max(self.timeout, 90.0))

    def route_ingest(
        self,
        *,
        file_path: str | None = None,
        filename: str = "upload.bin",
        raw: bytes | None = None,
        split: bool = False,
    ) -> dict[str, Any]:
        if file_path is not None:
            filename = os.path.basename(file_path)
            with open(file_path, "rb") as f:
                raw = f.read()
        if raw is None:
            raise ValueError("either file_path or raw bytes must be provided")
        qs = "?split=true" if split else ""
        return self._multipart_request(
            f"/api/v1/route/ingest{qs}",
            filename=filename,
            raw=raw,
            timeout=max(self.timeout, 90.0),
        )

    def load_sample(self, pipeline: str) -> dict[str, Any]:
        path = f"/api/v1/pipelines/{urllib.parse.quote(pipeline, safe='')}/sample"
        return self._json_request("POST", path)

    def export_pipeline(self, pipeline: str, fmt: str = "csv_flat", status: str = "") -> str:
        params: dict[str, str] = {"format": fmt}
        if status:
            params["status"] = status
        qs = urllib.parse.urlencode(params)
        path = f"/api/v1/pipelines/{urllib.parse.quote(pipeline, safe='')}/export?{qs}"
        return self._raw_request("GET", path).decode("utf-8")

    # ---- Documents & Visual HITL Review ----

    def list_documents(self, pipeline: str = "", status: str = "", limit: int = 0) -> dict[str, Any]:
        params: dict[str, str] = {}
        if pipeline:
            params["pipeline"] = pipeline
        if status:
            params["status"] = status
        if limit > 0:
            params["limit"] = str(limit)
        qs = f"?{urllib.parse.urlencode(params)}" if params else ""
        return self._json_request("GET", f"/api/v1/documents{qs}")

    def get_document(self, document_id: str) -> dict[str, Any]:
        return self._json_request("GET", f"/api/v1/documents/{urllib.parse.quote(document_id, safe='')}")

    def get_document_file(self, document_id: str) -> bytes:
        return self._raw_request("GET", f"/api/v1/documents/{urllib.parse.quote(document_id, safe='')}/file")

    def get_document_preview(self, document_id: str) -> dict[str, Any]:
        return self._json_request("GET", f"/api/v1/documents/{urllib.parse.quote(document_id, safe='')}/preview")

    def approve(
        self,
        document_id: str,
        data: dict[str, Any],
        note: str = "",
        reviewer: str = "python-sdk",
        *,
        force: bool = False,
        save_memory: bool = False,
    ) -> dict[str, Any]:
        path = f"/api/v1/documents/{urllib.parse.quote(document_id, safe='')}/approve"
        return self._json_request(
            "POST",
            path,
            {
                "data": data,
                "note": note,
                "reviewer": reviewer,
                "force": force,
                "save_memory": save_memory,
            },
        )

    def reject(self, document_id: str, reason: str, reviewer: str = "python-sdk") -> dict[str, Any]:
        path = f"/api/v1/documents/{urllib.parse.quote(document_id, safe='')}/reject"
        return self._json_request("POST", path, {"reason": reason, "reviewer": reviewer})

    def reextract(self, document_id: str, model: str = "") -> dict[str, Any]:
        path = f"/api/v1/documents/{urllib.parse.quote(document_id, safe='')}/reextract"
        return self._json_request("POST", path, {"model": model}, timeout=max(self.timeout, 90.0))

    def retry_delivery(self, document_id: str) -> dict[str, Any]:
        path = f"/api/v1/documents/{urllib.parse.quote(document_id, safe='')}/retry-delivery"
        return self._json_request("POST", path)

    # ---- Deliveries & Vendor Learning Rules ----

    def list_deliveries(self, pipeline: str = "") -> dict[str, Any]:
        qs = f"?{urllib.parse.urlencode({'pipeline': pipeline})}" if pipeline else ""
        return self._json_request("GET", f"/api/v1/deliveries{qs}")

    def list_corrections(self, pipeline: str = "") -> dict[str, Any]:
        qs = f"?{urllib.parse.urlencode({'pipeline': pipeline})}" if pipeline else ""
        return self._json_request("GET", f"/api/v1/corrections{qs}")

    def delete_correction(self, correction_id: int | str) -> dict[str, Any]:
        return self._json_request(
            "DELETE", f"/api/v1/corrections/{urllib.parse.quote(str(correction_id), safe='')}"
        )

    # ---- Golden Evals ----

    def list_eval_runs(self, pipeline: str = "") -> dict[str, Any]:
        qs = f"?{urllib.parse.urlencode({'pipeline': pipeline})}" if pipeline else ""
        return self._json_request("GET", f"/api/v1/eval/runs{qs}")

    def run_eval(self, pipeline: str, provider: str = "", model: str = "", limit: int = 50) -> dict[str, Any]:
        return self._json_request(
            "POST",
            "/api/v1/eval/run",
            {"pipeline": pipeline, "provider": provider, "model": model, "limit": limit},
            timeout=max(self.timeout, 120.0),
        )

    # ---- Settings & Compliance (Admin) ----

    def get_settings(self) -> dict[str, Any]:
        return self._json_request("GET", "/api/v1/settings")

    def save_settings(self, payload: dict[str, Any]) -> dict[str, Any]:
        return self._json_request("PUT", "/api/v1/settings", payload)

    def test_provider(
        self,
        provider: str = "",
        model: str = "",
        reasoning_effort: str = "",
    ) -> dict[str, Any]:
        return self._json_request(
            "POST",
            "/api/v1/settings/test",
            {"provider": provider, "model": model, "reasoning_effort": reasoning_effort},
        )

    def list_providers(self) -> dict[str, Any]:
        return self._json_request("GET", "/api/v1/providers")

    def fetch_live_models(self, provider: str = "", api_base: str = "", api_key: str = "") -> dict[str, Any]:
        return self._json_request(
            "POST",
            "/api/v1/settings/models",
            {"provider": provider, "api_base": api_base, "api_key": api_key},
        )

    def test_alert(self, webhook_url: str = "") -> dict[str, Any]:
        return self._json_request("POST", "/api/v1/settings/test-alert", {"url": webhook_url})

    def purge_expired(self) -> dict[str, Any]:
        return self._json_request("POST", "/api/v1/compliance/purge-expired")

    # ---- Tamper-Evident Audit Ledger & Readiness ----

    def readyz(self) -> dict[str, Any]:
        return self._json_request("GET", "/api/v1/readyz")

    def verify_audit_chain(self) -> dict[str, Any]:
        try:
            return self._json_request("GET", "/api/v1/audit/verify")
        except TapisAPIError as exc:
            if exc.status_code == 409 and isinstance(exc.payload, dict):
                return exc.payload
            raise

    def get_pipeline_insights(self, pipeline: str) -> dict[str, Any]:
        return self._json_request(
            "GET", f"/api/v1/pipelines/{urllib.parse.quote(pipeline, safe='')}/insights"
        )

    def optimize_instructions(
        self,
        pipeline: str,
        provider: str = "",
        model: str = "",
        reasoning_effort: str = "",
    ) -> dict[str, Any]:
        return self._json_request(
            "POST",
            f"/api/v1/pipelines/{urllib.parse.quote(pipeline, safe='')}/optimize-instructions",
            {"provider": provider, "model": model, "reasoning_effort": reasoning_effort},
            timeout=max(self.timeout, 120.0),
        )

    def draft_pipeline(
        self,
        description: str = "",
        file_path: str | Path | None = None,
        provider: str = "",
        model: str = "",
        reasoning_effort: str = "",
        local_only: bool = False,
    ) -> dict[str, Any]:
        if file_path is not None:
            p = Path(file_path)
            fields = {
                k: v
                for k, v in {
                    "description": description,
                    "provider": provider,
                    "model": model,
                    "reasoning_effort": reasoning_effort,
                    "local_only": "true" if local_only else "",
                }.items()
                if v
            }
            return self._multipart_request(
                "/api/v1/pipelines/draft",
                filename=p.name,
                raw=p.read_bytes(),
                fields=fields,
                timeout=max(self.timeout, 120.0),
            )
        return self._json_request(
            "POST",
            "/api/v1/pipelines/draft",
            {
                "description": description,
                "provider": provider,
                "model": model,
                "reasoning_effort": reasoning_effort,
                "local_only": local_only,
            },
            timeout=max(self.timeout, 120.0),
        )

    def list_audit_events(self, pipeline: str = "", document_id: str = "", limit: int = 0) -> dict[str, Any]:
        params: dict[str, str] = {}
        if pipeline:
            params["pipeline"] = pipeline
        if document_id:
            params["document_id"] = document_id
        if limit > 0:
            params["limit"] = str(limit)
        qs = f"?{urllib.parse.urlencode(params)}" if params else ""
        return self._json_request("GET", f"/api/v1/audit/events{qs}")

    # ---- Internal HTTP helpers ----

    def _auth_headers(self, extra: dict[str, str] | None = None) -> dict[str, str]:
        headers = dict(extra or {})
        if self.token:
            if self.username:
                headers["X-Tapis-Token"] = self.token
                headers["X-Tapis-User"] = self.username
            else:
                headers["Authorization"] = f"Bearer {self.token}"
        return headers

    def _raw_request(
        self,
        method: str,
        path: str,
        *,
        data: bytes | None = None,
        headers: dict[str, str] | None = None,
        timeout: float | None = None,
    ) -> bytes:
        req = urllib.request.Request(
            self.base_url + path,
            data=data,
            method=method,
            headers=self._auth_headers(headers),
        )
        try:
            with urllib.request.urlopen(req, timeout=timeout or self.timeout) as resp:
                return resp.read()
        except urllib.error.HTTPError as exc:
            body = exc.read().decode("utf-8", errors="replace")
            payload: Any = None
            msg = body.strip() or exc.reason
            if body:
                try:
                    payload = json.loads(body)
                    if isinstance(payload, dict) and isinstance(payload.get("error"), str):
                        msg = payload["error"]
                except json.JSONDecodeError:
                    pass
            raise TapisAPIError(exc.code, msg, payload) from exc

    def _json_request(
        self,
        method: str,
        path: str,
        payload: dict[str, Any] | None = None,
        *,
        timeout: float | None = None,
    ) -> dict[str, Any]:
        data = json.dumps(payload).encode("utf-8") if payload is not None else None
        headers = {"Content-Type": "application/json"} if data is not None else {}
        raw = self._raw_request(method, path, data=data, headers=headers, timeout=timeout)
        return json.loads(raw.decode("utf-8"))

    def _multipart_request(
        self,
        path: str,
        *,
        filename: str,
        raw: bytes,
        fields: dict[str, str] | None = None,
        timeout: float | None = None,
    ) -> dict[str, Any]:
        safe_name = _safe_filename(filename)
        ctype = mimetypes.guess_type(safe_name)[0] or "application/octet-stream"
        boundary = f"----TapisBoundary{uuid.uuid4().hex}"
        chunks: list[bytes] = []
        for k, v in (fields or {}).items():
            safe_k = re.sub(r'["\r\n\\]', "_", k)
            chunks.append(
                f'--{boundary}\r\nContent-Disposition: form-data; name="{safe_k}"\r\n\r\n{v}\r\n'.encode("utf-8")
            )
        chunks.append(
            (
                f"--{boundary}\r\n"
                f'Content-Disposition: form-data; name="file"; filename="{safe_name}"\r\n'
                f"Content-Type: {ctype}\r\n\r\n"
            ).encode("utf-8")
        )
        chunks.append(raw)
        chunks.append(f"\r\n--{boundary}--\r\n".encode("utf-8"))
        body = b"".join(chunks)
        resp_raw = self._raw_request(
            "POST",
            path,
            data=body,
            headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
            timeout=timeout,
        )
        return json.loads(resp_raw.decode("utf-8"))
