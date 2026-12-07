package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tapis-dev/tapis/internal/api"
	"github.com/tapis-dev/tapis/internal/engine"
	"github.com/tapis-dev/tapis/internal/pipeline"
	"github.com/tapis-dev/tapis/internal/store"
)

var version = "0.1.0-dev"

func main() {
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
  tapis validate <file...>  Validate one or more declarative pipeline YAML files
  tapis ingest [flags]      Send a local file into a running Tapis pipeline
  tapis version             Print version information

Examples:
  tapis up --pipeline examples/pipelines/supplier_invoices.yaml
  tapis validate examples/pipelines/supplier_invoices.yaml
  tapis ingest --pipeline supplier_invoices --file ./invoice.pdf`)
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func runUp(args []string) error {
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	addr := fs.String("addr", ":8080", "HTTP listen address")
	dbPath := fs.String("db", "./data/tapis.db", "SQLite database path")
	dataDir := fs.String("data-dir", "./data", "Directory for uploaded blobs and default sinks")
	var pipelines stringSliceFlag
	fs.Var(&pipelines, "pipeline", "Path to pipeline YAML file (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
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
		DataDir:      *dataDir,
		APIBase:      os.Getenv("TAPIS_API_BASE"),
		APIKey:       os.Getenv("TAPIS_API_KEY"),
		APIModel:     os.Getenv("TAPIS_MODEL"),
		GeminiKey:    os.Getenv("GEMINI_API_KEY"),
		AnthropicKey: os.Getenv("ANTHROPIC_API_KEY"),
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
	watchers := eng.StartSources(ctx)
	if watchers > 0 {
		fmt.Printf("  + background source watchers active: %d\n", watchers)
	}

	srv := api.NewServer(st, eng, version)
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	mode := "demo (set TAPIS_API_KEY for BYOK VLM)"
	if strings.TrimSpace(os.Getenv("TAPIS_API_KEY")) != "" {
		mode = "BYOK OpenAI-compatible VLM"
	}

	url := *addr
	if strings.HasPrefix(url, ":") {
		url = "http://localhost" + url
	} else if !strings.HasPrefix(url, "http") {
		url = "http://" + url
	}
	fmt.Printf("\ntapis %s listening on %s\n", version, url)
	fmt.Printf("  extractor : %s\n", mode)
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

	select {
	case err := <-errCh:
		return err
	case <-sigCh:
		fmt.Println("\nshutting down tapis...")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	}
}

func runValidate(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("provide at least one pipeline YAML path")
	}
	for _, path := range args {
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
	pipe := fs.String("pipeline", "supplier_invoices", "Target pipeline name")
	filePath := fs.String("file", "", "Path to document file to ingest")
	serverURL := fs.String("server", "http://localhost:8080", "Running Tapis server URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*filePath) == "" {
		return fmt.Errorf("--file is required")
	}

	raw, err := os.ReadFile(*filePath)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", filepath.Base(*filePath))
	if err != nil {
		return err
	}
	if _, err := part.Write(raw); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}

	endpoint := strings.TrimRight(*serverURL, "/") + "/api/v1/pipelines/" + *pipe + "/ingest"
	req, err := http.NewRequest(http.MethodPost, endpoint, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(out)))
	}

	var pretty bytes.Buffer
	if json.Indent(&pretty, out, "", "  ") == nil {
		fmt.Println(pretty.String())
	} else {
		fmt.Println(string(out))
	}
	return nil
}
