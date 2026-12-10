package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tapis-dev/tapis/internal/alerts"
	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/eval"
	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/sink"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/webui"
	"github.com/tapis-dev/tapis/templates"
)

const maxUploadBytes = 25 << 20 // 25 MiB

// Server exposes the Tapis REST API and embedded Visual HITL Review UI.
type Server struct {
	store        store.Repository
	engine       *engine.Engine
	version      string
	authToken    string
	users        []UserAccount
	loginLimiter *loginRateLimiter
	events       *eventHub
	mux          *http.ServeMux
	reqTotal         atomic.Int64
	reqErrors        atomic.Int64
	reqAuthFails     atomic.Int64
	auditCacheMu     sync.Mutex
	auditCacheAt     time.Time
	auditCacheValid  int
	auditCacheEvents int
}

func NewServer(st store.Repository, eng *engine.Engine, version string) *Server {
	s := &Server{
		store:        st,
		engine:       eng,
		version:      version,
		loginLimiter: newLoginRateLimiter(),
		events:       newEventHub(),
		mux:          http.NewServeMux(),
	}
	if eng != nil {
		eng.SetEventHook(func(eventType, pipelineName, docID string) {
			s.events.publish(LiveEvent{
				Type:       eventType,
				Pipeline:   pipelineName,
				DocumentID: docID,
			})
		})
	}
	s.registerRoutes()
	return s
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if reqID == "" || len(reqID) > 64 {
			reqID = generateRequestID()
		}
		w.Header().Set("X-Request-ID", reqID)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if !strings.HasSuffix(r.URL.Path, "/file") {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; worker-src 'self' blob:; connect-src 'self'; object-src 'none'; frame-ancestors 'self'")
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			s.reqTotal.Add(1)
			if rec.status >= 500 {
				s.reqErrors.Add(1)
			}
			logAPIRequest(reqID, r, rec.status, time.Since(start))
		}()

		if strings.HasPrefix(r.URL.Path, "/api/v1/") {
			if !checkBrowserCSRF(r) {
				writeError(rec, http.StatusForbidden, "cross-site request blocked by CSRF policy")
				return
			}
			if !isPublicAPIPath(r.URL.Path) && !s.isAuthenticated(r) {
				s.reqAuthFails.Add(1)
				ip := clientIP(r)
				now := time.Now()
				if s.loginLimiter != nil {
					if s.loginLimiter.isLocked("api:"+ip, now) || !s.loginLimiter.allowIP("api:"+ip, now) {
						writeError(rec, http.StatusTooManyRequests, "too many unauthorized requests; please wait before retrying")
						return
					}
					if r.Header.Get("Authorization") != "" || r.Header.Get("X-Tapis-Token") != "" {
						s.loginLimiter.recordFailure("api:"+ip, now)
					}
				}
				rec.Header().Set("WWW-Authenticate", `Bearer realm="tapis"`)
				writeError(rec, http.StatusUnauthorized, "authentication required")
				return
			}
		}
		s.mux.ServeHTTP(rec, r)
	})
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/readyz", s.handleReadyz)
	s.mux.HandleFunc("GET /api/v1/metrics/prometheus", s.handlePrometheusMetrics)
	s.mux.HandleFunc("GET /api/v1/openapi.json", s.handleOpenAPIJSON)
	s.mux.HandleFunc("GET /api/v1/openapi.yaml", s.handleOpenAPIYAML)
	s.mux.HandleFunc("GET /api/v1/events", s.handleEvents)
	s.mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("GET /api/v1/pipelines", s.handleListPipelines)
	s.mux.HandleFunc("GET /api/v1/templates", s.handleListTemplates)
	s.mux.HandleFunc("GET /api/v1/providers", s.handleListProviders)
	s.mux.HandleFunc("POST /api/v1/pipelines", s.handleUpsertPipeline)
	s.mux.HandleFunc("POST /api/v1/pipelines/dry-run", s.handleDryRunPipeline)
	s.mux.HandleFunc("POST /api/v1/pipelines/draft", s.handleDraftPipeline)
	s.mux.HandleFunc("DELETE /api/v1/pipelines/{name}", s.handleDeletePipeline)
	s.mux.HandleFunc("GET /api/v1/metrics", s.handleMetrics)
	s.mux.HandleFunc("POST /api/v1/route/ingest", s.handleRouteIngest)
	s.mux.HandleFunc("POST /api/v1/route/inbound-telegram", s.handleInboundTelegram)
	s.mux.HandleFunc("GET /api/v1/route/inbound-whatsapp", s.handleWhatsAppVerify)
	s.mux.HandleFunc("POST /api/v1/route/inbound-whatsapp", s.handleInboundWhatsApp)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/ingest", s.handleIngest)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/inbound-email", s.handleInboundEmail)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/inbound-telegram", s.handleInboundTelegram)
	s.mux.HandleFunc("GET /api/v1/pipelines/{name}/inbound-whatsapp", s.handleWhatsAppVerify)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/inbound-whatsapp", s.handleInboundWhatsApp)
	s.mux.HandleFunc("GET /api/v1/pipelines/{name}/export", s.handleExportPipeline)
	s.mux.HandleFunc("GET /api/v1/pipelines/{name}/insights", s.handlePipelineInsights)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/optimize-instructions", s.handleOptimizeInstructions)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/sample", s.handleLoadSample)
	s.mux.HandleFunc("POST /api/v1/compliance/purge-expired", s.handlePurgeExpired)
	s.mux.HandleFunc("GET /api/v1/audit/verify", s.handleAuditVerify)
	s.mux.HandleFunc("GET /api/v1/audit/events", s.handleAuditEvents)
	s.mux.HandleFunc("GET /api/v1/documents", s.handleListDocuments)
	s.mux.HandleFunc("GET /api/v1/documents/{id}", s.handleGetDocument)
	s.mux.HandleFunc("GET /api/v1/documents/{id}/file", s.handleGetDocumentFile)
	s.mux.HandleFunc("GET /api/v1/documents/{id}/preview", s.handleGetDocumentPreview)
	s.mux.HandleFunc("POST /api/v1/documents/{id}/approve", s.handleApprove)
	s.mux.HandleFunc("POST /api/v1/documents/{id}/reject", s.handleReject)
	s.mux.HandleFunc("POST /api/v1/documents/{id}/reextract", s.handleReextract)
	s.mux.HandleFunc("POST /api/v1/documents/{id}/retry-delivery", s.handleRetryDelivery)
	s.mux.HandleFunc("GET /api/v1/deliveries", s.handleListDeliveries)
	s.mux.HandleFunc("GET /api/v1/corrections", s.handleListCorrections)
	s.mux.HandleFunc("DELETE /api/v1/corrections/{id}", s.handleDeleteCorrection)
	s.mux.HandleFunc("GET /api/v1/settings", s.handleGetSettings)
	s.mux.HandleFunc("PUT /api/v1/settings", s.handleSaveSettings)
	s.mux.HandleFunc("POST /api/v1/settings/test", s.handleTestProvider)
	s.mux.HandleFunc("POST /api/v1/settings/models", s.handleFetchLiveModels)
	s.mux.HandleFunc("POST /api/v1/settings/test-alert", s.handleTestAlert)
	s.mux.HandleFunc("GET /api/v1/eval/runs", s.handleListEvalRuns)
	s.mux.HandleFunc("POST /api/v1/eval/run", s.handleRunEval)

	// Embedded Visual HITL Review Workbench
	s.mux.Handle("/", webui.Handler())
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "tapis",
		"version": s.version,
	})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.store != nil {
		if err := s.store.Ping(r.Context()); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "not_ready",
				"error":  "database unavailable",
			})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ready",
		"service": "tapis",
		"version": s.version,
	})
}

