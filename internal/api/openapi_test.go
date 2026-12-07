package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenAPIEndpointsAndDocsParity(t *testing.T) {
	// Verify docs/openapi.yaml stays byte-identical to embedded internal/api/openapi.yaml
	docsSpec, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read docs/openapi.yaml: %v", err)
	}
	if !bytes.Equal(docsSpec, openAPIYAML) {
		t.Fatalf("docs/openapi.yaml and internal/api/openapi.yaml have drifted; keep them identical")
	}

	srv := NewServer(nil, nil, "test")
	srv.SetAuthToken("strict-token")

	// 1. GET /api/v1/openapi.json is publicly readable and returns valid OpenAPI 3.1 JSON
	req := httptest.NewRequest(http.MethodGet, "/api/v1/openapi.json", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/openapi.json, got %d: %s", rec.Code, rec.Body.String())
	}
	var parsed struct {
		OpenAPI string                 `json:"openapi"`
		Paths   map[string]any         `json:"paths"`
		Info    map[string]any         `json:"info"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal openapi.json: %v", err)
	}
	if parsed.OpenAPI != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %q", parsed.OpenAPI)
	}
	if len(parsed.Paths) < 20 {
		t.Fatalf("expected comprehensive path coverage (>=20), got %d", len(parsed.Paths))
	}

	// 2. GET /api/v1/openapi.yaml is publicly readable
	reqYAML := httptest.NewRequest(http.MethodGet, "/api/v1/openapi.yaml", nil)
	recYAML := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recYAML, reqYAML)
	if recYAML.Code != http.StatusOK || !bytes.Contains(recYAML.Body.Bytes(), []byte("openapi: 3.1.0")) {
		t.Fatalf("expected valid YAML from /api/v1/openapi.yaml, got %d", recYAML.Code)
	}
}
