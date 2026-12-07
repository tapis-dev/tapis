package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/webui"
)

const maxUploadBytes = 25 << 20 // 25 MiB

// Server exposes the Tapis REST API and embedded Visual HITL Review UI.
type Server struct {
	store   *store.Store
	engine  *engine.Engine
	version string
	mux     *http.ServeMux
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
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/pipelines", s.handleListPipelines)
	s.mux.HandleFunc("GET /api/v1/metrics", s.handleMetrics)
	s.mux.HandleFunc("POST /api/v1/pipelines/{name}/ingest", s.handleIngest)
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