func (s *Server) cachedAuditMetrics(r *http.Request) (valid int, events int) {
	s.auditCacheMu.Lock()
	if !s.auditCacheAt.IsZero() && time.Since(s.auditCacheAt) < 30*time.Second {
		v, e := s.auditCacheValid, s.auditCacheEvents
		s.auditCacheMu.Unlock()
		return v, e
	}
	s.auditCacheMu.Unlock()

	v := 0
	e := 0
	if rep, repErr := s.store.VerifyAuditChain(r.Context()); repErr == nil {
		e = rep.TotalEvents
		if rep.Valid {
			v = 1
		}
	}
	s.auditCacheMu.Lock()
	s.auditCacheAt = time.Now()
	s.auditCacheValid = v
	s.auditCacheEvents = e
	s.auditCacheMu.Unlock()
	return v, e
}

func (s *Server) handlePrometheusMetrics(w http.ResponseWriter, r *http.Request) {
	m, err := s.store.GetMetrics(r.Context(), "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	auditValid, auditEvents := s.cachedAuditMetrics(r)
	var b strings.Builder
	b.WriteString("# HELP tapis_http_requests_total Total HTTP requests handled.\n# TYPE tapis_http_requests_total counter\n")
	fmt.Fprintf(&b, "tapis_http_requests_total %d\n", s.reqTotal.Load())
	b.WriteString("# HELP tapis_http_server_errors_total Total HTTP 5xx responses.\n# TYPE tapis_http_server_errors_total counter\n")
	fmt.Fprintf(&b, "tapis_http_server_errors_total %d\n", s.reqErrors.Load())
	b.WriteString("# HELP tapis_http_auth_failures_total Total unauthorized HTTP requests.\n# TYPE tapis_http_auth_failures_total counter\n")
	fmt.Fprintf(&b, "tapis_http_auth_failures_total %d\n", s.reqAuthFails.Load())
	b.WriteString("# HELP tapis_documents_total Total documents by status.\n# TYPE tapis_documents_total gauge\n")
	fmt.Fprintf(&b, "tapis_documents_total{status=\"all\"} %d\n", m.TotalDocuments)
	fmt.Fprintf(&b, "tapis_documents_total{status=\"needs_review\"} %d\n", m.NeedsReview)
	fmt.Fprintf(&b, "tapis_documents_total{status=\"delivered\"} %d\n", m.Delivered)
	fmt.Fprintf(&b, "tapis_documents_total{status=\"rejected\"} %d\n", m.Rejected)
	fmt.Fprintf(&b, "tapis_documents_total{status=\"delivery_failed\"} %d\n", m.DeliveryFailed)
	b.WriteString("# HELP tapis_stp_rate Straight-through auto-approval rate (0-1).\n# TYPE tapis_stp_rate gauge\n")
	fmt.Fprintf(&b, "tapis_stp_rate %.6f\n", m.STPRate)
	b.WriteString("# HELP tapis_prompt_injection_quarantined_documents Total documents quarantined by prompt_injection_guard.\n# TYPE tapis_prompt_injection_quarantined_documents gauge\n")
	fmt.Fprintf(&b, "tapis_prompt_injection_quarantined_documents %d\n", m.Quarantined)
	b.WriteString("# HELP tapis_self_corrected_documents Total documents repaired via deterministic error-feedback loop.\n# TYPE tapis_self_corrected_documents gauge\n")
	fmt.Fprintf(&b, "tapis_self_corrected_documents %d\n", m.SelfCorrected)
	b.WriteString("# HELP tapis_extraction_cost_usd_total Cumulative VLM extraction spend in USD.\n# TYPE tapis_extraction_cost_usd_total gauge\n")
	fmt.Fprintf(&b, "tapis_extraction_cost_usd_total %.6f\n", m.TotalCostUSD)
	b.WriteString("# HELP tapis_audit_chain_valid Cryptographic SHA-256 audit chain integrity (1=valid, 0=tampered).\n# TYPE tapis_audit_chain_valid gauge\n")
	fmt.Fprintf(&b, "tapis_audit_chain_valid %d\n", auditValid)
	b.WriteString("# HELP tapis_audit_events_total Total hash-chained audit events recorded.\n# TYPE tapis_audit_events_total gauge\n")
	fmt.Fprintf(&b, "tapis_audit_events_total %d\n", auditEvents)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, b.String())
}

func (s *Server) recordAPIAudit(r *http.Request, pipelineName, docID, action, actor, actorType string, details map[string]any) {
	if s.store == nil {
		return
	}
	if strings.TrimSpace(actor) == "" {
		p := s.resolvePrincipal(r)
		if p.Username != "" {
			actor = p.Username
		} else {
			actor = "local"
		}
	}
	if strings.TrimSpace(actorType) == "" {
		actorType = "human"
	}
	_, _ = s.store.AppendAuditEvent(r.Context(), store.AuditEvent{
		PipelineName: pipelineName,
		DocumentID:   docID,
		Action:       action,
		Actor:        actor,
		ActorType:    actorType,
		Details:      details,
	})
}

