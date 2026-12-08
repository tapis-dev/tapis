package validator

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/pathguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
)

const (
	defaultWebhookTimeoutMS = 5000
	maxWebhookTimeoutMS     = 15000
)

type webhookRequest struct {
	Pipeline string         `json:"pipeline"`
	Rule     string         `json:"rule"`
	Field    string         `json:"field,omitempty"`
	Data     map[string]any `json:"data"`
}

type webhookResponse struct {
	Valid   bool   `json:"valid"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message,omitempty"`
}

func evalWebhook(ctx context.Context, pipelineName string, rule pipeline.ValidatorRule, data map[string]any, localOnly bool, client *http.Client) []plugin.ValidationError {
	if ctx == nil {
		ctx = context.Background()
	}
	if localOnly && !netguard.IsLoopbackURL(rule.URL) {
		return webhookFailure(rule, fmt.Sprintf("compliance.local_only blocks remote webhook validator %q", rule.URL))
	}
	timeoutMS := rule.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = defaultWebhookTimeoutMS
	}
	if timeoutMS > maxWebhookTimeoutMS {
		timeoutMS = maxWebhookTimeoutMS
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	bodyBytes, err := json.Marshal(webhookRequest{
		Pipeline: pipelineName,
		Rule:     rule.Name,
		Field:    rule.Field,
		Data:     data,
	})
	if err != nil {
		return webhookFailure(rule, fmt.Sprintf("marshal webhook payload: %v", err))
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, strings.TrimSpace(rule.URL), bytes.NewReader(bodyBytes))
	if err != nil {
		return webhookFailure(rule, fmt.Sprintf("build webhook request: %v", err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Tapis-Validator/1.0")

	for hdr, envName := range rule.HeadersEnv {
		hdrName := strings.TrimSpace(hdr)
		if hdrName == "" || strings.ContainsAny(hdrName, "\r\n:") {
			return webhookFailure(rule, fmt.Sprintf("invalid headers_env header name %q", hdr))
		}
		lowerHdr := strings.ToLower(hdrName)
		if lowerHdr == "host" || lowerHdr == "content-length" || lowerHdr == "transfer-encoding" {
			return webhookFailure(rule, fmt.Sprintf("header %q cannot be overridden via headers_env", hdrName))
		}
		val, err := pathguard.ResolveSecretEnv(envName)
		if err != nil {
			return webhookFailure(rule, err.Error())
		}
		if val = strings.TrimSpace(val); val != "" {
			if strings.ContainsAny(val, "\r\n") {
				return webhookFailure(rule, fmt.Sprintf("headers_env[%q] contains invalid newline characters", hdrName))
			}
			req.Header.Set(hdrName, val)
		}
	}

	if envName := strings.TrimSpace(rule.SecretEnv); envName != "" {
		secret, err := pathguard.ResolveSecretEnv(envName)
		if err != nil {
			return webhookFailure(rule, err.Error())
		}
		if secret = strings.TrimSpace(secret); secret != "" {
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write(bodyBytes)
			req.Header.Set("X-Tapis-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
	}

	httpClient := client
	if httpClient == nil {
		httpClient = netguard.SafeHTTPClient(time.Duration(timeoutMS) * time.Millisecond)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return webhookFailure(rule, fmt.Sprintf("external compliance webhook unreachable: %v", err))
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return webhookFailure(rule, fmt.Sprintf("read webhook response: %v", err))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return webhookFailure(rule, fmt.Sprintf("external compliance webhook returned HTTP %d", resp.StatusCode))
	}

	var parsed webhookResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return webhookFailure(rule, fmt.Sprintf("invalid webhook JSON response: %v", err))
	}
	if parsed.Valid {
		return nil
	}

	field := strings.TrimSpace(parsed.Field)
	if field == "" {
		field = rule.Field
	}
	if field == "" {
		field = rule.Name
	}
	msg := fallbackMsg(parsed.Message, fallbackMsg(rule.Message, "External compliance check rejected this document"))
	return []plugin.ValidationError{{
		Rule:    rule.Name,
		Field:   field,
		Message: msg,
	}}
}

func webhookFailure(rule pipeline.ValidatorRule, detail string) []plugin.ValidationError {
	if rule.FailOpen {
		return nil
	}
	field := rule.Field
	if field == "" {
		field = rule.Name
	}
	return []plugin.ValidationError{{
		Rule:    rule.Name,
		Field:   field,
		Message: fmt.Sprintf("%s (%s)", fallbackMsg(rule.Message, "External compliance check unavailable"), detail),
	}}
}
