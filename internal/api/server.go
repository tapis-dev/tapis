package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/eval"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/plugin"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/webui"
	"github.com/tapis-dev/tapis/templates"
)

const maxUploadBytes = 25 << 20 // 25 MiB

// Server exposes the Tapis REST API and embedded Visual HITL Review UI.
type Server struct {
	store     *store.Store
	engine    *engine.Engine
	version   string
	authToken string
	mux       *http.ServeMux
}

func NewServer(st *store.Store, eng *engine.Engine, version string) *Server {
	s := &Server{
		store:   st,
		engine:  eng,
		version: version,
		mux:     http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if strings.HasPrefix(r.URL.Path, "/api/v1/") && !isPublicAPIPath(r.URL.Path) && !s.isAuthenticated(r) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="tapis"`)
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("GET /api/v1/pipelines", s.handleListPipelines)
	s.mux.HandleFunc("GET /api/v1/templates", s.handleListTemplates)
	s.mux.HandleFunc("POST /api/v1/pipelines", s.handleUpsertPipeline)
	s.mux.HandleFunc("DELETE /api/v1/pipelines/{name}", s.handleDeletePipeline)
	s.mux.HandleFunc("GET /api/v1/metrics", s.handleMetrics)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/ingest", s.handleIngest)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/inbound-email", s.handleInboundEmail)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/sample", s.handleLoadSample)
	s.mux.HandleFunc("GET /api/v1/documents", s.handleListDocuments)
	s.mux.HandleFunc("GET /api/v1/documents/{id}", s.handleGetDocument)
	s.mux.HandleFunc("GET /api/v1/documents/{id}/file", s.handleGetDocumentFile)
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

func (s *Server) handleListPipelines(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"pipelines": s.engine.ListPipelines(),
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

	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
			return
		}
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

	detail, err := s.engine.Ingest(r.Context(), pipelineName, filename, contentType, raw, map[string]string{
		"origin": "api_upload",
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (s *Server) handleLoadSample(w http.ResponseWriter, r *http.Request) {
	pipelineName := r.PathValue("name")
	detail, err := s.engine.LoadSampleInvoice(r.Context(), pipelineName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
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
	writeJSON(w, http.StatusOK, engine.DocumentDetail{
		Document:   doc,
		Extraction: ext,
		Pipeline:   cfg,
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
	raw, err := os.ReadFile(doc.BlobPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "document blob missing")
		return
	}
	ct := doc.ContentType
	if ct == "" {
		ct = detectContentType(doc.Filename, raw)
	}
	// Restrict inline SVG script execution via CSP sandbox on file preview endpoint.
	if strings.Contains(strings.ToLower(ct), "svg") {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(raw)
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("id")
	var req struct {
		Data     map[string]any `json:"data"`
		Note     string         `json:"note"`
		Reviewer string         `json:"reviewer"`
		Force    bool           `json:"force"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	detail, err := s.engine.ApproveHuman(r.Context(), docID, req.Data, req.Note, req.Reviewer, req.Force)
	if err != nil {
		var valErr *engine.ValidationFailedError
		if errors.As(err, &valErr) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error":             valErr.Error(),
				"validation_errors": valErr.Errors,
			})
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "document not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("id")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	detail, err := s.engine.RejectDocument(r.Context(), docID, req.Reason)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleReextract(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleRetryDelivery(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("id")
	detail, err := s.engine.RetryDelivery(r.Context(), docID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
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
	writeJSON(w, http.StatusOK, map[string]any{"corrections": list})
}

func (s *Server) handleDeleteCorrection(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleUpsertPipeline(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, map[string]any{"pipeline": cfg})
}

func (s *Server) handleDeletePipeline(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
}

// handleInboundEmail accepts Postmark / Resend / Mailgun / generic JSON webhooks containing base64 attachments.
func (s *Server) handleInboundEmail(w http.ResponseWriter, r *http.Request) {
	pipelineName := r.PathValue("name")
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

	var req struct {
		From        string `json:"from"`
		FromCap     string `json:"From"`
		Subject     string `json:"subject"`
		SubjectCap  string `json:"Subject"`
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

	type att struct{ name, ct, b64 string }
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
			all = append(all, att{name, ct, b64})
		}
	}
	for _, a := range req.AttachmentsCap {
		if a.Name != "" && a.Content != "" {
			all = append(all, att{a.Name, a.ContentType, a.Content})
		}
	}
	if len(all) == 0 {
		writeError(w, http.StatusBadRequest, "no base64 attachments found in inbound email payload")
		return
	}

	ingested := make([]*engine.DocumentDetail, 0, len(all))
	for _, a := range all {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(a.b64))
		if err != nil {
			continue
		}
		ct := a.ct
		if ct == "" {
			ct = detectContentType(a.name, raw)
		}
		detail, err := s.engine.Ingest(r.Context(), pipelineName, a.name, ct, raw, map[string]string{
			"origin":  "inbound_email_webhook",
			"from":    from,
			"subject": subject,
		})
		if err == nil {
			ingested = append(ingested, detail)
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ingested_count": len(ingested),
		"documents":      ingested,
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	spend, _ := s.store.MonthlySpendUSD(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"default_provider":   cfg.DefaultProvider,
		"api_base":           cfg.APIBase,
		"api_model":          cfg.APIModel,
		"monthly_cap_usd":    cfg.MonthlyCapUSD,
		"monthly_spend_usd":  spend,
		"has_api_key":        cfg.APIKey != "" || os.Getenv("TAPIS_API_KEY") != "",
		"has_gemini_key":     cfg.GeminiKey != "" || os.Getenv("GEMINI_API_KEY") != "",
		"has_anthropic_key":  cfg.AnthropicKey != "" || os.Getenv("ANTHROPIC_API_KEY") != "",
	})
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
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
	if err := s.store.SaveSettings(r.Context(), req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.handleGetSettings(w, r)
}

func (s *Server) handleTestProvider(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
	pipes := s.engine.ListPipelines()
	var cfg *pipeline.Config
	if len(pipes) > 0 {
		cfg = pipes[0]
	} else {
		cfg = &pipeline.Config{Pipeline: "test", Extractor: pipeline.ExtractorConfig{Provider: "demo"}}
	}
	ext, model := s.engine.SelectExtractor(r.Context(), cfg, req.Provider, req.Model)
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
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"provider":   ext.Name(),
		"model":      res.Model,
		"latency_ms": res.LatencyMS,
	})
}

func (s *Server) handleListEvalRuns(w http.ResponseWriter, r *http.Request) {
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
	ext, model := s.engine.SelectExtractor(r.Context(), cfg, req.Provider, req.Model)
	run, err := eval.RunGolden(r.Context(), s.store, cfg, ext, model, req.Limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func detectContentType(filename string, raw []byte) string {
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(lower, ".pdf"):
		return "application/pdf"
	case strings.HasSuffix(lower, ".png"):
		return "image/png"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	case strings.HasSuffix(lower, ".txt"):
		return "text/plain; charset=utf-8"
	default:
		return http.DetectContentType(raw)
	}
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
