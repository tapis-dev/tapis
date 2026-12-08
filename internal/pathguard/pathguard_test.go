package pathguard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveSecretEnvBlocksCoreAndAllowsConnectorPrefixes(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "super-secret-gemini")
	t.Setenv("TAPIS_AUTH_TOKEN", "super-secret-admin")
	t.Setenv("TAPIS_SECRET_WEBHOOK", "hook-hmac-123")
	t.Setenv("CUSTOM_ERP_SECRET", "erp-secret-456")

	// Core secrets MUST be blocked even if listed in TAPIS_ALLOWED_SECRET_ENVS!
	t.Setenv("TAPIS_ALLOWED_SECRET_ENVS", "GEMINI_API_KEY,CUSTOM_ERP_SECRET")
	if _, err := ResolveSecretEnv("GEMINI_API_KEY"); err == nil {
		t.Fatal("expected GEMINI_API_KEY to be hard-blocked")
	}
	if _, err := ResolveSecretEnv("TAPIS_AUTH_TOKEN"); err == nil {
		t.Fatal("expected TAPIS_AUTH_TOKEN to be hard-blocked")
	}
	if _, err := ResolveSecretEnv("AWS_SECRET_ACCESS_KEY"); err == nil {
		t.Fatal("expected unlisted AWS_SECRET_ACCESS_KEY to be rejected by default")
	}

	// Safe prefix allowed by default
	val, err := ResolveSecretEnv("TAPIS_SECRET_WEBHOOK")
	if err != nil || val != "hook-hmac-123" {
		t.Fatalf("expected TAPIS_SECRET_WEBHOOK allowed, got val=%q err=%v", val, err)
	}
	// Explicitly allowlisted custom env allowed
	val, err = ResolveSecretEnv("CUSTOM_ERP_SECRET")
	if err != nil || val != "erp-secret-456" {
		t.Fatalf("expected CUSTOM_ERP_SECRET allowed via TAPIS_ALLOWED_SECRET_ENVS, got val=%q err=%v", val, err)
	}
}

func TestConfinePathBlocksTraversalAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	// Normal nested file inside root passes even when not yet created.
	okPath, err := ConfinePath(filepath.Join(root, "sub", "out.csv"), root)
	if err != nil {
		t.Fatalf("expected nested path inside root to pass, got %v", err)
	}
	if filepath.Base(okPath) != "out.csv" {
		t.Fatalf("unexpected resolved path %q", okPath)
	}

	// Direct traversal outside root rejected.
	if _, err := ConfinePath(filepath.Join(root, "..", "escape.csv"), root); err == nil {
		t.Fatal("expected .. path traversal to be blocked")
	}
	if _, err := ConfinePath("/etc/passwd", root); err == nil {
		t.Fatal("expected /etc/passwd to be blocked")
	}

	// Symlink escape inside root pointing outside rejected.
	linkPath := filepath.Join(root, "evil_link")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := ConfinePath(filepath.Join(linkPath, "pwn.csv"), root); err == nil {
		t.Fatal("expected symlink escape to be blocked")
	}
}
