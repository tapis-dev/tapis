package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
)

// Event describes an operational Tapis notification (e.g. delivery failure or policy review trigger).
type Event struct {
	Type         string `json:"type"` // delivery_failed | policy_review_required | test
	Pipeline     string `json:"pipeline"`
	DocumentID   string `json:"document_id,omitempty"`
	Filename     string `json:"filename,omitempty"`
	Summary      string `json:"summary"`
	Detail       string `json:"detail,omitempty"`
	WorkbenchURL string `json:"workbench_url,omitempty"`
	Timestamp    string `json:"timestamp"`
}

// Send dispatches an alert event to a Slack, Microsoft Teams, or generic JSON webhook URL.
func Send(ctx context.Context, webhookURL string, ev Event, client *http.Client) error {
	target := strings.TrimSpace(webhookURL)
	if target == "" {
		return nil
	}
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		return fmt.Errorf("alert webhook URL must start with http:// or https://")
	}
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}

	headline := fmt.Sprintf("[Tapis] %s (%s): %s", strings.ToUpper(ev.Type), ev.Pipeline, ev.Summary)
	if ev.Filename != "" {
		headline += " | file=" + ev.Filename
	}
	if ev.Detail != "" {
		headline += " | " + ev.Detail
	}
	if ev.WorkbenchURL != "" {
		headline += " | " + ev.WorkbenchURL
	}

	// Universal payload compatible with Slack (`text`), MS Teams (`text` + `title`), and custom JSON receivers (`event`).
	payload := map[string]any{
		"title": "Tapis Alert: " + ev.Pipeline,
		"text":  headline,
		"event": ev,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Tapis-Alerts/1.0")

	c := client
	if c == nil {
		c = netguard.SafeHTTPClient(8 * time.Second)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("alert webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}
