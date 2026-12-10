package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tapis-dev/tapis/internal/api"
	"github.com/tapis-dev/tapis/internal/ctxbundle"
	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/eval"
	"github.com/tapis-dev/tapis/internal/extractor"
	"github.com/tapis-dev/tapis/internal/mcp"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/sink"
	"github.com/tapis-dev/tapis/internal/store"
	"github.com/tapis-dev/tapis/internal/validator"
	"github.com/tapis-dev/tapis/templates"
)

var version = "0.2.0-dev"

func configureLogging() {
	level := slog.LevelInfo
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TAPIS_LOG_LEVEL"))) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TAPIS_LOG_FORMAT")), "json") {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, opts)))
	} else {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, opts)))
	}
}

func main() {
	configureLogging()
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "up":
		if err := runUp(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis up: %v\n", err)
			os.Exit(1)
		}
	case "validate":
		if err := runValidate(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis validate: %v\n", err)
			os.Exit(1)
		}
	case "ingest":
		if err := runIngest(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis ingest: %v\n", err)
			os.Exit(1)
		}
	case "eval":
		if err := runEval(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis eval: %v\n", err)
			os.Exit(1)
		}
	case "templates":
		if err := runTemplates(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis templates: %v\n", err)
			os.Exit(1)
		}
	case "providers":
		if err := runProviders(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis providers: %v\n", err)
			os.Exit(1)
		}
	case "init":
		if err := runInit(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis init: %v\n", err)
			os.Exit(1)
		}
	case "test":
		if err := runTest(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis test: %v\n", err)
			os.Exit(1)
		}
	case "mcp":
		if err := runMCP(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis mcp: %v\n", err)
			os.Exit(1)
		}
	case "context":
		if err := runContext(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis context: %v\n", err)
			os.Exit(1)
		}
	case "audit":
		if err := runAudit(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "tapis audit: %v\n", err)
			os.Exit(1)
		}
	case "version", "-v", "--version":
		fmt.Printf("tapis %s (tapis.dev)\n", version)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`tapis - Open-source document-to-database sync engine with visual HITL review

Usage:
  tapis up [flags]          Start Tapis server and embedded Visual HITL Review Workbench
  tapis templates           List embedded global & regional workflow YAML templates
  tapis providers [flags]   List supported LLM/VLM providers, endpoints, env vars, and curated models
  tapis init [flags]        Scaffold a local pipeline YAML from an embedded template
  tapis validate <file...>  Validate one or more declarative pipeline YAML files
  tapis test [flags]        Run deterministic pass/fail fixture cases against a pipeline YAML
  tapis ingest [flags]      Send a single file or whole directory (--dir) to a running Tapis server
  tapis eval [flags]        Run golden-dataset regression eval against approved documents
  tapis mcp [flags]         Start zero-dependency Model Context Protocol (MCP) stdio server for AI agents
  tapis context <cmd>       Export or import plain-text sovereign context bundles (pipelines + vendor rules)
  tapis audit <cmd>         Verify SHA-256 hash-chained audit ledger (verify) or inspect entries (list)
  tapis version             Print version information

Examples:
  tapis templates
  tapis init --template apac/my-sst-einvoice --out ./my_invoice.yaml
  tapis up --pipeline ./my_invoice.yaml
  tapis validate examples/pipelines/*.yaml templates/*/*.yaml
  tapis ingest --pipeline supplier_invoices --dir ./invoices --concurrency 4
  tapis eval --pipeline supplier_invoices --provider demo
  tapis context export --out ./tapis-context
  tapis context import --dir ./tapis-context
  tapis audit verify --db ./data/tapis.db`)
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// parseFlags parses a subcommand FlagSet and treats -h/--help as a clean exit (help=true, err=nil).
func parseFlags(fs *flag.FlagSet, args []string) (bool, error) {
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return true, nil
	}
	return false, err
}

