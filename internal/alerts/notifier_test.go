package alerts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendAlertWebhookPayload(t *testing.T) {
	var got map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	err := Send(context.Background(), ts.URL, Event{
		Type:       "delivery_failed",
		Pipeline:   "ap_invoice",
		DocumentID: "doc_123",
		Filename:   "inv.pdf",
		Summary:    "Webhook sink returned HTTP 502",
	}, ts.Client())
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	txt, _ := got["text"].(string)
	if !strings.Contains(txt, "DELIVERY_FAILED") || !strings.Contains(txt, "ap_invoice") {
		t.Fatalf("unexpected alert text: %q", txt)
	}
}
