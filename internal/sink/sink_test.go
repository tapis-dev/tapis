package sink

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSONLSinkIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.jsonl")
	s := NewJSONL(path)

	for i := 0; i < 2; i++ {
		res, err := s.Deliver(context.Background(), "pipe:abc:inv1", map[string]any{"total": 100})
		if err != nil {
			t.Fatalf("Deliver %d: %v", i, err)
		}
		if res.StatusCode != 200 {
			t.Fatalf("expected 200, got %d", res.StatusCode)
		}
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 idempotent line, got %d", len(lines))
	}
}

func TestWebhookSink(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("Idempotency-Key")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	w := NewWebhook(srv.URL, nil)
	res, err := w.Deliver(context.Background(), "k1", map[string]any{"total": 42})
	if err != nil {
		t.Fatalf("Deliver: %v", err)
	}
	if gotKey != "k1" || res.StatusCode != 202 {
		t.Fatalf("unexpected webhook result: key=%q res=%+v", gotKey, res)
	}
}
