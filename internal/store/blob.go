package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// BlobStore abstracts raw document binary persistence (local filesystem by default,
// cleanly swappable for object storage such as S3/R2/GCS in multi-node deployments).
type BlobStore interface {
	Put(ctx context.Context, pipelineName, filename string, data []byte) (locator string, err error)
	Read(ctx context.Context, locator string) ([]byte, error)
	Delete(ctx context.Context, locator string) error
}

// LocalBlobStore stores uploaded raw documents on the local filesystem under BaseDir/blobs/<pipeline>/.
type LocalBlobStore struct {
	BaseDir string
}

// NewLocalBlobStore constructs a local filesystem BlobStore rooted at dataDir.
func NewLocalBlobStore(dataDir string) *LocalBlobStore {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = "./data"
	}
	return &LocalBlobStore{BaseDir: dataDir}
}

func (l *LocalBlobStore) Put(_ context.Context, pipelineName, filename string, data []byte) (string, error) {
	dir := filepath.Join(l.BaseDir, "blobs", filepath.Base(strings.TrimSpace(pipelineName)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create blob dir: %w", err)
	}
	safeName := filepath.Base(strings.TrimSpace(filename))
	if safeName == "" || safeName == "." || safeName == ".." {
		safeName = "document.bin"
	}
	target := filepath.Join(dir, safeName)
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", fmt.Errorf("write blob: %w", err)
	}
	return target, nil
}

func (l *LocalBlobStore) Read(_ context.Context, locator string) ([]byte, error) {
	if strings.TrimSpace(locator) == "" {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(locator)
}

func (l *LocalBlobStore) Delete(_ context.Context, locator string) error {
	if strings.TrimSpace(locator) == "" {
		return nil
	}
	err := os.Remove(locator)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

var _ BlobStore = (*LocalBlobStore)(nil)
