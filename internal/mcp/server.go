package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/tapis-dev/tapis/internal/ctxbundle"
	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/pathguard"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/sink"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/templates"
)

const (
	defaultProtocolVersion = "2024-11-05"
	maxMCPMessageBytes     = 10 << 20 // 10 MiB JSON-RPC frame cap
	maxMCPFileBytes        = 25 << 20 // 25 MiB local document cap
)

// Options configures safety guardrails for the Tapis MCP stdio server.
type Options struct {
	Version             string
	ReadOnly            bool     // Block all mutating tools (ingest, approve, reject) and outbound dry-run webhooks
	AllowPolicyApproval bool     // Allow MCP agents to approve require_review_if policy-flagged documents
	AllowedDirs         []string // Optional allowed filesystem roots for file_path reads (defaults to cwd + DataDir)
}

// Server exposes Tapis workflows and deterministic HITL guardrails over Model Context Protocol (stdio JSON-RPC 2.0).
type Server struct {
	store  store.Repository
	engine *engine.Engine
	opts   Options
	outMu  sync.Mutex
}

// NewServer constructs a zero-dependency Tapis MCP server backed directly by Repository and Engine.
func NewServer(st store.Repository, eng *engine.Engine, opts Options) *Server {
	if strings.TrimSpace(opts.Version) == "" {
		opts.Version = "dev"
	}
	return &Server{
		store:  st,
		engine: eng,
		opts:   opts,
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCallResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type resourceDefinition struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type resourceTemplateDefinition struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type resourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text"`
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 frames from in and writes responses to out until EOF or ctx cancellation.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), maxMCPMessageBytes)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = s.writeResponse(out, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}
		// JSON-RPC notifications omit "id" and must not receive a response.
		isNotification := len(bytes.TrimSpace(req.ID)) == 0
		resp := s.handleRequest(ctx, req)
		if isNotification || resp == nil {
			continue
		}
		if err := s.writeResponse(out, *resp); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func (s *Server) writeResponse(out io.Writer, resp rpcResponse) error {
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	s.outMu.Lock()
	defer s.outMu.Unlock()
	_, err = out.Write(b)
	return err
}

func (s *Server) handleRequest(ctx context.Context, req rpcRequest) *rpcResponse {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		proto := defaultProtocolVersion
		if p.ProtocolVersion == "2025-03-26" || p.ProtocolVersion == "2024-11-05" {
			proto = p.ProtocolVersion
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools":     map[string]any{},
					"resources": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "tapis",
					"version": s.opts.Version,
				},
				"instructions": "Tapis sovereign document-to-database sync engine. Read live workflow schemas, vendor learning rules, documents, and templates via MCP resources (tapis://...) or tools. Sensitive sink credentials are redacted and configured compliance.pii_fields are masked automatically. Documents with failed validation checks or require_review_if policy triggers cannot be force-overridden via MCP and must be reviewed by a human in Tapis Studio.",
			},
		}
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		}
	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": s.toolDefinitions(),
			},
		}
	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid tools/call params: " + err.Error()},
			}
		}
		res := s.dispatchTool(ctx, params.Name, params.Arguments)
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  res,
		}
	case "resources/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"resources": s.listResources(),
			},
		}
	case "resources/templates/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"resourceTemplates": s.listResourceTemplates(),
			},
		}
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid resources/read params: uri is required"},
			}
		}
		contents, err := s.readResource(ctx, strings.TrimSpace(params.URI))
		if err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32002, Message: err.Error()},
			}
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"contents": contents,
			},
		}
	default:
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		}
	}
}

