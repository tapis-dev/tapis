package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/netguard"
)

var (
	validTelegramFileIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	validWhatsAppMediaRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

const (
	maxWebhookBatchMessages = 50
	maxMetaJSONBytes        = 64 << 10
)

// handleRouteIngest auto-classifies an incoming document across all registered pipelines
// and optionally splits multi-page PDF batches (?split=true).
func (s *Server) handleRouteIngest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	filename, contentType, raw, err := readUploadPayload(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	forceSplit := strings.EqualFold(r.URL.Query().Get("split"), "true") || r.URL.Query().Get("split") == "1"
	res, err := s.engine.RouteAndIngest(r.Context(), filename, contentType, raw, map[string]string{
		"origin": "auto_router",
	}, forceSplit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if res != nil {
		isAdmin := s.isAdminCaller(r)
		for _, d := range res.Documents {
			engine.SanitizeDocumentDetail(d, isAdmin, isAdmin)
		}
	}
	writeJSON(w, http.StatusCreated, res)
}

func readUploadPayload(r *http.Request) (string, string, []byte, error) {
	var filename, contentType string
	var raw []byte
	var err error

	if isMultipartRequest(r) {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			return "", "", nil, fmt.Errorf("invalid multipart upload: %w", err)
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, hdr, err := r.FormFile("file")
		if err != nil {
			return "", "", nil, fmt.Errorf("missing 'file' form field")
		}
		defer file.Close()
		filename = hdr.Filename
		contentType = hdr.Header.Get("Content-Type")
		raw, err = io.ReadAll(file)
		if err != nil {
			return "", "", nil, fmt.Errorf("read upload: %w", err)
		}
	} else {
		filename = r.URL.Query().Get("filename")
		if filename == "" {
			filename = "upload.bin"
		}
		contentType = r.Header.Get("Content-Type")
		raw, err = io.ReadAll(r.Body)
		if err != nil {
			return "", "", nil, fmt.Errorf("read body: %w", err)
		}
	}
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = detectContentType(filename, raw)
	}
	return filename, contentType, raw, nil
}

// handleInboundTelegram ingests document/photo messages posted by a Telegram Bot Webhook.
// Works both with live TELEGRAM_BOT_TOKEN downloads (file_id) and inline file_base64 for dev/authenticated tests.
func (s *Server) handleInboundTelegram(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInboundWebhook(w, r, "TELEGRAM_WEBHOOK_SECRET", "X-Telegram-Bot-Api-Secret-Token") {
		return
	}
	pipeName := strings.TrimSpace(r.PathValue("name"))
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

	var update struct {
		Message struct {
			Chat struct {
				ID int64 `json:"id"`
			} `json:"chat"`
			From struct {
				Username string `json:"username"`
			} `json:"from"`
			Caption  string `json:"caption"`
			Document *struct {
				FileID     string `json:"file_id"`
				FileName   string `json:"file_name"`
				MimeType   string `json:"mime_type"`
				FileBase64 string `json:"file_base64,omitempty"`
			} `json:"document"`
			Photo []struct {
				FileID     string `json:"file_id"`
				FileBase64 string `json:"file_base64,omitempty"`
			} `json:"photo"`
		} `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		writeError(w, http.StatusBadRequest, "invalid telegram webhook json: "+err.Error())
		return
	}

	var fileID, filename, contentType, inlineB64 string
	if update.Message.Document != nil {
		fileID = update.Message.Document.FileID
		filename = update.Message.Document.FileName
		contentType = update.Message.Document.MimeType
		inlineB64 = update.Message.Document.FileBase64
	} else if len(update.Message.Photo) > 0 {
		largest := update.Message.Photo[len(update.Message.Photo)-1]
		fileID = largest.FileID
		filename = "telegram_photo.jpg"
		contentType = "image/jpeg"
		inlineB64 = largest.FileBase64
	} else {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "reason": "no document or photo in telegram message"})
		return
	}

	var raw []byte
	var err error
	if strings.TrimSpace(inlineB64) != "" {
		if s.authEnabled() && !s.isAuthenticated(r) {
			writeError(w, http.StatusForbidden, "inline file_base64 requires Tapis authentication")
			return
		}
		raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(inlineB64))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid file_base64: "+err.Error())
			return
		}
	} else {
		if engine.ForceLocalOnly() {
			writeError(w, http.StatusForbidden, "TAPIS_FORCE_LOCAL_ONLY blocks outbound Telegram media downloads")
			return
		}
		if pipeName != "" {
			if cfg, ok := s.engine.GetPipeline(pipeName); ok && cfg.Compliance.LocalOnly {
				writeError(w, http.StatusForbidden, "compliance.local_only blocks outbound Telegram media downloads")
				return
			}
		}
		botToken := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
		if botToken == "" {
			writeError(w, http.StatusBadRequest, "TELEGRAM_BOT_TOKEN env is required to download Telegram media")
			return
		}
		raw, err = downloadTelegramFile(r.Context(), botToken, fileID)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	if filename == "" {
		filename = "telegram_upload.bin"
	}
	if contentType == "" {
		contentType = detectContentType(filename, raw)
	}
	meta := map[string]string{
		"origin":            "telegram",
		"telegram_username": update.Message.From.Username,
		"telegram_caption":  update.Message.Caption,
	}
	if pipeName == "" {
		res, err := s.engine.RouteAndIngest(r.Context(), filename, contentType, raw, meta, false)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if res != nil {
		isAdmin := s.isAdminCaller(r)
		for _, d := range res.Documents {
			engine.SanitizeDocumentDetail(d, isAdmin, isAdmin)
		}
	}
	writeJSON(w, http.StatusCreated, res)
		return
	}
	docs, err := s.engine.IngestWithSplit(r.Context(), pipeName, filename, contentType, raw, meta, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	isAdmin := s.isAdminCaller(r)
	for _, d := range docs {
		engine.SanitizeDocumentDetail(d, isAdmin, isAdmin)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ingested": len(docs), "documents": docs})
}

func downloadTelegramFile(ctx context.Context, botToken, fileID string) ([]byte, error) {
	fileID = strings.TrimSpace(fileID)
	if !validTelegramFileIDRe.MatchString(fileID) {
		return nil, fmt.Errorf("invalid telegram file_id format")
	}
	client := netguard.PublicHTTPSClient(20 * time.Second)
	getFileURL := "https://api.telegram.org/bot" + url.PathEscape(botToken) + "/getFile?file_id=" + url.QueryEscape(fileID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, getFileURL, nil)
	if err != nil {
		return nil, fmt.Errorf("telegram getFile request error")
	}
	resp, err := client.Do(req)
	if err != nil {
		// Never leak botToken embedded in *url.Error back to HTTP callers.
		return nil, fmt.Errorf("telegram getFile network error")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram getFile returned HTTP %d", resp.StatusCode)
	}
	var meta struct {
		OK     bool `json:"ok"`
		Result struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxMetaJSONBytes)).Decode(&meta); err != nil || !meta.OK || meta.Result.FilePath == "" {
		return nil, fmt.Errorf("telegram getFile failed for file_id %q", fileID)
	}
	fp := strings.TrimSpace(meta.Result.FilePath)
	if strings.HasPrefix(fp, "/") || strings.Contains(fp, "..") || strings.ContainsAny(fp, "\r\n?#") {
		return nil, fmt.Errorf("telegram returned invalid file_path")
	}
	segs := strings.Split(fp, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	dlURL := "https://api.telegram.org/file/bot" + url.PathEscape(botToken) + "/" + strings.Join(segs, "/")
	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, fmt.Errorf("telegram download request error")
	}
	dlResp, err := client.Do(dlReq)
	if err != nil {
		return nil, fmt.Errorf("telegram download network error")
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram file download returned HTTP %d", dlResp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(dlResp.Body, maxUploadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("telegram file read error")
	}
	if len(raw) > maxUploadBytes {
		return nil, fmt.Errorf("telegram file exceeds %d MiB limit", maxUploadBytes>>20)
	}
	return raw, nil
}

// handleWhatsAppVerify completes Meta WhatsApp Cloud API webhook challenge verification.
func (s *Server) handleWhatsAppVerify(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("hub.mode")
	token := r.URL.Query().Get("hub.verify_token")
	challenge := r.URL.Query().Get("hub.challenge")
	wantToken := strings.TrimSpace(os.Getenv("WHATSAPP_VERIFY_TOKEN"))
	if mode == "subscribe" && wantToken != "" && constantTimeEqual(token, wantToken) && len(challenge) <= 256 {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(challenge))
		return
	}
	writeError(w, http.StatusForbidden, "whatsapp webhook verify_token mismatch")
}

// handleInboundWhatsApp ingests image/document messages from Meta WhatsApp Cloud API webhooks.
func (s *Server) handleInboundWhatsApp(w http.ResponseWriter, r *http.Request) {
	pipeName := strings.TrimSpace(r.PathValue("name"))
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "read body: "+err.Error())
		return
	}

	secret := strings.TrimSpace(os.Getenv("WHATSAPP_APP_SECRET"))
	if secret != "" {
		gotSig := strings.TrimSpace(r.Header.Get("X-Hub-Signature-256"))
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(bodyBytes)
		wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(gotSig), []byte(wantSig)) && !(s.authEnabled() && s.isAuthenticated(r)) {
			writeError(w, http.StatusUnauthorized, "invalid whatsapp X-Hub-Signature-256")
			return
		}
	} else if s.authEnabled() && !s.isAuthenticated(r) {
		writeError(w, http.StatusUnauthorized, "configure WHATSAPP_APP_SECRET or authenticate with Tapis token")
		return
	}

	var payload struct {
		Entry []struct {
			Changes []struct {
				Value struct {
					Messages []struct {
						From  string `json:"from"`
						Type  string `json:"type"`
						Image *struct {
							ID         string `json:"id"`
							MimeType   string `json:"mime_type"`
							Caption    string `json:"caption"`
							FileBase64 string `json:"file_base64,omitempty"`
						} `json:"image"`
						Document *struct {
							ID         string `json:"id"`
							Filename   string `json:"filename"`
							MimeType   string `json:"mime_type"`
							Caption    string `json:"caption"`
							FileBase64 string `json:"file_base64,omitempty"`
						} `json:"document"`
					} `json:"messages"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.NewDecoder(bytes.NewReader(bodyBytes)).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid whatsapp webhook json: "+err.Error())
		return
	}

	ingested := make([]any, 0)
	var msgErrors []string
	processed := 0
	for _, entry := range payload.Entry {
		for _, ch := range entry.Changes {
			for _, msg := range ch.Value.Messages {
				if processed >= maxWebhookBatchMessages {
					msgErrors = append(msgErrors, "batch message limit reached")
					break
				}
				var mediaID, filename, contentType, inlineB64, caption string
				if msg.Document != nil {
					mediaID = msg.Document.ID
					filename = msg.Document.Filename
					contentType = msg.Document.MimeType
					inlineB64 = msg.Document.FileBase64
					caption = msg.Document.Caption
				} else if msg.Image != nil {
					mediaID = msg.Image.ID
					filename = "whatsapp_image.jpg"
					contentType = msg.Image.MimeType
					inlineB64 = msg.Image.FileBase64
					caption = msg.Image.Caption
				} else {
					continue
				}
				processed++

				var raw []byte
				if strings.TrimSpace(inlineB64) != "" {
					if s.authEnabled() && !s.isAuthenticated(r) {
						msgErrors = append(msgErrors, "inline file_base64 requires Tapis authentication")
						continue
					}
					raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(inlineB64))
					if err != nil {
						msgErrors = append(msgErrors, "invalid file_base64: "+err.Error())
						continue
					}
				} else {
					if engine.ForceLocalOnly() {
						msgErrors = append(msgErrors, "TAPIS_FORCE_LOCAL_ONLY blocks outbound WhatsApp media downloads")
						continue
					}
					if pipeName != "" {
						if cfg, ok := s.engine.GetPipeline(pipeName); ok && cfg.Compliance.LocalOnly {
							msgErrors = append(msgErrors, "compliance.local_only blocks outbound WhatsApp media downloads")
							continue
						}
					}
					accessToken := strings.TrimSpace(os.Getenv("WHATSAPP_ACCESS_TOKEN"))
					if accessToken == "" {
						msgErrors = append(msgErrors, "WHATSAPP_ACCESS_TOKEN env is required to download WhatsApp media")
						continue
					}
					raw, err = downloadWhatsAppMedia(r.Context(), accessToken, mediaID)
					if err != nil {
						msgErrors = append(msgErrors, err.Error())
						continue
					}
				}
				if filename == "" {
					filename = "whatsapp_upload.bin"
				}
				if contentType == "" {
					contentType = detectContentType(filename, raw)
				}
				meta := map[string]string{
					"origin":           "whatsapp",
					"whatsapp_from":    msg.From,
					"whatsapp_caption": caption,
				}
				isAdmin := s.isAdminCaller(r)
				if pipeName == "" {
					res, err := s.engine.RouteAndIngest(r.Context(), filename, contentType, raw, meta, false)
					if err != nil {
						msgErrors = append(msgErrors, err.Error())
						continue
					}
					if res != nil {
						for _, d := range res.Documents {
							engine.SanitizeDocumentDetail(d, isAdmin, isAdmin)
						}
					}
					ingested = append(ingested, res)
				} else {
					docs, err := s.engine.IngestWithSplit(r.Context(), pipeName, filename, contentType, raw, meta, false)
					for _, d := range docs {
						engine.SanitizeDocumentDetail(d, isAdmin, isAdmin)
					}
					if len(docs) > 0 {
						ingested = append(ingested, docs)
					}
					if err != nil {
						msgErrors = append(msgErrors, err.Error())
					}
				}
			}
		}
	}
	resp := map[string]any{"ingested": len(ingested), "results": ingested}
	if len(msgErrors) > 0 {
		resp["errors"] = msgErrors
	}
	if len(ingested) == 0 && len(msgErrors) > 0 {
		writeJSON(w, http.StatusBadGateway, resp)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func downloadWhatsAppMedia(ctx context.Context, accessToken, mediaID string) ([]byte, error) {
	mediaID = strings.TrimSpace(mediaID)
	if !validWhatsAppMediaRe.MatchString(mediaID) {
		return nil, fmt.Errorf("invalid whatsapp media_id format")
	}
	client := netguard.PublicHTTPSClient(20 * time.Second)
	metaReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://graph.facebook.com/v21.0/"+url.PathEscape(mediaID), nil)
	if err != nil {
		return nil, fmt.Errorf("whatsapp media lookup request error")
	}
	metaReq.Header.Set("Authorization", "Bearer "+accessToken)
	metaResp, err := client.Do(metaReq)
	if err != nil {
		return nil, fmt.Errorf("whatsapp media lookup network error")
	}
	defer metaResp.Body.Close()
	if metaResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("whatsapp media lookup returned HTTP %d", metaResp.StatusCode)
	}
	var meta struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(metaResp.Body, maxMetaJSONBytes)).Decode(&meta); err != nil || meta.URL == "" {
		return nil, fmt.Errorf("whatsapp media lookup returned no url for %q", mediaID)
	}
	parsedURL, err := url.Parse(strings.TrimSpace(meta.URL))
	if err != nil || !strings.EqualFold(parsedURL.Scheme, "https") ||
		!netguard.HostMatchesSuffix(parsedURL.Hostname(), "fbsbx.com", "whatsapp.net", "facebook.com", "fbcdn.net") {
		return nil, fmt.Errorf("whatsapp media url host is not on Meta CDN allowlist")
	}

	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("whatsapp media download request error")
	}
	dlReq.Header.Set("Authorization", "Bearer "+accessToken)
	dlResp, err := client.Do(dlReq)
	if err != nil {
		return nil, fmt.Errorf("whatsapp media download network error")
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("whatsapp media download returned HTTP %d", dlResp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(dlResp.Body, maxUploadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("whatsapp media read error")
	}
	if len(raw) > maxUploadBytes {
		return nil, fmt.Errorf("whatsapp media exceeds %d MiB limit", maxUploadBytes>>20)
	}
	return raw, nil
}