func (s *Server) handleListPipelines(w http.ResponseWriter, r *http.Request) {
	list := s.engine.ListPipelines()
	if !s.isAdminCaller(r) {
		redacted := make([]*pipeline.Config, len(list))
		for i, p := range list {
			redacted[i] = p.Redacted()
		}
		list = redacted
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pipelines": list,
	})
}

func (s *Server) handleListTemplates(w http.ResponseWriter, _ *http.Request) {
	list, err := templates.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"templates": list,
	})
}

func (s *Server) handleListProviders(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"providers": extractor.Catalog(),
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	pipe := strings.TrimSpace(r.URL.Query().Get("pipeline"))
	m, err := s.store.GetMetrics(r.Context(), pipe)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	pipelineName := r.PathValue("name")
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

	var filename, contentType string
	var raw []byte
	var err error

	if isMultipartRequest(r) {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "missing 'file' form field")
			return
		}
		defer file.Close()
		filename = hdr.Filename
		contentType = hdr.Header.Get("Content-Type")
		raw, err = io.ReadAll(file)
		if err != nil {
			writeError(w, http.StatusBadRequest, "read upload: "+err.Error())
			return
		}
	} else {
		filename = r.URL.Query().Get("filename")
		if filename == "" {
			filename = "upload.bin"
		}
		contentType = r.Header.Get("Content-Type")
		raw, err = io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "read body: "+err.Error())
			return
		}
	}
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = detectContentType(filename, raw)
	}

	forceAsync := strings.EqualFold(r.URL.Query().Get("async"), "true") || r.URL.Query().Get("async") == "1"
	if forceAsync {
		detail, err := s.engine.IngestAsync(r.Context(), pipelineName, filename, contentType, raw, map[string]string{
			"origin": "api_upload_async",
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		isAdmin := s.isAdminCaller(r)
		engine.SanitizeDocumentDetail(detail, isAdmin, isAdmin)
		writeJSON(w, http.StatusAccepted, map[string]any{
			"async":        true,
			"document":     detail.Document,
			"extraction":   detail.Extraction,
			"pipeline":     detail.Pipeline,
			"deduplicated": detail.Deduplicated,
		})
		return
	}

	forceSplit := strings.EqualFold(r.URL.Query().Get("split"), "true") || r.URL.Query().Get("split") == "1"
	docs, err := s.engine.IngestWithSplit(r.Context(), pipelineName, filename, contentType, raw, map[string]string{
		"origin": "api_upload",
	}, forceSplit)
	isAdmin := s.isAdminCaller(r)
	for _, d := range docs {
		engine.SanitizeDocumentDetail(d, isAdmin, isAdmin)
	}
	if err != nil {
		if len(docs) > 0 {
			writeJSON(w, http.StatusMultiStatus, map[string]any{
				"split_count": len(docs),
				"documents":   docs,
				"document":    docs[0].Document,
				"error":       err.Error(),
			})
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(docs) == 1 {
		writeJSON(w, http.StatusCreated, docs[0])
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"split_count": len(docs),
		"documents":   docs,
		"document":    docs[0].Document,
	})
}

func (s *Server) handleLoadSample(w http.ResponseWriter, r *http.Request) {
	pipelineName := r.PathValue("name")
	detail, err := s.engine.LoadSampleInvoice(r.Context(), pipelineName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	isAdmin := s.isAdminCaller(r)
	engine.SanitizeDocumentDetail(detail, isAdmin, isAdmin)
	writeJSON(w, http.StatusCreated, detail)
}

func (s *Server) handleListDocuments(w http.ResponseWriter, r *http.Request) {
	pipe := strings.TrimSpace(r.URL.Query().Get("pipeline"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	docs, err := s.store.ListDocuments(r.Context(), pipe, status, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.isAdminCaller(r) {
		for i := range docs {
			if cfg, ok := s.engine.GetPipeline(docs[i].PipelineName); ok && len(cfg.Compliance.PIIFields) > 0 {
				docs[i].FinalData = engine.MaskPII(cfg, docs[i].FinalData)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": docs})
}

func (s *Server) handleGetDocument(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("id")
	doc, err := s.store.GetDocument(r.Context(), docID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ext, _ := s.store.GetLatestExtraction(r.Context(), docID)
	cfg, _ := s.engine.GetPipeline(doc.PipelineName)
	respCfg := cfg
	if !s.isAdminCaller(r) {
		respCfg = cfg.Redacted()
		if cfg != nil && len(cfg.Compliance.PIIFields) > 0 {
			doc.FinalData = engine.MaskPII(cfg, doc.FinalData)
			if ext != nil {
				extCopy := *ext
				extCopy.Data = engine.MaskPII(cfg, ext.Data)
				ext = &extCopy
			}
		}
	}
	writeJSON(w, http.StatusOK, engine.DocumentDetail{
		Document:   doc,
		Extraction: ext,
		Pipeline:   respCfg,
	})
}

func (s *Server) handleGetDocumentFile(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("id")
	doc, err := s.store.GetDocument(r.Context(), docID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, err := s.engine.ReadBlob(r.Context(), doc.BlobPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "document blob missing")
		return
	}
	ct := doc.ContentType
	if ct == "" {
		ct = detectContentType(doc.Filename, raw)
	}
	mediaType, _, _ := mime.ParseMediaType(ct)
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if r.URL.Query().Get("preview") == "1" && (mediaType == "image/tiff" || mediaType == "image/bmp" || mediaType == "image/heic" || mediaType == "image/heif") {
		if prepared, pErr := extractor.PrepareDocumentForModel(r.Context(), plugin.RawDocument{
			Filename:    doc.Filename,
			ContentType: mediaType,
			Bytes:       raw,
		}); pErr == nil && prepared.Kind == "image" && len(prepared.Bytes) > 0 {
			w.Header().Set("Content-Type", prepared.ContentType)
			w.Header().Set("Cache-Control", "private, max-age=300")
			_, _ = w.Write(prepared.Bytes)
			return
		}
	}
	switch mediaType {
	case "application/pdf", "image/png", "image/jpeg", "image/webp", "image/gif", "text/plain":
		w.Header().Set("Content-Type", mediaType)
	case "image/svg+xml":
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("Content-Type", "image/svg+xml")
	default:
		// Prevent stored XSS from inline HTML/XHTML/XML uploads on the Tapis origin.
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("Content-Type", "application/octet-stream")
		cd := mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(doc.Filename)})
		if cd == "" {
			cd = "attachment"
		}
		w.Header().Set("Content-Disposition", cd)
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(raw)
}

func (s *Server) handleGetDocumentPreview(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("id")
	doc, err := s.store.GetDocument(r.Context(), docID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, err := s.engine.ReadBlob(r.Context(), doc.BlobPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "document blob missing")
		return
	}
	ct := doc.ContentType
	if ct == "" || ct == "application/octet-stream" {
		ct = detectContentType(doc.Filename, raw)
	}
	mediaType, _, _ := mime.ParseMediaType(ct)
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))

	if mediaType == "application/pdf" {
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":         "pdf",
			"content_type": mediaType,
			"format_label": "PDF",
		})
		return
	}
	if strings.HasPrefix(mediaType, "image/") && mediaType != "image/svg+xml" {
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":         "image",
			"content_type": mediaType,
			"format_label": strings.ToUpper(strings.TrimPrefix(mediaType, "image/")),
		})
		return
	}
	if txt, label, truncated, ok := extractor.ExtractReadableText(doc.Filename, mediaType, raw); ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":         "text",
			"content_type": mediaType,
			"format_label": label,
			"preview_text": txt,
			"truncated":    truncated,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"kind":         "binary",
		"content_type": mediaType,
		"format_label": mediaType,
	})
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("id")
	var req struct {
		Data       map[string]any `json:"data"`
		Note       string         `json:"note"`
		Reviewer   string         `json:"reviewer"`
		Force      bool           `json:"force"`
		SaveMemory *bool          `json:"save_memory"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	principal := s.resolvePrincipal(r)
	if s.authEnabled() {
		// Check both previously recorded triggers and live edited payload through the unified PolicyGuard.
		// Strip caller-supplied internal metadata (_security_flags, _qr_codes, _qr_first) and restore
		// server-owned values BEFORE policy evaluation so callers cannot forge QR or security metadata.
		var cfg *pipeline.Config
		var effectiveData map[string]any
		var latestExt *store.ExtractionRecord
		if doc, err := s.store.GetDocument(r.Context(), docID); err == nil {
			cfg, _ = s.engine.GetPipeline(doc.PipelineName)
			latestExt, _ = s.store.GetLatestExtraction(r.Context(), docID)
			src := req.Data
			if src == nil {
				src = doc.FinalData
			}
			effectiveData = make(map[string]any, len(src)+4)
			for k, v := range src {
				if strings.HasPrefix(k, "_") {
					continue
				}
				effectiveData[k] = v
			}
			for k, v := range doc.FinalData {
				if strings.HasPrefix(k, "_") {
					effectiveData[k] = v
				}
			}
			if latestExt != nil {
				for k, v := range latestExt.Data {
					if strings.HasPrefix(k, "_") {
						effectiveData[k] = v
					}
				}
			}
		}
		decision := engine.EvaluateApprovalPolicy(cfg, effectiveData, req.Force, engine.PolicyActor{
			Channel: "api",
			Role:    principal.Role,
		})
		if !decision.Allowed {
			writeError(w, http.StatusForbidden, decision.Reason)
			return
		}
		if principal.Role == "clerk" && latestExt != nil {
			for _, ve := range latestExt.ValidationErrors {
				if ve.Rule == "require_review_if" {
					writeError(w, http.StatusForbidden, "manager or admin role required to approve policy-flagged documents")
					return
				}
				if ve.Rule == "prompt_injection_guard" {
					writeError(w, http.StatusForbidden, "manager or admin role required to approve prompt-injection quarantined documents")
					return
				}
			}
		}
	}
	reviewer := strings.TrimSpace(req.Reviewer)
	if s.authEnabled() && principal.Username != "" {
		reviewer = principal.Username
	}
	saveMemory := true
	if req.SaveMemory != nil {
		saveMemory = *req.SaveMemory
	}
	detail, err := s.engine.ApproveHumanWithOptions(r.Context(), docID, engine.ApproveOptions{
		Data:       req.Data,
		Note:       req.Note,
		Reviewer:   reviewer,
		Force:      req.Force,
		SaveMemory: saveMemory,
	})
	if err != nil {
		var valErr *engine.ValidationFailedError
		if errors.As(err, &valErr) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error":             valErr.Error(),
				"validation_errors": valErr.Errors,
			})
			return
		}
		if errors.Is(err, engine.ErrAlreadyDelivered) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "document not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	isAdmin := s.isAdminCaller(r)
	engine.SanitizeDocumentDetail(detail, isAdmin, isAdmin)
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("id")
	var req struct {
		Reason   string `json:"reason"`
		Reviewer string `json:"reviewer"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	actor := strings.TrimSpace(req.Reviewer)
	if s.authEnabled() {
		if p := s.resolvePrincipal(r); p.Username != "" {
			actor = p.Username
		}
	}
	if actor == "" {
		actor = "human"
	}
	detail, err := s.engine.RejectDocumentWithActor(r.Context(), docID, req.Reason, actor, "human")
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	if errors.Is(err, engine.ErrAlreadyDelivered) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	isAdmin := s.isAdminCaller(r)
	engine.SanitizeDocumentDetail(detail, isAdmin, isAdmin)
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleReextract(w http.ResponseWriter, r *http.Request) {
	if !s.requireManagerOrAdmin(w, r) {
		return
	}
	docID := r.PathValue("id")
	var req struct {
		Model string `json:"model"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	detail, err := s.engine.Reextract(r.Context(), docID, req.Model)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pipe := ""
	if detail != nil && detail.Document != nil {
		pipe = detail.Document.PipelineName
	}
	s.recordAPIAudit(r, pipe, docID, "document_reextracted", "", "human", map[string]any{"model": req.Model})
	isAdmin := s.isAdminCaller(r)
	engine.SanitizeDocumentDetail(detail, isAdmin, isAdmin)
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleRetryDelivery(w http.ResponseWriter, r *http.Request) {
	if !s.requireManagerOrAdmin(w, r) {
		return
	}
	docID := r.PathValue("id")
	detail, err := s.engine.RetryDelivery(r.Context(), docID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	pipe := ""
	if detail != nil && detail.Document != nil {
		pipe = detail.Document.PipelineName
	}
	s.recordAPIAudit(r, pipe, docID, "delivery_retried", "", "human", map[string]any{"succeeded": err == nil})
	isAdmin := s.isAdminCaller(r)
	engine.SanitizeDocumentDetail(detail, isAdmin, isAdmin)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":    err.Error(),
			"document": detail,
		})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleListDeliveries(w http.ResponseWriter, r *http.Request) {
	pipe := strings.TrimSpace(r.URL.Query().Get("pipeline"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.store.ListDeliveries(r.Context(), pipe, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": list})
}

func (s *Server) handleListCorrections(w http.ResponseWriter, r *http.Request) {
	pipe := strings.TrimSpace(r.URL.Query().Get("pipeline"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.store.ListCorrections(r.Context(), pipe, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.isAdminCaller(r) {
		for i := range list {
			if cfg, ok := s.engine.GetPipeline(list[i].PipelineName); ok {
				list[i] = engine.SanitizeCorrectionRecord(cfg, list[i], false)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"corrections": list})
}

func (s *Server) handleDeleteCorrection(w http.ResponseWriter, r *http.Request) {
	if !s.requireManagerOrAdmin(w, r) {
		return
	}
	id := r.PathValue("id")
	err := s.store.DeleteCorrection(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "correction not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAPIAudit(r, "", "", "correction_deleted", "", "human", map[string]any{"correction_id": id})
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleUpsertPipeline(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var req struct {
		YAML string `json:"yaml"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	cfg, err := pipeline.Parse([]byte(req.YAML))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := s.engine.RegisterPipeline(r.Context(), cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAPIAudit(r, cfg.Pipeline, "", "pipeline_upserted", "", "human", map[string]any{"version": cfg.Version})
	writeJSON(w, http.StatusOK, map[string]any{"pipeline": cfg})
}

func (s *Server) handleDeletePipeline(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	name := r.PathValue("name")
	err := s.engine.DeletePipeline(r.Context(), name)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "pipeline not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAPIAudit(r, name, "", "pipeline_deleted", "", "human", nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
}

// handleInboundEmail accepts Postmark / Resend / Mailgun / generic JSON webhooks containing base64 attachments.
func (s *Server) handleInboundEmail(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInboundWebhook(w, r, "INBOUND_EMAIL_SECRET", "X-Tapis-Webhook-Secret") {
		return
	}
	pipelineName := r.PathValue("name")
	cfg, ok := s.engine.GetPipeline(pipelineName)
	if !ok {
		writeError(w, http.StatusNotFound, "pipeline not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

	var req struct {
		From        string `json:"from"`
		FromCap     string `json:"From"`
		Subject     string `json:"subject"`
		SubjectCap  string `json:"Subject"`
		TextBody    string `json:"text"`
		TextBodyCap string `json:"TextBody"`
		HTMLBody    string `json:"html"`
		HTMLBodyCap string `json:"HtmlBody"`
		Attachments []struct {
			Name        string `json:"name"`
			NameCap     string `json:"Name"`
			Filename    string `json:"filename"`
			ContentType string `json:"content_type"`
			ContentCap  string `json:"ContentType"`
			Content     string `json:"content"`
			ContentCapB string `json:"Content"`
		} `json:"attachments"`
		AttachmentsCap []struct {
			Name        string `json:"Name"`
			ContentType string `json:"ContentType"`
			Content     string `json:"Content"`
		} `json:"Attachments"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid inbound email json: "+err.Error())
		return
	}

	from := req.From
	if from == "" {
		from = req.FromCap
	}
	subject := req.Subject
	if subject == "" {
		subject = req.SubjectCap
	}

	type att struct {
		name, ct, b64 string
		isBody        bool
	}
	var all []att
	for _, a := range req.Attachments {
		name := a.Filename
		if name == "" {
			name = a.Name
		}
		if name == "" {
			name = a.NameCap
		}
		ct := a.ContentType
		if ct == "" {
			ct = a.ContentCap
		}
		b64 := a.Content
		if b64 == "" {
			b64 = a.ContentCapB
		}
		if name != "" && b64 != "" {
			all = append(all, att{name: name, ct: ct, b64: b64})
		}
	}
	for _, a := range req.AttachmentsCap {
		if a.Name != "" && a.Content != "" {
			all = append(all, att{name: a.Name, ct: a.ContentType, b64: a.Content})
		}
	}
	// Support attachment-less HTML/plain-text digital receipts & notices (Postmark/Resend/Mailgun body fallback).
	if len(all) == 0 {
		htmlBody := strings.TrimSpace(req.HTMLBody)
		if htmlBody == "" {
			htmlBody = strings.TrimSpace(req.HTMLBodyCap)
		}
		textBody := strings.TrimSpace(req.TextBody)
		if textBody == "" {
			textBody = strings.TrimSpace(req.TextBodyCap)
		}
		if htmlBody != "" {
			rawBody := "From: " + from + "\nSubject: " + subject + "\n\n" + htmlBody
			all = append(all, att{
				name:   "email_body.html",
				ct:     "text/html; charset=utf-8",
				b64:    base64.StdEncoding.EncodeToString([]byte(rawBody)),
				isBody: true,
			})
		} else if textBody != "" {
			rawBody := "From: " + from + "\nSubject: " + subject + "\n\n" + textBody
			all = append(all, att{
				name:   "email_body.txt",
				ct:     "text/plain; charset=utf-8",
				b64:    base64.StdEncoding.EncodeToString([]byte(rawBody)),
				isBody: true,
			})
		}
	}
	if len(all) == 0 {
		writeError(w, http.StatusBadRequest, "no base64 attachments or email body found in inbound email payload")
		return
	}

	acceptSet := make(map[string]bool, len(cfg.Source.Accept))
	for _, ext := range cfg.Source.Accept {
		e := strings.ToLower(strings.TrimSpace(ext))
		if e != "" {
			if !strings.HasPrefix(e, ".") {
				e = "." + e
			}
			acceptSet[e] = true
		}
	}

	const maxInboundEmailAttachments = 25
	if len(all) > maxInboundEmailAttachments {
		all = all[:maxInboundEmailAttachments]
	}

	ingested := make([]*engine.DocumentDetail, 0, len(all))
	var attErrors []string
	for _, a := range all {
		if len(acceptSet) > 0 && !a.isBody {
			ext := strings.ToLower(filepath.Ext(a.name))
			if !acceptSet[ext] {
				continue
			}
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(a.b64))
		if err != nil {
			attErrors = append(attErrors, a.name+": invalid base64")
			continue
		}
		ct := a.ct
		if ct == "" {
			ct = detectContentType(a.name, raw)
		}
		docs, err := s.engine.IngestWithSplit(r.Context(), pipelineName, a.name, ct, raw, map[string]string{
			"origin":  "inbound_email_webhook",
			"from":    from,
			"subject": subject,
		}, false)
		if len(docs) > 0 {
			ingested = append(ingested, docs...)
		}
		if err != nil {
			attErrors = append(attErrors, a.name+": "+err.Error())
		}
	}
	if len(ingested) == 0 && len(attErrors) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"ingested_count": 0,
			"errors":         attErrors,
		})
		return
	}
	isAdmin := s.isAdminCaller(r)
	for _, d := range ingested {
		engine.SanitizeDocumentDetail(d, isAdmin, isAdmin)
	}
	resp := map[string]any{
		"ingested_count": len(ingested),
		"documents":      ingested,
	}
	if len(attErrors) > 0 {
		resp["errors"] = attErrors
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	spend, _ := s.store.MonthlySpendUSD(r.Context())
	detectedEnvs := make([]string, 0)
	hasCompatEnv := os.Getenv("TAPIS_API_KEY") != ""
	for _, p := range extractor.Catalog() {
		if p.EnvKey != "" && strings.TrimSpace(os.Getenv(p.EnvKey)) != "" {
			detectedEnvs = append(detectedEnvs, p.ID)
			if p.Protocol == "openai_compat" {
				hasCompatEnv = true
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"default_provider":          cfg.DefaultProvider,
		"api_base":                  cfg.APIBase,
		"api_model":                 cfg.APIModel,
		"fallback_model":            cfg.FallbackModel,
		"reasoning_effort":          cfg.ReasoningEffort,
		"fallback_reasoning_effort": cfg.FallbackReasoningEffort,
		"monthly_cap_usd":           cfg.MonthlyCapUSD,
		"monthly_spend_usd":         spend,
		"alert_webhook_url":         cfg.AlertWebhookURL,
		"public_base_url":           cfg.PublicBaseURL,
		"keys_encrypted_at_rest":    store.SecretBoxEncryptionEnabled(),
		"has_api_key":               cfg.APIKey != "" || hasCompatEnv,
		"has_gemini_key":            cfg.GeminiKey != "" || os.Getenv("GEMINI_API_KEY") != "" || os.Getenv("GOOGLE_API_KEY") != "",
		"has_anthropic_key":         cfg.AnthropicKey != "" || os.Getenv("ANTHROPIC_API_KEY") != "",
		"detected_env_providers":    detectedEnvs,
	})
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	existing, _ := s.store.GetSettings(r.Context())
	var req store.RuntimeSettings
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	// Preserve existing secrets when omitted in UI updates.
	if req.APIKey == "" {
		req.APIKey = existing.APIKey
	}
	if req.GeminiKey == "" {
		req.GeminiKey = existing.GeminiKey
	}
	if req.AnthropicKey == "" {
		req.AnthropicKey = existing.AnthropicKey
	}
	normEffort, err := extractor.NormalizeReasoningEffort(req.ReasoningEffort)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ReasoningEffort = normEffort
	normFbEffort, err := extractor.NormalizeReasoningEffort(req.FallbackReasoningEffort)
	if err != nil {
		writeError(w, http.StatusBadRequest, "fallback_"+err.Error())
		return
	}
	req.FallbackReasoningEffort = normFbEffort
	if err := s.store.SaveSettings(r.Context(), req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAPIAudit(r, "", "", "settings_updated", "", "human", map[string]any{
		"default_provider":          req.DefaultProvider,
		"api_model":                 req.APIModel,
		"fallback_model":            req.FallbackModel,
		"reasoning_effort":          req.ReasoningEffort,
		"fallback_reasoning_effort": req.FallbackReasoningEffort,
		"monthly_cap_usd":           req.MonthlyCapUSD,
	})
	s.handleGetSettings(w, r)
}

func (s *Server) handleTestProvider(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var req struct {
		Provider        string `json:"provider"`
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoning_effort"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
	pipes := s.engine.ListPipelines()
	var cfg *pipeline.Config
	if len(pipes) > 0 {
		cfg = pipes[0]
	} else {
		cfg = &pipeline.Config{Pipeline: "test", Extractor: pipeline.ExtractorConfig{Provider: "demo"}}
	}
	ext, model, err := s.engine.SelectExtractorCheckedWithOptions(r.Context(), cfg, engine.ExtractorSelectOptions{
		Provider:        req.Provider,
		Model:           req.Model,
		ReasoningEffort: req.ReasoningEffort,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := ext.Extract(r.Context(), plugin.RawDocument{
		ID:          "probe_1",
		Pipeline:    cfg.Pipeline,
		Filename:    "probe.txt",
		ContentType: "text/plain",
		Bytes:       []byte("Vendor: Acme Corp\nInvoice: INV-001\nDate: 2026-12-01\nSubtotal: 100.00\nTax: 0.00\nTotal: 100.00"),
	}, cfg.SchemaAsMap(), nil)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":       false,
			"provider": ext.Name(),
			"model":    model,
			"error":    err.Error(),
		})
		return
	}
	if res.TokenCostUSD > 0 {
		_ = s.store.RecordUsage(r.Context(), store.UsageRecord{
			Source:       "provider_test",
			PipelineName: cfg.Pipeline,
			Model:        res.Model,
			TokenCostUSD: res.TokenCostUSD,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"provider":   ext.Name(),
		"model":      res.Model,
		"latency_ms": res.LatencyMS,
	})
}

func (s *Server) handleFetchLiveModels(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var req struct {
		Provider string `json:"provider"`
		APIBase  string `json:"api_base"`
		APIKey   string `json:"api_key"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)

	spec, baseURL, apiKey := s.engine.ResolveProviderCredentials(r.Context(), req.Provider, req.APIBase, req.APIKey)

	// Respect compliance.local_only when globally forced or all registered pipelines are air-gapped.
	allLocalOnly := engine.ForceLocalOnly()
	if !allLocalOnly {
		pipes := s.engine.ListPipelines()
		allLocalOnly = len(pipes) > 0
		for _, p := range pipes {
			if !p.Compliance.LocalOnly {
				allLocalOnly = false
				break
			}
		}
	}
	if allLocalOnly && spec.Protocol != "demo" && !netguard.IsLoopbackURL(baseURL) {
		writeError(w, http.StatusForbidden, "compliance.local_only blocks fetching remote models; use a localhost Ollama/LM Studio/vLLM endpoint")
		return
	}

	models, err := extractor.FetchLiveModels(r.Context(), spec.ID, baseURL, apiKey, nil)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":       false,
			"provider": spec.ID,
			"base_url": baseURL,
			"error":    err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"provider": spec.ID,
		"base_url": baseURL,
		"models":   models,
	})
}

func (s *Server) handleListEvalRuns(w http.ResponseWriter, r *http.Request) {
	if !s.requireManagerOrAdmin(w, r) {
		return
	}
	pipe := strings.TrimSpace(r.URL.Query().Get("pipeline"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	runs, err := s.store.ListEvalRuns(r.Context(), pipe, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleRunEval(w http.ResponseWriter, r *http.Request) {
	if !s.requireManagerOrAdmin(w, r) {
		return
	}
	var req struct {
		Pipeline string `json:"pipeline"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Limit    int    `json:"limit"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	cfg, ok := s.engine.GetPipeline(req.Pipeline)
	if !ok {
		writeError(w, http.StatusNotFound, "pipeline not found")
		return
	}
	ext, model, err := s.engine.SelectExtractorChecked(r.Context(), cfg, req.Provider, req.Model)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.engine.CheckMonthlyCap(r.Context(), ext); err != nil {
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	}
	run, err := eval.RunGolden(r.Context(), s.store, cfg, ext, model, req.Limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (s *Server) handleDryRunPipeline(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	var rawYAML, filename, contentType string
	var rawBytes []byte
	useSample := false

	if isMultipartRequest(r) {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart dry-run: "+err.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		rawYAML = r.FormValue("yaml")
		useSample = strings.EqualFold(r.FormValue("use_sample"), "true")
		if file, hdr, err := r.FormFile("file"); err == nil {
			defer file.Close()
			filename = hdr.Filename
			contentType = hdr.Header.Get("Content-Type")
			readBytes, readErr := io.ReadAll(file)
			if readErr != nil {
				writeError(w, http.StatusBadRequest, "read dry-run file: "+readErr.Error())
				return
			}
			rawBytes = readBytes
		}
	} else {
		var req struct {
			YAML        string `json:"yaml"`
			Filename    string `json:"filename"`
			ContentType string `json:"content_type"`
			FileBase64  string `json:"file_base64"`
			UseSample   bool   `json:"use_sample"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid dry-run json: "+err.Error())
			return
		}
		rawYAML = req.YAML
		filename = req.Filename
		contentType = req.ContentType
		useSample = req.UseSample
		if strings.TrimSpace(req.FileBase64) != "" {
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.FileBase64))
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid file_base64: "+err.Error())
				return
			}
			rawBytes = decoded
		}
	}
	if strings.TrimSpace(rawYAML) == "" {
		writeError(w, http.StatusBadRequest, "yaml field is required")
		return
	}
	if contentType == "" && len(rawBytes) > 0 {
		contentType = detectContentType(filename, rawBytes)
	}
	res, err := s.engine.DryRun(r.Context(), rawYAML, filename, contentType, rawBytes, useSample)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDraftPipeline(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	var req engine.DraftPipelineRequest

	if isMultipartRequest(r) {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart draft request: "+err.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		req.Description = r.FormValue("description")
		req.Provider = r.FormValue("provider")
		req.Model = r.FormValue("model")
		req.ReasoningEffort = r.FormValue("reasoning_effort")
		req.LocalOnly = strings.EqualFold(r.FormValue("local_only"), "true")
		if file, hdr, err := r.FormFile("file"); err == nil {
			defer file.Close()
			req.Filename = hdr.Filename
			req.ContentType = hdr.Header.Get("Content-Type")
			readBytes, readErr := io.ReadAll(file)
			if readErr != nil {
				writeError(w, http.StatusBadRequest, "read sample file: "+readErr.Error())
				return
			}
			req.RawBytes = readBytes
		}
	} else {
		var body struct {
			Description     string `json:"description"`
			Filename        string `json:"filename"`
			ContentType     string `json:"content_type"`
			FileBase64      string `json:"file_base64"`
			Provider        string `json:"provider"`
			Model           string `json:"model"`
			ReasoningEffort string `json:"reasoning_effort"`
			LocalOnly       bool   `json:"local_only"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid draft json: "+err.Error())
			return
		}
		req.Description = body.Description
		req.Filename = body.Filename
		req.ContentType = body.ContentType
		req.Provider = body.Provider
		req.Model = body.Model
		req.ReasoningEffort = body.ReasoningEffort
		req.LocalOnly = body.LocalOnly
		if strings.TrimSpace(body.FileBase64) != "" {
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(body.FileBase64))
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid file_base64: "+err.Error())
				return
			}
			req.RawBytes = decoded
		}
	}
	if req.ContentType == "" && len(req.RawBytes) > 0 {
		req.ContentType = detectContentType(req.Filename, req.RawBytes)
	}
	if engine.ForceLocalOnly() {
		req.LocalOnly = true
	} else if !req.LocalOnly {
		pipes := s.engine.ListPipelines()
		if len(pipes) > 0 {
			allLocal := true
			for _, p := range pipes {
				if !p.Compliance.LocalOnly {
					allLocal = false
					break
				}
			}
			if allLocal {
				req.LocalOnly = true
			}
		}
	}
	res, err := s.engine.DraftPipeline(r.Context(), req)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(strings.ToLower(err.Error()), "spend cap") {
			status = http.StatusTooManyRequests
		}
		writeError(w, status, err.Error())
		return
	}
	s.recordAPIAudit(r, res.Pipeline, "", "pipeline_draft_generated", "", "human", map[string]any{
		"model":    res.Model,
		"attempts": res.Attempts,
		"filename": req.Filename,
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePipelineInsights(w http.ResponseWriter, r *http.Request) {
	pipeName := r.PathValue("name")
	if _, ok := s.engine.GetPipeline(pipeName); !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("pipeline %q not found", pipeName))
		return
	}
	insights, err := s.engine.GetPipelineFieldInsights(r.Context(), pipeName)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	recurringCount := 0
	for _, ins := range insights {
		if ins.Recurring {
			recurringCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pipeline":        pipeName,
		"insights":        insights,
		"recurring_count": recurringCount,
	})
}

func (s *Server) handleOptimizeInstructions(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	pipeName := r.PathValue("name")
	if _, ok := s.engine.GetPipeline(pipeName); !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("pipeline %q not found", pipeName))
		return
	}
	var req engine.OptimizeInstructionsRequest
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
	res, err := s.engine.OptimizeInstructions(r.Context(), pipeName, req)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(strings.ToLower(err.Error()), "spend cap") {
			status = http.StatusTooManyRequests
		}
		writeError(w, status, err.Error())
		return
	}
	s.recordAPIAudit(r, pipeName, "", "instructions_optimized", "", "human", map[string]any{
		"already_optimal": res.AlreadyOptimal,
		"targeted_fields": res.TargetedFields,
		"model":           res.Model,
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleExportPipeline(w http.ResponseWriter, r *http.Request) {
	pipeName := r.PathValue("name")
	cfg, ok := s.engine.GetPipeline(pipeName)
	if !ok {
		writeError(w, http.StatusNotFound, "pipeline not found")
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "" {
		status = store.StatusDelivered
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "csv_flat"
	}
	if format != "csv_flat" && format != "jsonl" {
		writeError(w, http.StatusBadRequest, "unsupported export format (use csv_flat or jsonl)")
		return
	}
	docs, err := s.store.ListDocumentsForExport(r.Context(), pipeName, status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	maskNonAdmin := !s.isAdminCaller(r) && len(cfg.Compliance.PIIFields) > 0
	if format == "jsonl" {
		var buf bytes.Buffer
		for _, d := range docs {
			data := d.FinalData
			if maskNonAdmin {
				data = engine.MaskPII(cfg, data)
			}
			b, err := json.Marshal(map[string]any{
				"document_id":     d.ID,
				"idempotency_key": d.IdempotencyKey,
				"status":          d.Status,
				"data":            data,
			})
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			buf.Write(b)
			buf.WriteByte('\n')
		}
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+pipeName+`_export.jsonl"`)
		_, _ = w.Write(buf.Bytes())
		return
	}

	records := make([]sink.ExportRecord, 0, len(docs))
	for _, d := range docs {
		data := d.FinalData
		if maskNonAdmin {
			data = engine.MaskPII(cfg, data)
		}
		records = append(records, sink.ExportRecord{
			DocumentID:     d.ID,
			IdempotencyKey: d.IdempotencyKey,
			Data:           data,
		})
	}
	var buf bytes.Buffer
	// Write UTF-8 BOM so Microsoft Excel renders CJK, Arabic, and accented Latin scripts cleanly.
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	if err := sink.WriteFlatCSVBatch(&buf, cfg, records); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+pipeName+`_flat_export.csv"`)
	_, _ = w.Write(buf.Bytes())
}

func isMultipartRequest(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && strings.EqualFold(mt, "multipart/form-data")
}

// authorizeInboundWebhook verifies either provider-native webhook secret header or Tapis auth.
// When Tapis auth is disabled (localhost dev), webhooks work with zero configuration unless the
// provider secret env var is explicitly set.
func (s *Server) authorizeInboundWebhook(w http.ResponseWriter, r *http.Request, envSecret, headerName string) bool {
	want := strings.TrimSpace(os.Getenv(envSecret))
	if want != "" {
		got := strings.TrimSpace(r.Header.Get(headerName))
		if constantTimeEqual(got, want) {
			return true
		}
		if s.authEnabled() && s.isAuthenticated(r) {
			return true
		}
		writeError(w, http.StatusUnauthorized, "invalid webhook secret header "+headerName)
		return false
	}
	if !s.authEnabled() {
		return true
	}
	if s.isAuthenticated(r) {
		return true
	}
	writeError(w, http.StatusUnauthorized, "configure "+envSecret+" or authenticate with Tapis token")
	return false
}

func (s *Server) handlePurgeExpired(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	purged, err := s.engine.PurgeExpiredBlobs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAPIAudit(r, "", "", "compliance_purged", "", "human", map[string]any{"purged_blobs": purged})
	writeJSON(w, http.StatusOK, map[string]any{"purged_blobs": purged})
}

func (s *Server) handleAuditVerify(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	report, err := s.store.VerifyAuditChain(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	status := http.StatusOK
	if !report.Valid {
		status = http.StatusConflict
	}
	writeJSON(w, status, report)
}

func (s *Server) handleAuditEvents(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	pipe := strings.TrimSpace(r.URL.Query().Get("pipeline"))
	docID := strings.TrimSpace(r.URL.Query().Get("document_id"))
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	events, err := s.store.ListAuditEvents(r.Context(), pipe, docID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) handleTestAlert(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
	target := strings.TrimSpace(req.URL)
	if target == "" {
		rt, _ := s.store.GetSettings(r.Context())
		target = strings.TrimSpace(rt.AlertWebhookURL)
	}
	if target == "" {
		target = strings.TrimSpace(os.Getenv("TAPIS_ALERT_WEBHOOK_URL"))
	}
	if target == "" {
		writeError(w, http.StatusBadRequest, "alert webhook url is required")
		return
	}
	if !netguard.IsLoopbackURL(target) {
		allLocalOnly := engine.ForceLocalOnly()
		if !allLocalOnly {
			if allPipes := s.engine.ListPipelines(); len(allPipes) > 0 {
				allLocalOnly = true
				for _, p := range allPipes {
					if !p.Compliance.LocalOnly {
						allLocalOnly = false
						break
					}
				}
			}
		}
		if allLocalOnly {
			writeError(w, http.StatusForbidden, "compliance.local_only blocks remote alert webhook URLs")
			return
		}
	}
	err := alerts.Send(r.Context(), target, alerts.Event{
		Type:     "test",
		Pipeline: "system",
		Summary:  "Tapis alert webhook connectivity verified",
	}, nil)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func detectContentType(filename string, raw []byte) string {
	return extractor.DetectContentType(filename, raw)
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
