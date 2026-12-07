package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"
)

const secretBoxPrefix = "enc:v1:"

// SecretBoxEncryptionEnabled reports whether TAPIS_MASTER_KEY is configured
// to encrypt persisted BYOK API keys at rest with AES-256-GCM.
func SecretBoxEncryptionEnabled() bool {
	return strings.TrimSpace(os.Getenv("TAPIS_MASTER_KEY")) != ""
}

func masterAEAD() (cipher.AEAD, bool, error) {
	raw := strings.TrimSpace(os.Getenv("TAPIS_MASTER_KEY"))
	if raw == "" {
		return nil, false, nil
	}
	key := sha256.Sum256([]byte("tapis-secretbox-v1:" + raw))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, true, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, true, err
	}
	return aead, true, nil
}

// SealSecret encrypts plaintext with AES-256-GCM when TAPIS_MASTER_KEY is set.
// When TAPIS_MASTER_KEY is unset (local dev), it stores plaintext unchanged.
func SealSecret(plaintext string) (string, error) {
	trimmed := strings.TrimSpace(plaintext)
	if trimmed == "" {
		return "", nil
	}
	aead, enabled, err := masterAEAD()
	if err != nil || !enabled {
		return trimmed, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nonce, nonce, []byte(trimmed), nil)
	return secretBoxPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// OpenSecret decrypts an AES-256-GCM sealed secret if prefixed with enc:v1:.
// Legacy plaintext values remain readable for seamless zero-downtime migration.
func OpenSecret(stored string) (string, error) {
	if !strings.HasPrefix(stored, secretBoxPrefix) {
		return stored, nil
	}
	aead, enabled, err := masterAEAD()
	if err != nil {
		return "", err
	}
	if !enabled {
		return "", fmt.Errorf("stored secret is encrypted; set TAPIS_MASTER_KEY to decrypt")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, secretBoxPrefix))
	if err != nil {
		return "", fmt.Errorf("decode sealed secret: %w", err)
	}
	ns := aead.NonceSize()
	if len(raw) < ns {
		return "", fmt.Errorf("corrupted sealed secret")
	}
	plain, err := aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt sealed secret: %w", err)
	}
	return string(plain), nil
}
