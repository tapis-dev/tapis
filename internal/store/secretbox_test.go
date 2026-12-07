package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretBoxEncryptsBYOKKeysAtRest(t *testing.T) {
	t.Setenv("TAPIS_MASTER_KEY", "test-master-key-2026")

	sealed, err := SealSecret("sk-live-secret-12345")
	if err != nil {
		t.Fatalf("SealSecret: %v", err)
	}
	if !strings.HasPrefix(sealed, secretBoxPrefix) || strings.Contains(sealed, "sk-live-secret") {
		t.Fatalf("expected encrypted ciphertext, got %q", sealed)
	}
	opened, err := OpenSecret(sealed)
	if err != nil || opened != "sk-live-secret-12345" {
		t.Fatalf("OpenSecret round-trip failed: got %q err=%v", opened, err)
	}

	// Verify SaveSettings / GetSettings round-trip encrypts raw DB column.
	st, err := Open(filepath.Join(t.TempDir(), "tapis.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	if err := st.SaveSettings(ctx, RuntimeSettings{GeminiKey: "AIza-secret-xyz"}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	var rawVal string
	if err := st.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'gemini_key'`).Scan(&rawVal); err != nil {
		t.Fatalf("query raw value: %v", err)
	}
	if !strings.HasPrefix(rawVal, secretBoxPrefix) {
		t.Fatalf("expected encrypted value in sqlite, got %q", rawVal)
	}
	rt, err := st.GetSettings(ctx)
	if err != nil || rt.GeminiKey != "AIza-secret-xyz" {
		t.Fatalf("GetSettings decrypted mismatch: got %q err=%v", rt.GeminiKey, err)
	}
}
