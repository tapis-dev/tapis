package source

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
)

const maxFolderFileBytes = 25 << 20 // 25 MiB

type fileFingerprint struct {
	size    int64
	modNano int64
}

// FolderSource polls a local directory for new documents matching accepted extensions.
// Exact duplicate detection across restarts is handled by the engine's SHA-256 index.
type FolderSource struct {
	PipelineName string
	Dir          string
	PollInterval time.Duration
	Accept       map[string]struct{}
	seen         map[string]fileFingerprint
	pending      map[string]fileFingerprint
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
		seen:         make(map[string]fileFingerprint),
		pending:      make(map[string]fileFingerprint),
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
			if err := f.scanOnce(ctx, emit); err != nil && ctx.Err() == nil {
				slog.Warn("folder_scan_failed", "pipeline", f.PipelineName, "dir", f.Dir, "error", err)
			}
		}
	}
}

func isTempDownloadName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, ".") ||
		strings.HasSuffix(lower, ".tmp") ||
		strings.HasSuffix(lower, ".part") ||
		strings.HasSuffix(lower, ".crdownload") ||
		strings.HasSuffix(lower, ".filepart")
}

func (f *FolderSource) scanOnce(ctx context.Context, emit func(plugin.RawDocument) error) error {
	entries, err := os.ReadDir(f.Dir)
	if err != nil {
		return err
	}
	present := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := entry.Name()
		// Reject directories, symlinks, FIFOs, sockets, device nodes, and in-progress temp files.
		if !entry.Type().IsRegular() || isTempDownloadName(name) {
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if len(f.Accept) > 0 {
			if _, ok := f.Accept[ext]; !ok {
				continue
			}
		}
		fullPath := filepath.Join(f.Dir, name)
		present[fullPath] = struct{}{}

		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			continue
		}
		if info.Size() > maxFolderFileBytes {
			slog.Warn("folder_file_too_large", "pipeline", f.PipelineName, "file", name, "size", info.Size())
			f.seen[fullPath] = fileFingerprint{size: info.Size(), modNano: info.ModTime().UnixNano()}
			continue
		}
		fp := fileFingerprint{size: info.Size(), modNano: info.ModTime().UnixNano()}
		if prev, ok := f.seen[fullPath]; ok && prev == fp {
			continue
		}
		// Require file fingerprint (size + mtime) to remain stable across 2 consecutive polls
		// so half-written SFTP/copier files are never ingested mid-write.
		if pend, ok := f.pending[fullPath]; !ok || pend != fp {
			f.pending[fullPath] = fp
			continue
		}
		delete(f.pending, fullPath)

		raw, err := readRegularFileBounded(fullPath, maxFolderFileBytes)
		if err != nil {
			slog.Warn("folder_file_read_failed", "pipeline", f.PipelineName, "file", name, "error", err)
			continue
		}
		if len(raw) == 0 {
			continue
		}
		// Confirm the file did not mutate while being read.
		if afterInfo, err := os.Lstat(fullPath); err != nil || !afterInfo.Mode().IsRegular() ||
			afterInfo.Size() != fp.size || afterInfo.ModTime().UnixNano() != fp.modNano {
			continue
		}

		doc := plugin.RawDocument{
			Pipeline:    f.PipelineName,
			Filename:    name,
			ContentType: detectMIME(name, raw),
			Bytes:       raw,
			SourceMeta: map[string]string{
				"origin":      "folder_watch",
				"source_path": fullPath,
			},
		}
		if err := emit(doc); err == nil {
			f.seen[fullPath] = fp
		} else {
			slog.Warn("folder_emit_failed", "pipeline", f.PipelineName, "file", name, "error", err)
		}
	}

	// Prune deleted/moved files so seen/pending maps never grow without bound.
	for p := range f.seen {
		if _, ok := present[p]; !ok {
			delete(f.seen, p)
		}
	}
	for p := range f.pending {
		if _, ok := present[p]; !ok {
			delete(f.pending, p)
		}
	}
	return nil
}

func readRegularFileBounded(fullPath string, maxBytes int64) ([]byte, error) {
	linfo, err := os.Lstat(fullPath)
	if err != nil {
		return nil, err
	}
	if !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("skipping non-regular file %s", filepath.Base(fullPath))
	}
	fh, err := os.Open(fullPath)
	if err != nil {
		return nil, err
	}
	defer fh.Close()

	st, err := fh.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("file changed to non-regular: %s", filepath.Base(fullPath))
	}
	if st.Size() > maxBytes {
		return nil, fmt.Errorf("file exceeds %d MiB limit", maxBytes>>20)
	}
	raw, err := io.ReadAll(io.LimitReader(fh, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, fmt.Errorf("file exceeds %d MiB limit", maxBytes>>20)
	}
	return raw, nil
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