func runUp(args []string) error {
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	addr := fs.String("addr", ":8080", "HTTP listen address")
	dbPath := fs.String("db", "./data/tapis.db", "SQLite database path")
	dataDir := fs.String("data-dir", "./data", "Directory for uploaded blobs and default sinks")
	authToken := fs.String("auth-token", "", "Optional single admin token to lock the UI & API (defaults to TAPIS_AUTH_TOKEN env)")
	usersSpec := fs.String("users", "", "Optional multi-user RBAC spec 'user:pass:role,...' (defaults to TAPIS_USERS env)")
	var pipelines stringSliceFlag
	fs.Var(&pipelines, "pipeline", "Path to pipeline YAML file (repeatable)")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}

	if len(pipelines) == 0 {
		matches, _ := filepath.Glob("examples/pipelines/*.yaml")
		pipelines = append(pipelines, matches...)
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	eng := engine.New(st, engine.Options{
		DataDir:                 *dataDir,
		APIBase:                 os.Getenv("TAPIS_API_BASE"),
		APIKey:                  os.Getenv("TAPIS_API_KEY"),
		APIModel:                os.Getenv("TAPIS_MODEL"),
		FallbackModel:           os.Getenv("TAPIS_FALLBACK_MODEL"),
		ReasoningEffort:         os.Getenv("TAPIS_REASONING_EFFORT"),
		FallbackReasoningEffort: os.Getenv("TAPIS_FALLBACK_REASONING_EFFORT"),
		GeminiKey:               os.Getenv("GEMINI_API_KEY"),
		AnthropicKey:            os.Getenv("ANTHROPIC_API_KEY"),
		AlertWebhookURL:         os.Getenv("TAPIS_ALERT_WEBHOOK_URL"),
		PublicBaseURL:           os.Getenv("TAPIS_PUBLIC_URL"),
	})

	ctx, cancelSources := context.WithCancel(context.Background())
	defer cancelSources()
	for _, p := range pipelines {
		cfg, err := pipeline.LoadFile(p)
		if err != nil {
			return err
		}
		if err := eng.RegisterPipeline(ctx, cfg); err != nil {
			return fmt.Errorf("register pipeline %s: %w", cfg.Pipeline, err)
		}
		fmt.Printf("  + pipeline loaded: %s (v%d, source=%s, %d validators, sink=%s)\n",
			cfg.Pipeline, cfg.Version, cfg.Source.Type, len(cfg.Validators), cfg.Sink.Type)
	}
	if err := eng.LoadPersistedPipelines(ctx); err != nil {
		return fmt.Errorf("load persisted pipelines: %w", err)
	}
	defer sink.ResetSinkPools()
	if recExt, recDel, recErr := eng.RecoverInterrupted(ctx); recErr == nil && (recExt > 0 || recDel > 0) {
		fmt.Printf("  + crash recovery: %d extracting -> needs_review, %d delivering -> outbox retry\n", recExt, recDel)
	}
	eng.StartDeliveryOutbox(ctx)
	watchers := eng.StartSources(ctx)
	if watchers > 0 {
		fmt.Printf("  + background source watchers active: %d\n", watchers)
	}

	srv := api.NewServer(st, eng, version)
	resolvedAuth := strings.TrimSpace(*authToken)
	if resolvedAuth == "" {
		resolvedAuth = strings.TrimSpace(os.Getenv("TAPIS_AUTH_TOKEN"))
	}
	if resolvedAuth != "" {
		srv.SetAuthToken(resolvedAuth)
	}
	resolvedUsers := strings.TrimSpace(*usersSpec)
	if resolvedUsers == "" {
		resolvedUsers = strings.TrimSpace(os.Getenv("TAPIS_USERS"))
	}
	if resolvedUsers != "" {
		srv.SetUsers(resolvedUsers)
	}
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return ctx
		},
	}

	mode := "demo (configure BYOK in Settings UI or set GEMINI_API_KEY / ANTHROPIC_API_KEY / TAPIS_API_KEY)"
	if strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "" {
		mode = "BYOK Google Gemini"
	} else if strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")) != "" {
		mode = "BYOK Anthropic Claude"
	} else if strings.TrimSpace(os.Getenv("TAPIS_API_KEY")) != "" {
		mode = "BYOK OpenAI-compatible VLM"
	}

	url := *addr
	if strings.HasPrefix(url, ":") {
		url = "http://localhost" + url
	} else if !strings.HasPrefix(url, "http") {
		url = "http://" + url
	}
	authStatus := "disabled (local dev mode; set TAPIS_AUTH_TOKEN or TAPIS_USERS to lock)"
	if resolvedUsers != "" {
		authStatus = "enabled (multi-user RBAC: admin/manager/clerk)"
	} else if resolvedAuth != "" {
		authStatus = "enabled (single-token admin lock)"
	}
	fmt.Printf("\ntapis %s listening on %s\n", version, url)
	fmt.Printf("  extractor : %s\n", mode)
	fmt.Printf("  auth      : %s\n", authStatus)
	fmt.Printf("  database  : %s\n", *dbPath)
	fmt.Printf("  workbench : %s\n\n", url)

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case err := <-errCh:
		return err
	case <-sigCh:
		fmt.Println("\nshutting down tapis...")
		cancelSources()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpErr := httpSrv.Shutdown(shutCtx)
		eng.Shutdown(shutCtx)
		return httpErr
	}
}

func runValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: tapis validate <pipeline.yaml> [more.yaml...]")
	}
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}
	paths := fs.Args()
	if len(paths) == 0 {
		return fmt.Errorf("provide at least one pipeline YAML path")
	}
	for _, path := range paths {
		cfg, err := pipeline.LoadFile(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		fmt.Printf("OK  %s (pipeline=%s, fields=%d, validators=%d, sink=%s)\n",
			path, cfg.Pipeline, len(cfg.Schema), len(cfg.Validators), cfg.Sink.Type)
	}
	return nil
}

func runIngest(args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	pipe := fs.String("pipeline", "supplier_invoices", "Target pipeline name (ignored when --auto is set)")
	autoRoute := fs.Bool("auto", false, "Auto-classify documents across registered pipelines via declarative match_keywords")
	splitPDF := fs.Bool("split", false, "Split multi-page PDF batches into standalone single-page documents")
	filePath := fs.String("file", "", "Path to a single document file to ingest")
	dirPath := fs.String("dir", "", "Path to a directory of files for batch ingestion")
	concurrency := fs.Int("concurrency", 4, "Parallel upload workers when using --dir")
	serverURL := fs.String("server", "http://localhost:8080", "Running Tapis server URL")
	token := fs.String("token", "", "Optional API token (defaults to TAPIS_AUTH_TOKEN env)")
	username := fs.String("user", "", "Optional username when connecting to a multi-user RBAC server (TAPIS_USERS)")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}
	resolvedToken := strings.TrimSpace(*token)
	if resolvedToken == "" {
		resolvedToken = strings.TrimSpace(os.Getenv("TAPIS_AUTH_TOKEN"))
	}
	resolvedUser := strings.TrimSpace(*username)
	if strings.TrimSpace(*filePath) == "" && strings.TrimSpace(*dirPath) == "" {
		return fmt.Errorf("either --file or --dir is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	client := &http.Client{Timeout: 90 * time.Second}

	if *filePath != "" {
		out, err := uploadSingleFile(ctx, client, *serverURL, *pipe, *filePath, resolvedUser, resolvedToken, *autoRoute, *splitPDF)
		if err != nil {
			return err
		}
		var pretty bytes.Buffer
		if json.Indent(&pretty, out, "", "  ") == nil {
			fmt.Println(pretty.String())
		} else {
			fmt.Println(string(out))
		}
		return nil
	}

	// Parallel batch directory ingestion
	entries, err := os.ReadDir(*dirPath)
	if err != nil {
		return err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			files = append(files, filepath.Join(*dirPath, e.Name()))
		}
	}
	if len(files) == 0 {
		fmt.Printf("no files found in %s\n", *dirPath)
		return nil
	}
	workers := *concurrency
	if workers <= 0 {
		workers = 1
	}

	jobs := make(chan string, len(files))
	for _, f := range files {
		jobs <- f
	}
	close(jobs)

	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		okCount     int
		failedCount int
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				if ctx.Err() != nil {
					return
				}
				out, err := uploadSingleFile(ctx, client, *serverURL, *pipe, f, resolvedUser, resolvedToken, *autoRoute, *splitPDF)
				mu.Lock()
				if err != nil {
					failedCount++
					fmt.Printf("ERR  %s -> %v\n", filepath.Base(f), err)
				} else {
					okCount++
					id, note := summarizeIngestResponse(out)
					fmt.Printf("OK   %s -> %s [%s]\n", filepath.Base(f), id, note)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	fmt.Printf("\nBatch complete: %d ingested, %d failed (total %d)\n", okCount, failedCount, len(files))
	if ctx.Err() != nil {
		return fmt.Errorf("interrupted: %w", ctx.Err())
	}
	if failedCount > 0 {
		return fmt.Errorf("%d file(s) failed", failedCount)
	}
	return nil
}

func summarizeIngestResponse(out []byte) (string, string) {
	var parsed struct {
		RoutedPipeline string `json:"routed_pipeline"`
		SplitCount     int    `json:"split_count"`
		Deduplicated   bool   `json:"deduplicated"`
		Document       struct {
			ID           string `json:"id"`
			Status       string `json:"status"`
			Deduplicated bool   `json:"deduplicated"`
			Document     *struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"document"`
		} `json:"document"`
	}
	_ = json.Unmarshal(out, &parsed)

	id := parsed.Document.ID
	status := parsed.Document.Status
	dedup := parsed.Deduplicated
	if id == "" && parsed.Document.Document != nil {
		id = parsed.Document.Document.ID
		status = parsed.Document.Document.Status
		dedup = dedup || parsed.Document.Deduplicated
	}
	if id == "" {
		id = "(unknown)"
	}
	parts := make([]string, 0, 3)
	if parsed.RoutedPipeline != "" {
		parts = append(parts, "pipeline="+parsed.RoutedPipeline)
	}
	if status != "" {
		parts = append(parts, status)
	}
	if parsed.SplitCount > 1 {
		parts = append(parts, fmt.Sprintf("%d split pages", parsed.SplitCount))
	}
	if dedup {
		parts = append(parts, "dedup")
	}
	return id, strings.Join(parts, ", ")
}

func uploadSingleFile(
	ctx context.Context,
	client *http.Client,
	serverURL, pipe, filePath, username, token string,
	autoRoute, splitPDF bool,
) ([]byte, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(raw); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(serverURL, "/") + "/api/v1/pipelines/" + url.PathEscape(pipe) + "/ingest"
	if autoRoute {
		endpoint = strings.TrimRight(serverURL, "/") + "/api/v1/route/ingest"
	}
	if splitPDF {
		endpoint += "?split=true"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		if username != "" {
			req.Header.Set("X-Tapis-User", username)
			req.Header.Set("X-Tapis-Token", token)
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusMultiStatus || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func runEval(args []string) error {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	pipe := fs.String("pipeline", "supplier_invoices", "Pipeline name to evaluate")
	dbPath := fs.String("db", "./data/tapis.db", "SQLite database path")
	provider := fs.String("provider", "", "Override provider (demo | gemini | anthropic | openai_compat)")
	model := fs.String("model", "", "Override model identifier")
	limit := fs.Int("limit", 50, "Max golden documents to evaluate")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	eng := engine.New(st, engine.Options{
		APIBase:                 os.Getenv("TAPIS_API_BASE"),
		APIKey:                  os.Getenv("TAPIS_API_KEY"),
		APIModel:                os.Getenv("TAPIS_MODEL"),
		FallbackModel:           os.Getenv("TAPIS_FALLBACK_MODEL"),
		ReasoningEffort:         os.Getenv("TAPIS_REASONING_EFFORT"),
		FallbackReasoningEffort: os.Getenv("TAPIS_FALLBACK_REASONING_EFFORT"),
		GeminiKey:               os.Getenv("GEMINI_API_KEY"),
		AnthropicKey:            os.Getenv("ANTHROPIC_API_KEY"),
	})
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := eng.LoadPersistedPipelines(ctx); err != nil {
		return err
	}
	cfg, ok := eng.GetPipeline(*pipe)
	if !ok {
		return fmt.Errorf("pipeline %q not found in %s", *pipe, *dbPath)
	}

	ext, resolvedModel, err := eng.SelectExtractorChecked(ctx, cfg, *provider, *model)
	if err != nil {
		return err
	}
	if err := eng.CheckMonthlyCap(ctx, ext); err != nil {
		return err
	}
	run, err := eval.RunGolden(ctx, st, cfg, ext, resolvedModel, *limit)
	if err != nil {
		return err
	}

	fmt.Printf("Tapis Golden Eval Run: %s\n", run.ID)
	fmt.Printf("  pipeline        : %s\n", run.PipelineName)
	fmt.Printf("  provider/model  : %s / %s\n", run.Provider, run.Model)
	fmt.Printf("  golden samples  : %d\n", run.SampleCount)
	fmt.Printf("  field accuracy  : %.1f%%\n", run.FieldAccuracy*100)
	fmt.Printf("  validator pass  : %.1f%%\n", run.ValidatorPass*100)
	fmt.Printf("  total cost      : $%.4f\n", run.TotalCostUSD)
	fmt.Printf("  avg latency     : %dms\n", run.AvgLatencyMS)
	return nil
}

func runTemplates(args []string) error {
	fs := flag.NewFlagSet("templates", flag.ContinueOnError)
	category := fs.String("category", "", "Optional folder category filter")
	region := fs.String("region", "", "Filter by region/country code (e.g. GLOBAL, AR, BR, EU, JP, KR, MY, SA, SG, US)")
	industry := fs.String("industry", "", "Filter by industry vertical (e.g. finance, logistics, legal, procurement, retail)")
	query := fs.String("query", "", "Optional keyword search across ID, title, description, tags, and languages")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}
	list, err := templates.List()
	if err != nil {
		return err
	}
	catFilter := strings.ToLower(strings.TrimSpace(*category))
	regFilter := strings.ToUpper(strings.TrimSpace(*region))
	indFilter := strings.ToLower(strings.TrimSpace(*industry))
	qFilter := strings.ToLower(strings.TrimSpace(*query))

	fmt.Printf("%-26s %-8s %-11s %-7s %-6s %s\n", "TEMPLATE ID", "REGION", "INDUSTRY", "FIELDS", "RULES", "TITLE")
	fmt.Println(strings.Repeat("-", 96))
	for _, t := range list {
		if catFilter != "" && strings.ToLower(t.Category) != catFilter {
			continue
		}
		if regFilter != "" && strings.ToUpper(t.Region) != regFilter {
			continue
		}
		if indFilter != "" && strings.ToLower(t.Industry) != indFilter {
			continue
		}
		if qFilter != "" {
			haystack := strings.ToLower(t.ID + " " + t.Pipeline + " " + t.Title + " " + t.Description + " " + t.Region + " " + t.Industry + " " + strings.Join(t.Tags, " ") + " " + strings.Join(t.Languages, " "))
			if !strings.Contains(haystack, qFilter) {
				continue
			}
		}
		fmt.Printf("%-26s %-8s %-11s %-7d %-6d %s\n", t.ID, t.Region, t.Industry, t.FieldCount, t.RuleCount, t.Title)
	}
	fmt.Println("\nScaffold any built-in or external community template:")
	fmt.Println("  tapis init --template <TEMPLATE ID> --out ./pipeline.yaml")
	fmt.Println("  tapis init --from https://raw.githubusercontent.com/.../pipeline.yaml --out ./pipeline.yaml")
	return nil
}

func runInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	tmplID := fs.String("template", "global/ap-invoice", "Built-in or external template ID / pipeline name (run `tapis templates` to list)")
	fromSource := fs.String("from", "", "Optional local YAML file path or https:// raw YAML URL to install a community template")
	outPath := fs.String("out", "", "Output YAML file path (defaults to ./<pipeline>.yaml)")
	force := fs.Bool("force", false, "Overwrite output file if it already exists")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}
	var (
		tmpl templates.Template
		err  error
	)
	if strings.TrimSpace(*fromSource) != "" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		tmpl, err = templates.LoadFromSource(ctx, *fromSource)
		if err != nil {
			return err
		}
	} else {
		var ok bool
		tmpl, ok, err = templates.Get(*tmplID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("unknown template %q (run `tapis templates` to list available templates)", *tmplID)
		}
	}
	target := strings.TrimSpace(*outPath)
	if target == "" {
		target = tmpl.Pipeline + ".yaml"
	}
	if !*force {
		if _, err := os.Stat(target); err == nil {
			return fmt.Errorf("file %s already exists (pass --force to overwrite)", target)
		}
	}
	if dir := filepath.Dir(target); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(target, []byte(tmpl.RawYAML), 0o644); err != nil {
		return err
	}
	fmt.Printf("Created %s from template %s (%s)\n", target, tmpl.ID, tmpl.Title)
	fmt.Printf("Run it immediately:\n  tapis up --pipeline %s\n", target)
	return nil
}

func runTest(args []string) error {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	pipePath := fs.String("pipeline", "", "Path to pipeline YAML file (optional if fixture specifies template_id)")
	fixturePath := fs.String("fixture", "", "Path to JSON fixture file with pass/fail cases")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}
	if strings.TrimSpace(*fixturePath) == "" {
		return fmt.Errorf("--fixture is required (e.g. tapis test --fixture templates/fixtures/eu-vat-invoice.json)")
	}
	suite, err := validator.LoadFixtureSuite(*fixturePath)
	if err != nil {
		return err
	}
	var cfg *pipeline.Config
	if strings.TrimSpace(*pipePath) != "" {
		cfg, err = pipeline.LoadFile(*pipePath)
		if err != nil {
			return err
		}
	} else if strings.TrimSpace(suite.TemplateID) != "" {
		tmpl, ok, err := templates.Get(suite.TemplateID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("fixture template_id %q not found (pass --pipeline explicitly)", suite.TemplateID)
		}
		cfg, err = pipeline.Parse([]byte(tmpl.RawYAML))
		if err != nil {
			return err
		}
	} else {
		return fmt.Errorf("--pipeline is required when fixture omits template_id")
	}

	results := validator.RunFixtureSuite(context.Background(), cfg, suite)
	failed := 0
	for _, r := range results {
		if r.Passed {
			fmt.Printf("PASS  [%s] %s\n", cfg.Pipeline, r.Name)
		} else {
			failed++
			fmt.Printf("FAIL  [%s] %s -> %s\n", cfg.Pipeline, r.Name, r.Detail)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d/%d fixture case(s) failed", failed, len(results))
	}
	fmt.Printf("\nAll %d fixture case(s) passed for %s.\n", len(results), cfg.Pipeline)
	return nil
}

func runMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dbPath := fs.String("db", "./data/tapis.db", "SQLite database path")
	dataDir := fs.String("data-dir", "./data", "Directory for uploaded blobs and default sinks")
	readOnly := fs.Bool("read-only", false, "Expose only read/validate/dry-run/export tools (block ingest, approve, reject)")
	allowPolicy := fs.Bool("allow-policy-approval", false, "Allow MCP agents to approve documents flagged by require_review_if triggers")
	var pipelines stringSliceFlag
	fs.Var(&pipelines, "pipeline", "Path to pipeline YAML file (repeatable)")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}

	if len(pipelines) == 0 {
		matches, _ := filepath.Glob("examples/pipelines/*.yaml")
		pipelines = append(pipelines, matches...)
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	eng := engine.New(st, engine.Options{
		DataDir:                 *dataDir,
		APIBase:                 os.Getenv("TAPIS_API_BASE"),
		APIKey:                  os.Getenv("TAPIS_API_KEY"),
		APIModel:                os.Getenv("TAPIS_MODEL"),
		FallbackModel:           os.Getenv("TAPIS_FALLBACK_MODEL"),
		ReasoningEffort:         os.Getenv("TAPIS_REASONING_EFFORT"),
		FallbackReasoningEffort: os.Getenv("TAPIS_FALLBACK_REASONING_EFFORT"),
		GeminiKey:               os.Getenv("GEMINI_API_KEY"),
		AnthropicKey:            os.Getenv("ANTHROPIC_API_KEY"),
		AlertWebhookURL:         os.Getenv("TAPIS_ALERT_WEBHOOK_URL"),
		PublicBaseURL:           os.Getenv("TAPIS_PUBLIC_URL"),
	})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	for _, p := range pipelines {
		cfg, err := pipeline.LoadFile(p)
		if err != nil {
			return err
		}
		if err := eng.RegisterPipeline(ctx, cfg); err != nil {
			return fmt.Errorf("register pipeline %s: %w", cfg.Pipeline, err)
		}
	}
	if err := eng.LoadPersistedPipelines(ctx); err != nil {
		return fmt.Errorf("load persisted pipelines: %w", err)
	}

	fmt.Fprintf(os.Stderr, "tapis mcp %s ready (db=%s, pipelines=%d, read_only=%v)\n",
		version, *dbPath, len(eng.ListPipelines()), *readOnly)

	srv := mcp.NewServer(st, eng, mcp.Options{
		Version:             version,
		ReadOnly:            *readOnly,
		AllowPolicyApproval: *allowPolicy,
	})
	if err := srv.ServeStdio(ctx, os.Stdin, os.Stdout); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func runContext(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(`tapis context - Export and import sovereign plain-text Tapis context bundles

Usage:
  tapis context export --out ./my-context [--db ./data/tapis.db] [--pipeline <name>] [--include-records]
  tapis context import --dir ./my-context [--db ./data/tapis.db] [--dry-run]

Export writes Git-ready YAML pipelines (inline secrets redacted by default), PII-masked
vendor learning rules (JSON + Markdown), manifest.json, and an agent-ready CONTEXT.md.`)
		return nil
	}
	switch args[0] {
	case "export":
		return runContextExport(args[1:])
	case "import":
		return runContextImport(args[1:])
	default:
		return fmt.Errorf("unknown context subcommand %q (use 'export' or 'import')", args[0])
	}
}

func runContextExport(args []string) error {
	fs := flag.NewFlagSet("context export", flag.ContinueOnError)
	outDir := fs.String("out", "./tapis-context", "Output directory for the plain-text context bundle")
	dbPath := fs.String("db", "./data/tapis.db", "SQLite database path")
	dataDir := fs.String("data-dir", "./data", "Data directory for engine initialization")
	pipeFilter := fs.String("pipeline", "", "Optional single pipeline name to export")
	includeRecords := fs.Bool("include-records", false, "Also export DELIVERED records as open JSONL per pipeline")
	includePII := fs.Bool("include-pii", false, "Include unmasked compliance.pii_fields (default false: masked)")
	includeSecrets := fs.Bool("include-secrets", false, "Include raw inline sink DSN/headers (default false: redacted)")
	var pipelines stringSliceFlag
	fs.Var(&pipelines, "pipeline-file", "Optional additional pipeline YAML file to include before exporting (repeatable)")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	eng := engine.New(st, engine.Options{DataDir: *dataDir})
	ctx := context.Background()
	for _, p := range pipelines {
		cfg, err := pipeline.LoadFile(p)
		if err != nil {
			return err
		}
		if err := eng.RegisterPipeline(ctx, cfg); err != nil {
			return fmt.Errorf("register pipeline %s: %w", cfg.Pipeline, err)
		}
	}
	if err := eng.LoadPersistedPipelines(ctx); err != nil {
		return fmt.Errorf("load persisted pipelines: %w", err)
	}

	res, err := ctxbundle.Export(ctx, st, eng, ctxbundle.ExportOptions{
		OutDir:         *outDir,
		Version:        version,
		PipelineFilter: *pipeFilter,
		IncludeRecords: *includeRecords,
		IncludePII:     *includePII,
		IncludeSecrets: *includeSecrets,
	})
	if err != nil {
		return err
	}
	fmt.Printf("Exported sovereign context bundle to %s\n", res.OutDir)
	fmt.Printf("  pipelines        : %d (%s)\n", len(res.Pipelines), strings.Join(res.Pipelines, ", "))
	fmt.Printf("  vendor rules     : %d\n", res.VendorRuleCount)
	if *includeRecords {
		fmt.Printf("  delivered records: %d\n", res.RecordCount)
	}
	fmt.Printf("  pii_masked=%v secrets_redacted=%v\n", res.PIIMasked, res.SecretsRedacted)
	return nil
}

func runContextImport(args []string) error {
	fs := flag.NewFlagSet("context import", flag.ContinueOnError)
	dir := fs.String("dir", "", "Directory containing a Tapis context bundle (pipelines/*.yaml, vendor_rules/*.json)")
	dbPath := fs.String("db", "./data/tapis.db", "Target SQLite database path")
	dryRun := fs.Bool("dry-run", false, "Validate bundle without writing to the database")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}
	if strings.TrimSpace(*dir) == "" {
		return fmt.Errorf("--dir is required (e.g. tapis context import --dir ./tapis-context)")
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	res, err := ctxbundle.Import(context.Background(), st, ctxbundle.ImportOptions{
		Dir:    *dir,
		DryRun: *dryRun,
	})
	if err != nil {
		return err
	}
	verb := "Imported"
	if res.DryRun {
		verb = "Validated (dry-run)"
	}
	fmt.Printf("%s context bundle from %s\n", verb, res.Dir)
	fmt.Printf("  pipelines    : %d (%s)\n", len(res.Pipelines), strings.Join(res.Pipelines, ", "))
	fmt.Printf("  vendor rules : %d\n", res.VendorRuleCount)
	return nil
}

func runProviders(args []string) error {
	fs := flag.NewFlagSet("providers", flag.ContinueOnError)
	category := fs.String("category", "", "Filter by category (cloud | gateway | local | builtin)")
	jsonOut := fs.Bool("json", false, "Output full provider and model catalog as JSON")
	if help, err := parseFlags(fs, args); err != nil {
		return err
	} else if help {
		return nil
	}

	all := extractor.Catalog()
	filtered := make([]extractor.ProviderSpec, 0, len(all))
	catFilter := strings.ToLower(strings.TrimSpace(*category))
	for _, p := range all {
		if catFilter != "" && strings.ToLower(p.Category) != catFilter {
			continue
		}
		filtered = append(filtered, p)
	}
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"providers": filtered})
	}

	fmt.Printf("%-14s %-26s %-13s %-26s %-22s %s\n", "PROVIDER", "NAME", "PROTOCOL", "DEFAULT MODEL", "ENV KEY", "LOCAL-ONLY")
	fmt.Println(strings.Repeat("-", 116))
	for _, p := range filtered {
		env := p.EnvKey
		if env == "" {
			env = "(none)"
		}
		local := "no"
		if p.LocalOnlySafe {
			local = "yes"
		}
		fmt.Printf("%-14s %-26s %-13s %-26s %-22s %s\n", p.ID, p.Name, p.Protocol, p.DefaultModel, env, local)
	}
	fmt.Printf("\nTotal: %d providers. Use `tapis providers --json` for full model IDs, context windows, and pricing.\n", len(filtered))
	return nil
}

func runAudit(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage:
  tapis audit verify [--db ./data/tapis.db] [--json]
  tapis audit list   [--db ./data/tapis.db] [--pipeline NAME] [--doc ID] [--limit 50] [--json]`)
		return nil
	}
	sub := args[0]
	fs := flag.NewFlagSet("audit "+sub, flag.ContinueOnError)
	dbPath := fs.String("db", "./data/tapis.db", "SQLite database path")
	pipelineFilter := fs.String("pipeline", "", "Filter by pipeline name (list only)")
	docFilter := fs.String("doc", "", "Filter by document ID (list only)")
	limit := fs.Int("limit", 50, "Max events to return (list only)")
	jsonOut := fs.Bool("json", false, "Output JSON")
	if help, err := parseFlags(fs, args[1:]); err != nil {
		return err
	} else if help {
		return nil
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open db %s: %w", *dbPath, err)
	}
	defer st.Close()

	switch sub {
	case "verify":
		report, err := st.VerifyAuditChain(context.Background())
		if err != nil {
			return err
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
		} else if report.Valid {
			fmt.Printf("AUDIT CHAIN OK: %d event(s) verified intact (head=%s)\n", report.TotalEvents, report.HeadHash)
		} else {
			fmt.Printf("AUDIT CHAIN TAMPERED: %s (seq=%d id=%s)\n", report.FailureReason, report.FirstTamperedSeq, report.FirstTamperedID)
		}
		if !report.Valid {
			return fmt.Errorf("audit chain integrity check failed: %s", report.FailureReason)
		}
		return nil

	case "list":
		events, err := st.ListAuditEvents(context.Background(), *pipelineFilter, *docFilter, *limit)
		if err != nil {
			return err
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(map[string]any{"events": events})
		}
		fmt.Printf("%-5s %-28s %-18s %-14s %-12s %s\n", "SEQ", "ACTION", "PIPELINE", "ACTOR", "HASH", "CREATED_AT")
		fmt.Println(strings.Repeat("-", 104))
		for _, ev := range events {
			shortHash := ev.EntryHash
			if len(shortHash) > 10 {
				shortHash = shortHash[:10]
			}
			fmt.Printf("%-5d %-28s %-18s %-14s %-12s %s\n", ev.Seq, ev.Action, ev.PipelineName, ev.Actor, shortHash, ev.CreatedAt)
		}
		fmt.Printf("\nTotal shown: %d event(s).\n", len(events))
		return nil

	default:
		return fmt.Errorf("unknown audit subcommand %q (use verify or list)", sub)
	}
}