func (s *Server) toolDefinitions() []toolDefinition {
	defs := []toolDefinition{
		{
			Name:        "list_pipelines",
			Description: "List all registered Tapis workflow pipelines (sink secrets and raw YAML redacted).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "list_templates",
			Description: "List built-in and external community declarative YAML workflow templates across all regions and industries.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"region":   map[string]any{"type": "string", "description": "Optional ISO country/region filter (e.g. GLOBAL, AR, BR, EU, JP, KR, MY, SA, SG, US)"},
					"industry": map[string]any{"type": "string", "description": "Optional industry filter (e.g. finance, logistics, procurement, retail, legal, healthcare)"},
					"query":    map[string]any{"type": "string", "description": "Optional keyword search across title, description, tags, languages, and pipeline"},
					"category": map[string]any{"type": "string", "description": "Optional top-level folder filter (backwards-compatible)"},
				},
			},
		},
		{
			Name:        "validate_pipeline_yaml",
			Description: "Statically validate a declarative Tapis pipeline YAML including schema, regexes, and sandboxed CEL AST compilation.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"yaml"},
				"properties": map[string]any{
					"yaml": map[string]any{"type": "string", "description": "Declarative Tapis pipeline YAML content"},
				},
			},
		},
		{
			Name:        "dry_run_pipeline",
			Description: "Simulate extraction, normalization, QR decoding, validation, and policy triggers in memory with zero DB or sink writes.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"yaml"},
				"properties": map[string]any{
					"yaml":       map[string]any{"type": "string", "description": "Declarative Tapis pipeline YAML content"},
					"file_path":  map[string]any{"type": "string", "description": "Optional local path to a PDF or image file to test"},
					"use_sample": map[string]any{"type": "boolean", "description": "Use built-in synthetic sample when file_path is omitted (default true)"},
				},
			},
		},
		{
			Name:        "list_documents",
			Description: "List documents in Tapis filtered by pipeline and status (NEEDS_REVIEW, DELIVERED, REJECTED, DELIVERY_FAILED).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pipeline": map[string]any{"type": "string"},
					"status":   map[string]any{"type": "string"},
					"limit":    map[string]any{"type": "integer", "description": "Max items (default 20, max 100)"},
				},
			},
		},
		{
			Name:        "get_document",
			Description: "Fetch full document status, extracted fields (PII masked), confidence scores, and deterministic validation errors.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"document_id"},
				"properties": map[string]any{
					"document_id": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "export_pipeline",
			Description: "Export synced documents for a pipeline as flat accounting CSV (csv_flat) or JSONL (jsonl) with PII masking.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"pipeline"},
				"properties": map[string]any{
					"pipeline": map[string]any{"type": "string"},
					"format":   map[string]any{"type": "string", "enum": []string{"csv_flat", "jsonl"}, "default": "csv_flat"},
					"status":   map[string]any{"type": "string", "default": "DELIVERED"},
				},
			},
		},
		{
			Name:        "get_metrics",
			Description: "Get workspace KPIs (Straight-Through Processing rate, review queue count, synced count, and AI spend).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pipeline": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "list_vendor_rules",
			Description: "List learned per-vendor human correction rules (Vendor Memory) with automatic PII masking. Filterable by pipeline and vendor_key.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pipeline":   map[string]any{"type": "string", "description": "Optional pipeline name filter"},
					"vendor_key": map[string]any{"type": "string", "description": "Optional normalized vendor key filter"},
					"limit":      map[string]any{"type": "integer", "description": "Max items (default 50, max 200)"},
				},
			},
		},
		{
			Name:        "verify_audit_chain",
			Description: "Cryptographically verify the SHA-256 hash-chained audit ledger for tamper detection and compliance readiness.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
	}

	if !s.opts.ReadOnly {
		defs = append(defs,
			toolDefinition{
				Name:        "ingest_file",
				Description: "Ingest a local PDF or image into a specific pipeline or auto-route via match_keywords, with optional multi-page PDF splitting.",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"file_path"},
					"properties": map[string]any{
						"file_path":  map[string]any{"type": "string", "description": "Path to local regular file (max 25 MiB)"},
						"pipeline":   map[string]any{"type": "string", "description": "Target pipeline name (required unless auto_route is true)"},
						"auto_route": map[string]any{"type": "boolean", "description": "Auto-classify across registered pipelines via match_keywords"},
						"split_pdf":  map[string]any{"type": "boolean", "description": "Split multi-page PDF into standalone single-page documents"},
					},
				},
			},
			toolDefinition{
				Name:        "approve_document",
				Description: "Validate edited fields and sync a clean document to its configured sink. Cannot force-override failed rules or bypass require_review_if policy triggers.",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"document_id", "data"},
					"properties": map[string]any{
						"document_id": map[string]any{"type": "string"},
						"data":        map[string]any{"type": "object", "description": "Corrected key/value payload matching pipeline schema"},
						"note":        map[string]any{"type": "string"},
						"reviewer":    map[string]any{"type": "string", "default": "mcp-agent"},
						"save_memory": map[string]any{"type": "boolean", "default": false},
					},
				},
			},
			toolDefinition{
				Name:        "reject_document",
				Description: "Reject a pending document with an audit reason (cannot reject already-delivered documents).",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"document_id", "reason"},
					"properties": map[string]any{
						"document_id": map[string]any{"type": "string"},
						"reason":      map[string]any{"type": "string"},
					},
				},
			},
		)
	}
	return defs
}

