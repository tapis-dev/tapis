"""Zero-dependency Python SDK for Tapis (https://tapis.dev)."""

from __future__ import annotations

import json
import mimetypes
import os
import urllib.parse
import urllib.request
import uuid
from typing import Any


class TapisClient:
    def __init__(self, base_url: str = "http://localhost:8080") -> None:
        self.base_url = base_url.rstrip("/")

    def health(self) -> dict[str, Any]:
        return self._json_request("GET", "/api/v1/health")

    def ingest_file(self, pipeline: str, file_path: str) -> dict[str, Any]:
        filename = os.path.basename(file_path)
        ctype = mimetypes.guess_type(filename)[0] or "application/octet-stream"
        with open(file_path, "rb") as f:
            raw = f.read()

        boundary = f"----TapisBoundary{uuid.uuid4().hex}"
        body = (
            f"--{boundary}\r\n"
            f'Content-Disposition: form-data; name="file"; filename="{filename}"\r\n'
            f"Content-Type: {ctype}\r\n\r\n"
        ).encode("utf-8") + raw + f"\r\n--{boundary}--\r\n".encode("utf-8")

        url = f"{self.base_url}/api/v1/pipelines/{urllib.parse.quote(pipeline)}/ingest"
        req = urllib.request.Request(
            url,
            data=body,
            method="POST",
            headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
        )
        with urllib.request.urlopen(req, timeout=60) as resp:
            return json.loads(resp.read().decode("utf-8"))

    def approve(
        self,
        document_id: str,
        data: dict[str, Any],
        note: str = "",
        reviewer: str = "python-sdk",
    ) -> dict[str, Any]:
        path = f"/api/v1/documents/{urllib.parse.quote(document_id)}/approve"
        return self._json_request("POST", path, {"data": data, "note": note, "reviewer": reviewer})

    def list_documents(self, pipeline: str = "", status: str = "") -> dict[str, Any]:
        params = {}
        if pipeline:
            params["pipeline"] = pipeline
        if status:
            params["status"] = status
        qs = f"?{urllib.parse.urlencode(params)}" if params else ""
        return self._json_request("GET", f"/api/v1/documents{qs}")

    def run_eval(self, pipeline: str, provider: str = "", model: str = "") -> dict[str, Any]:
        return self._json_request(
            "POST",
            "/api/v1/eval/run",
            {"pipeline": pipeline, "provider": provider, "model": model},
        )

    def _json_request(self, method: str, path: str, payload: dict[str, Any] | None = None) -> dict[str, Any]:
        data = json.dumps(payload).encode("utf-8") if payload is not None else None
        headers = {"Content-Type": "application/json"} if data is not None else {}
        req = urllib.request.Request(self.base_url + path, data=data, method=method, headers=headers)
        with urllib.request.urlopen(req, timeout=60) as resp:
            return json.loads(resp.read().decode("utf-8"))
