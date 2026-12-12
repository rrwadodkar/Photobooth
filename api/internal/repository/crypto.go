package repository

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"os"
	"strings"
)

const encryptedPrefix = "enc:v1:"

func settingsEncryptionKey() []byte {
	raw := os.Getenv("SETTINGS_ENCRYPTION_KEY")
	if raw == "" {
		raw = os.Getenv("JWT_SECRET")
	}
	if raw == "" {
		raw = "default_secret_key_change_me_in_production"
	}
	sum := sha256.Sum256([]byte("photobooth-settings-v1:" + raw))
	return sum[:]
}

// EncryptSettingSecret encrypts sensitive fields (such as third-party AI API keys)
// with AES-256-GCM before persisting them to PostgreSQL.
func EncryptSettingSecret(plaintext string) string {
	trimmed := strings.TrimSpace(plaintext)
	if trimmed == "" || strings.HasPrefix(trimmed, encryptedPrefix) {
		return trimmed
	}
	block, err := aes.NewCipher(settingsEncryptionKey())
	if err != nil {
		return trimmed
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return trimmed
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return trimmed
	}
	sealed := gcm.Seal(nonce, nonce, []byte(trimmed), nil)
	return encryptedPrefix + base64.StdEncoding.EncodeToString(sealed)
}

// DecryptSettingSecret decrypts an AES-256-GCM setting secret, passing through
// legacy plaintext values untouched for backward compatibility.
func DecryptSettingSecret(stored string) string {
	if !strings.HasPrefix(stored, encryptedPrefix) {
		return stored
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, encryptedPrefix))
	if err != nil {
		return ""
	}
	block, err := aes.NewCipher(settingsEncryptionKey())
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(raw) < gcm.NonceSize() {
		return ""
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	pt, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return ""
	}
	return string(pt)
}