func (s *Server) dispatchTool(ctx context.Context, name string, rawArgs json.RawMessage) toolCallResult {
	switch name {
	case "list_pipelines":
		list := s.engine.ListPipelines()
		redacted := make([]*pipeline.Config, len(list))
		for i, p := range list {
			redacted[i] = p.Redacted()
		}
		return jsonOK(map[string]any{"pipelines": redacted})

	case "list_templates":
		var args struct {
			Category string `json:"category"`
			Region   string `json:"region"`
			Industry string `json:"industry"`
			Query    string `json:"query"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		all, err := templates.List()
		if err != nil {
			return errResult(err)
		}
		cat := strings.ToLower(strings.TrimSpace(args.Category))
		reg := strings.ToUpper(strings.TrimSpace(args.Region))
		ind := strings.ToLower(strings.TrimSpace(args.Industry))
		q := strings.ToLower(strings.TrimSpace(args.Query))
		out := make([]templates.Template, 0, len(all))
		for _, item := range all {
			if cat != "" && strings.ToLower(item.Category) != cat {
				continue
			}
			if reg != "" && strings.ToUpper(item.Region) != reg {
				continue
			}
			if ind != "" && strings.ToLower(item.Industry) != ind {
				continue
			}
			if q != "" {
				hay := strings.ToLower(item.ID + " " + item.Pipeline + " " + item.Title + " " + item.Description + " " + item.Region + " " + item.Industry + " " + strings.Join(item.Tags, " ") + " " + strings.Join(item.Languages, " "))
				if !strings.Contains(hay, q) {
					continue
				}
			}
			out = append(out, item)
		}
		return jsonOK(map[string]any{"templates": out})

	case "validate_pipeline_yaml":
		var args struct {
			YAML string `json:"yaml"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errResult(err)
		}
		cfg, err := pipeline.Parse([]byte(args.YAML))
		if err != nil {
			return errResult(err)
		}
		return jsonOK(map[string]any{
			"valid":           true,
			"pipeline":        cfg.Pipeline,
			"version":         cfg.Version,
			"source_type":     cfg.Source.Type,
			"field_count":     len(cfg.Schema),
			"validator_count": len(cfg.Validators),
			"trigger_count":   len(cfg.Routing.RequireReviewIf),
			"sink_type":       cfg.Sink.Type,
		})

	case "dry_run_pipeline":
		var args struct {
			YAML      string `json:"yaml"`
			FilePath  string `json:"file_path"`
			UseSample *bool  `json:"use_sample"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errResult(err)
		}
		var (
			filename, contentType string
			fileBytes             []byte
			useSample             bool
		)
		if strings.TrimSpace(args.FilePath) != "" {
			raw, ct, base, err := s.readLocalRegularFile(args.FilePath)
			if err != nil {
				return errResult(err)
			}
			fileBytes, contentType, filename = raw, ct, base
		} else {
			useSample = true
			if args.UseSample != nil {
				useSample = *args.UseSample
			}
		}
		// Always disable external webhook validators and custom extractor base_url/api_key_env
		// during MCP dry-runs so untrusted YAML cannot exfiltrate local files.
		res, err := s.engine.DryRunWithOptions(ctx, args.YAML, filename, contentType, fileBytes, useSample, true)
		if err != nil {
			return errResult(err)
		}
		return jsonOK(res)

	case "list_documents":
		var args struct {
			Pipeline string `json:"pipeline"`
			Status   string `json:"status"`
			Limit    int    `json:"limit"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		if args.Limit <= 0 {
			args.Limit = 20
		}
		if args.Limit > 100 {
			args.Limit = 100
		}
		docs, err := s.store.ListDocuments(ctx, strings.TrimSpace(args.Pipeline), strings.TrimSpace(args.Status), args.Limit)
		if err != nil {
			return errResult(err)
		}
		for i := range docs {
			if cfg, ok := s.engine.GetPipeline(docs[i].PipelineName); ok && len(cfg.Compliance.PIIFields) > 0 {
				docs[i].FinalData = engine.MaskPII(cfg, docs[i].FinalData)
			}
		}
		return jsonOK(map[string]any{"documents": docs})

	case "get_document":
		var args struct {
			DocumentID string `json:"document_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errResult(err)
		}
		docID := strings.TrimSpace(args.DocumentID)
		if docID == "" {
			return errResult(errors.New("document_id is required"))
		}
		doc, err := s.store.GetDocument(ctx, docID)
		if err != nil {
			return errResult(err)
		}
		ext, _ := s.store.GetLatestExtraction(ctx, docID)
		cfg, _ := s.engine.GetPipeline(doc.PipelineName)
		if cfg != nil && len(cfg.Compliance.PIIFields) > 0 {
			doc.FinalData = engine.MaskPII(cfg, doc.FinalData)
			if ext != nil {
				cp := *ext
				cp.Data = engine.MaskPII(cfg, ext.Data)
				ext = &cp
			}
		}
		return jsonOK(map[string]any{
			"document":   doc,
			"extraction": ext,
			"pipeline":   cfg.Redacted(),
		})

	case "export_pipeline":
		var args struct {
			Pipeline string `json:"pipeline"`
			Format   string `json:"format"`
			Status   string `json:"status"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errResult(err)
		}
		pipeName := strings.TrimSpace(args.Pipeline)
		cfg, ok := s.engine.GetPipeline(pipeName)
		if !ok {
			return errResult(fmt.Errorf("pipeline %q not found", pipeName))
		}
		status := strings.TrimSpace(args.Status)
		if status == "" {
			status = store.StatusDelivered
		}
		format := strings.ToLower(strings.TrimSpace(args.Format))
		if format == "" {
			format = "csv_flat"
		}
		if format != "csv_flat" && format != "jsonl" {
			return errResult(fmt.Errorf("unsupported format %q (use csv_flat or jsonl)", format))
		}
		docs, err := s.store.ListDocumentsForExport(ctx, pipeName, status)
		if err != nil {
			return errResult(err)
		}
		mask := len(cfg.Compliance.PIIFields) > 0
		if format == "jsonl" {
			var buf bytes.Buffer
			for _, d := range docs {
				data := d.FinalData
				if mask {
					data = engine.MaskPII(cfg, data)
				}
				b, _ := json.Marshal(map[string]any{
					"document_id":     d.ID,
					"idempotency_key": d.IdempotencyKey,
					"status":          d.Status,
					"data":            data,
				})
				buf.Write(b)
				buf.WriteByte('\n')
			}
			return textOK(buf.String())
		}
		recs := make([]sink.ExportRecord, 0, len(docs))
		for _, d := range docs {
			data := d.FinalData
			if mask {
				data = engine.MaskPII(cfg, data)
			}
			recs = append(recs, sink.ExportRecord{
				DocumentID:     d.ID,
				IdempotencyKey: d.IdempotencyKey,
				Data:           data,
			})
		}
		var buf bytes.Buffer
		if err := sink.WriteFlatCSVBatch(&buf, cfg, recs); err != nil {
			return errResult(err)
		}
		return textOK(buf.String())

	case "get_metrics":
		var args struct {
			Pipeline string `json:"pipeline"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		m, err := s.store.GetMetrics(ctx, strings.TrimSpace(args.Pipeline))
		if err != nil {
			return errResult(err)
		}
		return jsonOK(m)

	case "list_vendor_rules":
		var args struct {
			Pipeline  string `json:"pipeline"`
			VendorKey string `json:"vendor_key"`
			Limit     int    `json:"limit"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		if args.Limit <= 0 {
			args.Limit = 50
		}
		if args.Limit > 200 {
			args.Limit = 200
		}
		rules, err := s.maskedVendorRules(ctx, strings.TrimSpace(args.Pipeline), strings.TrimSpace(args.VendorKey), args.Limit)
		if err != nil {
			return errResult(err)
		}
		return jsonOK(map[string]any{
			"count": len(rules),
			"rules": rules,
		})

	case "ingest_file":
		if s.opts.ReadOnly {
			return errResult(errors.New("mcp server is running in --read-only mode"))
		}
		var args struct {
			FilePath  string `json:"file_path"`
			Pipeline  string `json:"pipeline"`
			AutoRoute bool   `json:"auto_route"`
			SplitPDF  bool   `json:"split_pdf"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errResult(err)
		}
		raw, ct, base, err := s.readLocalRegularFile(args.FilePath)
		if err != nil {
			return errResult(err)
		}
		meta := map[string]string{"origin": "mcp"}
		if args.AutoRoute || strings.TrimSpace(args.Pipeline) == "" {
			res, err := s.engine.RouteAndIngest(ctx, base, ct, raw, meta, args.SplitPDF)
			if err != nil {
				return errResult(err)
			}
			return jsonOK(redactRouteResult(res))
		}
		docs, err := s.engine.IngestWithSplit(ctx, strings.TrimSpace(args.Pipeline), base, ct, raw, meta, args.SplitPDF)
		if err != nil {
			return errResult(err)
		}
		for _, d := range docs {
			redactDetail(d)
		}
		if len(docs) == 1 {
			return jsonOK(docs[0])
		}
		return jsonOK(map[string]any{"split_count": len(docs), "documents": docs})

	case "verify_audit_chain":
		report, err := s.store.VerifyAuditChain(ctx)
		if err != nil {
			return errResult(err)
		}
		return jsonOK(report)

	case "approve_document":
		if s.opts.ReadOnly {
			return structuredErrResult(map[string]any{
				"allowed":          false,
				"blocked_by":       "read_only_mode",
				"reason":           "mcp server is running in --read-only mode",
				"suggested_action": "Restart MCP server without --read-only or approve via Tapis Studio.",
			})
		}
		var args struct {
			DocumentID string         `json:"document_id"`
			Data       map[string]any `json:"data"`
			Note       string         `json:"note"`
			Reviewer   string         `json:"reviewer"`
			SaveMemory bool           `json:"save_memory"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errResult(err)
		}
		docID := strings.TrimSpace(args.DocumentID)
		if docID == "" || args.Data == nil {
			return errResult(errors.New("document_id and data are required"))
		}
		doc, err := s.store.GetDocument(ctx, docID)
		if err != nil {
			return errResult(err)
		}
		cfg, ok := s.engine.GetPipeline(doc.PipelineName)
		if !ok {
			return errResult(fmt.Errorf("pipeline %q not found", doc.PipelineName))
		}
		// Strip caller-supplied internal metadata (_security_flags, _qr_codes, _qr_first)
		// and unconditionally restore server-owned values before policy evaluation.
		policyData := make(map[string]any, len(args.Data)+4)
		for k, v := range args.Data {
			if strings.HasPrefix(k, "_") {
				continue
			}
			policyData[k] = v
		}
		for k, v := range doc.FinalData {
			if strings.HasPrefix(k, "_") {
				policyData[k] = v
			}
		}
		var latestExt *store.ExtractionRecord
		if latest, lErr := s.store.GetLatestExtraction(ctx, docID); lErr == nil && latest != nil {
			latestExt = latest
			for k, v := range latest.Data {
				if strings.HasPrefix(k, "_") {
					policyData[k] = v
				}
			}
		}
		actor := engine.PolicyActor{
			Channel:             "mcp",
			Role:                "agent",
			AllowPolicyApproval: s.opts.AllowPolicyApproval,
		}
		decision := engine.EvaluateApprovalPolicy(cfg, policyData, false, actor)
		// Also enforce policy guardrails against the existing document payload and recorded
		// extraction errors so an MCP agent cannot lower amounts below threshold to bypass review.
		if decision.Allowed && len(doc.FinalData) > 0 {
			priorDecision := engine.EvaluateApprovalPolicy(cfg, doc.FinalData, false, actor)
			if !priorDecision.Allowed {
				decision = priorDecision
			}
		}
		if decision.Allowed && !s.opts.AllowPolicyApproval && latestExt != nil {
			for _, ve := range latestExt.ValidationErrors {
				if ve.Rule == "prompt_injection_guard" {
					decision = engine.PolicyDecision{
						Allowed: false,
						Code:    "prompt_injection_quarantined",
						Reason:  "document was quarantined by prompt_injection_guard; AI agents cannot approve it",
					}
					break
				}
				if ve.Rule == "require_review_if" {
					decision = engine.PolicyDecision{
						Allowed: false,
						Code:    "policy_review_required",
						Reason:  fmt.Sprintf("document triggered policy review (%s); human approval required", ve.Message),
					}
					break
				}
			}
		}
		if !decision.Allowed {
			reqRole := "manager_or_admin"
			action := "Escalate to a human reviewer in Tapis Studio to inspect and approve this document."
			if decision.Code == "prompt_injection_quarantined" {
				reqRole = "human_reviewer"
				action = "Quarantined for suspected prompt injection. A human reviewer must inspect the source document in Tapis Studio."
			}
			return structuredErrResult(map[string]any{
				"allowed":          false,
				"blocked_by":       decision.Code,
				"document_id":      docID,
				"pipeline":         doc.PipelineName,
				"reason":           decision.Reason,
				"required_role":    reqRole,
				"suggested_action": action,
				"review_url":       "/?doc=" + docID,
			})
		}
		reviewer := strings.TrimSpace(args.Reviewer)
		if reviewer == "" {
			reviewer = "mcp-agent"
		}
		detail, err := s.engine.ApproveHumanWithOptions(ctx, docID, engine.ApproveOptions{
			Data:       args.Data,
			Note:       args.Note,
			Reviewer:   reviewer,
			ActorType:  "mcp_agent",
			Force:      false, // AI agents may never force-override failed deterministic checks
			SaveMemory: args.SaveMemory,
		})
		if err != nil {
			var vErr *engine.ValidationFailedError
			if errors.As(err, &vErr) {
				return structuredErrResult(map[string]any{
					"allowed":           false,
					"blocked_by":        "validation_rules",
					"document_id":       docID,
					"pipeline":          doc.PipelineName,
					"reason":            err.Error(),
					"validation_errors": vErr.Errors,
					"required_role":     "manager_or_admin",
					"suggested_action":  "Fix the failing fields to satisfy deterministic validators or escalate to a human reviewer in Tapis Studio.",
					"review_url":        "/?doc=" + docID,
				})
			}
			return errResult(err)
		}
		redactDetail(detail)
		return jsonOK(detail)

	case "reject_document":
		if s.opts.ReadOnly {
			return errResult(errors.New("mcp server is running in --read-only mode"))
		}
		var args struct {
			DocumentID string `json:"document_id"`
			Reason     string `json:"reason"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errResult(err)
		}
		if strings.TrimSpace(args.DocumentID) == "" || strings.TrimSpace(args.Reason) == "" {
			return errResult(errors.New("document_id and reason are required"))
		}
		detail, err := s.engine.RejectDocumentWithActor(ctx, strings.TrimSpace(args.DocumentID), strings.TrimSpace(args.Reason), "mcp-agent", "mcp_agent")
		if err != nil {
			return errResult(err)
		}
		redactDetail(detail)
		return jsonOK(detail)

	default:
		return errResult(fmt.Errorf("unknown tool: %s", name))
	}
}

func (s *Server) allowedFileRoots() []string {
	roots := make([]string, 0, len(s.opts.AllowedDirs)+3)
	roots = append(roots, s.opts.AllowedDirs...)
	if len(roots) == 0 {
		if cwd, err := os.Getwd(); err == nil && cwd != "" {
			roots = append(roots, cwd)
		}
		if s.engine != nil && strings.TrimSpace(s.engine.DataDir()) != "" {
			roots = append(roots, s.engine.DataDir())
		}
	}
	roots = append(roots, pathguard.ParseDirList("TAPIS_MCP_ALLOWED_DIRS")...)
	return roots
}

func (s *Server) readLocalRegularFile(path string) ([]byte, string, string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if cleaned == "" || cleaned == "." {
		return nil, "", "", errors.New("file_path is required")
	}
	// Check Lstat on the original path first so symlinks are always rejected before resolving ancestors.
	origInfo, err := os.Lstat(cleaned)
	if err != nil {
		return nil, "", "", fmt.Errorf("stat file: %w", err)
	}
	if !origInfo.Mode().IsRegular() {
		return nil, "", "", errors.New("file_path must point to a regular file (symlinks and special files are not allowed)")
	}
	safePath, err := pathguard.ConfinePath(cleaned, s.allowedFileRoots()...)
	if err != nil {
		return nil, "", "", fmt.Errorf("file_path rejected by workspace sandbox: %w", err)
	}
	// Block Tapis internal storage (DataDir/blobs, SQLite DBs, sink exports) and secret/config files.
	if s.engine != nil && strings.TrimSpace(s.engine.DataDir()) != "" {
		if absData, dErr := filepath.Abs(s.engine.DataDir()); dErr == nil {
			if realData, rErr := filepath.EvalSymlinks(absData); rErr == nil {
				absData = realData
			}
			blobsDir := filepath.Join(absData, "blobs") + string(os.PathSeparator)
			if strings.HasPrefix(safePath, blobsDir) {
				return nil, "", "", fmt.Errorf("file_path inside internal blobs directory is blocked by privacy policy")
			}
			dataPrefix := absData + string(os.PathSeparator)
			if strings.HasPrefix(safePath, dataPrefix) {
				extLower := strings.ToLower(filepath.Ext(safePath))
				if extLower == ".jsonl" || extLower == ".csv" {
					return nil, "", "", fmt.Errorf("file_path %q inside internal data directory is blocked by privacy policy", filepath.Base(safePath))
				}
			}
		}
	}
	baseLower := strings.ToLower(filepath.Base(safePath))
	if baseLower == ".env" || strings.HasPrefix(baseLower, ".env.") ||
		strings.HasSuffix(baseLower, ".db") || strings.HasSuffix(baseLower, ".db-wal") ||
		strings.HasSuffix(baseLower, ".db-shm") || strings.HasSuffix(baseLower, ".db-journal") ||
		strings.HasSuffix(baseLower, ".sqlite") || strings.HasSuffix(baseLower, ".sqlite3") ||
		strings.HasSuffix(baseLower, ".yaml") || strings.HasSuffix(baseLower, ".yml") {
		return nil, "", "", fmt.Errorf("file_path %q is blocked by secret/database protection policy", filepath.Base(safePath))
	}
	info, err := os.Lstat(safePath)
	if err != nil {
		return nil, "", "", fmt.Errorf("stat file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, "", "", errors.New("file_path must point to a regular file (symlinks and special files are not allowed)")
	}
	if info.Size() > maxMCPFileBytes {
		return nil, "", "", fmt.Errorf("file exceeds %d MiB limit", maxMCPFileBytes>>20)
	}
	fh, err := os.Open(safePath)
	if err != nil {
		return nil, "", "", fmt.Errorf("open file: %w", err)
	}
	defer fh.Close()
	raw, err := io.ReadAll(io.LimitReader(fh, maxMCPFileBytes+1))
	if err != nil {
		return nil, "", "", fmt.Errorf("read file: %w", err)
	}
	if int64(len(raw)) > maxMCPFileBytes {
		return nil, "", "", fmt.Errorf("file exceeds %d MiB limit", maxMCPFileBytes>>20)
	}
	ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(safePath)))
	if ct == "" {
		ct = http.DetectContentType(raw)
	}
	return raw, ct, filepath.Base(safePath), nil
}

func redactDetail(d *engine.DocumentDetail) {
	engine.SanitizeDocumentDetail(d, false, false)
}

func redactRouteResult(r *engine.RouteResult) *engine.RouteResult {
	if r == nil {
		return nil
	}
	redactDetail(r.Document)
	for _, d := range r.Documents {
		redactDetail(d)
	}
	return r
}

func jsonOK(v any) toolCallResult {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errResult(err)
	}
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: string(b)}},
	}
}

func textOK(text string) toolCallResult {
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: text}},
	}
}

func errResult(err error) toolCallResult {
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: err.Error()}},
		IsError: true,
	}
}

func structuredErrResult(payload any) toolCallResult {
	b, _ := json.MarshalIndent(payload, "", "  ")
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: string(b)}},
		IsError: true,
	}
}

func (s *Server) maskedVendorRules(ctx context.Context, pipelineName, vendorKey string, limit int) ([]store.CorrectionRecord, error) {
	rules, err := s.store.ListCorrectionsFiltered(ctx, pipelineName, vendorKey, limit)
	if err != nil {
		return nil, err
	}
	for i := range rules {
		if cfg, ok := s.engine.GetPipeline(rules[i].PipelineName); ok {
			rules[i] = ctxbundle.MaskCorrectionPII(cfg, rules[i])
		}
	}
	return rules, nil
}

func (s *Server) listResources() []resourceDefinition {
	out := []resourceDefinition{
		{
			URI:         "tapis://context/overview",
			Name:        "Workspace Context Overview",
			Description: "Registered pipelines, workspace KPIs, and vendor rule summary (zero secrets).",
			MimeType:    "application/json",
		},
	}
	for _, p := range s.engine.ListPipelines() {
		out = append(out,
			resourceDefinition{
				URI:         fmt.Sprintf("tapis://pipelines/%s/schema", p.Pipeline),
				Name:        fmt.Sprintf("Pipeline Schema & Rules: %s", p.Pipeline),
				Description: "Redacted declarative schema, normalizers, validators, routing, and instructions.",
				MimeType:    "application/json",
			},
			resourceDefinition{
				URI:         fmt.Sprintf("tapis://pipelines/%s/vendor-rules", p.Pipeline),
				Name:        fmt.Sprintf("Vendor Learning Rules (JSON): %s", p.Pipeline),
				Description: "PII-masked per-vendor human corrections learned for this pipeline.",
				MimeType:    "application/json",
			},
			resourceDefinition{
				URI:         fmt.Sprintf("tapis://pipelines/%s/vendor-rules.md", p.Pipeline),
				Name:        fmt.Sprintf("Vendor Learning Rules (Markdown): %s", p.Pipeline),
				Description: "Human- and agent-readable Markdown knowledge sheet of learned vendor conventions.",
				MimeType:    "text/markdown",
			},
			resourceDefinition{
				URI:         fmt.Sprintf("tapis://pipelines/%s/records.jsonl", p.Pipeline),
				Name:        fmt.Sprintf("Synced Records (JSONL): %s", p.Pipeline),
				Description: "PII-masked DELIVERED structured records for this pipeline.",
				MimeType:    "application/x-ndjson",
			},
		)
	}
	return out
}

func (s *Server) listResourceTemplates() []resourceTemplateDefinition {
	return []resourceTemplateDefinition{
		{
			URITemplate: "tapis://pipelines/{name}/schema",
			Name:        "Pipeline Schema & Rules",
			Description: "Redacted pipeline definition by pipeline name.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "tapis://pipelines/{name}/vendor-rules",
			Name:        "Pipeline Vendor Learning Rules (JSON)",
			Description: "PII-masked vendor corrections for a pipeline.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "tapis://pipelines/{name}/vendor-rules.md",
			Name:        "Pipeline Vendor Learning Rules (Markdown)",
			Description: "Portable Markdown summary of learned vendor conventions.",
			MimeType:    "text/markdown",
		},
		{
			URITemplate: "tapis://pipelines/{name}/records.jsonl",
			Name:        "Pipeline Synced Records (JSONL)",
			Description: "PII-masked DELIVERED records in newline-delimited JSON.",
			MimeType:    "application/x-ndjson",
		},
		{
			URITemplate: "tapis://documents/{document_id}",
			Name:        "Document Detail",
			Description: "PII-masked document fields, latest extraction confidences, and validation errors.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "tapis://templates/{category}/{slug}",
			Name:        "Embedded Workflow Template YAML",
			Description: "Built-in global, APAC, EU, or logistics workflow YAML template.",
			MimeType:    "application/yaml",
		},
	}
}

func (s *Server) readResource(ctx context.Context, uri string) ([]resourceContent, error) {
	if !strings.HasPrefix(uri, "tapis://") {
		return nil, fmt.Errorf("unsupported resource URI %q (expected tapis:// scheme)", uri)
	}
	path := strings.TrimPrefix(uri, "tapis://")

	if path == "context/overview" {
		pipes := s.engine.ListPipelines()
		summaries := make([]map[string]any, 0, len(pipes))
		for _, p := range pipes {
			rules, _ := s.store.ListCorrectionsFiltered(ctx, p.Pipeline, "", 0)
			summaries = append(summaries, map[string]any{
				"pipeline":          p.Pipeline,
				"version":           p.Version,
				"description":       p.Description,
				"source_type":       p.Source.Type,
				"sink_type":         p.Sink.Type,
				"field_count":       len(p.Schema),
				"validator_count":   len(p.Validators),
				"vendor_rule_count": len(rules),
				"local_only":        p.Compliance.LocalOnly,
			})
		}
		metrics, _ := s.store.GetMetrics(ctx, "")
		b, err := json.MarshalIndent(map[string]any{
			"format":        ctxbundle.BundleFormatVersion,
			"tapis_version": s.opts.Version,
			"read_only":     s.opts.ReadOnly,
			"pipelines":     summaries,
			"metrics":       metrics,
		}, "", "  ")
		if err != nil {
			return nil, err
		}
		return []resourceContent{{URI: uri, MimeType: "application/json", Text: string(b)}}, nil
	}

	parts := strings.Split(path, "/")
	switch {
	case len(parts) == 3 && parts[0] == "pipelines":
		pipeName, sub := parts[1], parts[2]
		cfg, ok := s.engine.GetPipeline(pipeName)
		if !ok {
			return nil, fmt.Errorf("pipeline %q not found", pipeName)
		}
		switch sub {
		case "schema":
			b, err := json.MarshalIndent(cfg.Redacted(), "", "  ")
			if err != nil {
				return nil, err
			}
			return []resourceContent{{URI: uri, MimeType: "application/json", Text: string(b)}}, nil
		case "vendor-rules":
			rules, err := s.maskedVendorRules(ctx, pipeName, "", 0)
			if err != nil {
				return nil, err
			}
			b, err := json.MarshalIndent(map[string]any{
				"pipeline": pipeName,
				"count":    len(rules),
				"rules":    rules,
			}, "", "  ")
			if err != nil {
				return nil, err
			}
			return []resourceContent{{URI: uri, MimeType: "application/json", Text: string(b)}}, nil
		case "vendor-rules.md":
			rules, err := s.maskedVendorRules(ctx, pipeName, "", 0)
			if err != nil {
				return nil, err
			}
			md := ctxbundle.RenderVendorRulesMarkdown(pipeName, rules)
			return []resourceContent{{URI: uri, MimeType: "text/markdown", Text: md}}, nil
		case "records.jsonl":
			docs, err := s.store.ListDocumentsForExport(ctx, pipeName, store.StatusDelivered)
			if err != nil {
				return nil, err
			}
			mask := len(cfg.Compliance.PIIFields) > 0
			var buf bytes.Buffer
			for _, d := range docs {
				data := d.FinalData
				if mask {
					data = engine.MaskPII(cfg, data)
				}
				b, _ := json.Marshal(map[string]any{
					"document_id":     d.ID,
					"idempotency_key": d.IdempotencyKey,
					"vendor_key":      d.VendorKey,
					"status":          d.Status,
					"data":            data,
				})
				buf.Write(b)
				buf.WriteByte('\n')
			}
			return []resourceContent{{URI: uri, MimeType: "application/x-ndjson", Text: buf.String()}}, nil
		default:
			return nil, fmt.Errorf("unknown pipeline resource %q", sub)
		}

	case len(parts) == 2 && parts[0] == "documents":
		docID := parts[1]
		doc, err := s.store.GetDocument(ctx, docID)
		if err != nil {
			return nil, err
		}
		ext, _ := s.store.GetLatestExtraction(ctx, docID)
		cfg, _ := s.engine.GetPipeline(doc.PipelineName)
		if cfg != nil && len(cfg.Compliance.PIIFields) > 0 {
			doc.FinalData = engine.MaskPII(cfg, doc.FinalData)
			if ext != nil {
				cp := *ext
				cp.Data = engine.MaskPII(cfg, ext.Data)
				ext = &cp
			}
		}
		b, err := json.MarshalIndent(map[string]any{
			"document":   doc,
			"extraction": ext,
			"pipeline":   cfg.Redacted(),
		}, "", "  ")
		if err != nil {
			return nil, err
		}
		return []resourceContent{{URI: uri, MimeType: "application/json", Text: string(b)}}, nil

	case len(parts) >= 2 && parts[0] == "templates":
		tmplID := strings.Join(parts[1:], "/")
		tmpl, ok, err := templates.Get(tmplID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("template %q not found", tmplID)
		}
		return []resourceContent{{URI: uri, MimeType: "application/yaml", Text: tmpl.RawYAML}}, nil

	default:
		return nil, fmt.Errorf("resource not found: %s", uri)
	}
}
