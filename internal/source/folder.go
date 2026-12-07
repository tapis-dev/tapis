package source

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
)

// FolderSource polls a local directory for new documents matching accepted extensions.
// Exact duplicate detection across restarts is handled by the engine's SHA-256 index.
type FolderSource struct {
	PipelineName string
	Dir          string
	PollInterval time.Duration
	Accept       map[string]struct{}
	seen         map[string]int64
}

func NewFolder(pipelineName, dir string, pollInterval time.Duration, accept []string) *FolderSource {
	if pollInterval <= 0 {
		pollInterval = 5 * time.Second
	}
	extSet := make(map[string]struct{}, len(accept))
	for _, ext := range accept {
		e := strings.ToLower(strings.TrimSpace(ext))
		if e != "" && !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		if e != "" {
			extSet[e] = struct{}{}
		}
	}
	return &FolderSource{
		PipelineName: pipelineName,
		Dir:          dir,
		PollInterval: pollInterval,
		Accept:       extSet,
		seen:         make(map[string]int64),
	}
}

func (f *FolderSource) Name() string { return "folder" }

func (f *FolderSource) Watch(ctx context.Context, emit func(plugin.RawDocument) error) error {
	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return fmt.Errorf("create watch dir %s: %w", f.Dir, err)
	}
	if err := f.scanOnce(ctx, emit); err != nil && ctx.Err() != nil {
		return ctx.Err()
	}

	ticker := time.NewTicker(f.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			_ = f.scanOnce(ctx, emit)
		}
	}
}

func (f *FolderSource) scanOnce(ctx context.Context, emit func(plugin.RawDocument) error) error {
	entries, err := os.ReadDir(f.Dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if len(f.Accept) > 0 {
			if _, ok := f.Accept[ext]; !ok {
				continue
			}
		}
		fullPath := filepath.Join(f.Dir, entry.Name())
		info, err := entry.Info()
		if err != nil || info.Size() == 0 {
			continue
		}
		mod := info.ModTime().UnixNano()
		if prev, ok := f.seen[fullPath]; ok && prev == mod {
			continue
		}

		raw, err := os.ReadFile(fullPath)
		if err != nil || len(raw) == 0 {
			continue
		}
		doc := plugin.RawDocument{
			Pipeline:    f.PipelineName,
			Filename:    entry.Name(),
			ContentType: detectMIME(entry.Name(), raw),
			Bytes:       raw,
			SourceMeta: map[string]string{
				"origin":      "folder_watch",
				"source_path": fullPath,
			},
		}
		if err := emit(doc); err == nil {
			f.seen[fullPath] = mod
		}
	}
	return nil
}

func detectMIME(filename string, raw []byte) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".txt":
		return "text/plain; charset=utf-8"
	default:
		return http.DetectContentType(raw)
	}
}
