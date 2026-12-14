package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

const encPrefix = "enc:v1:"

// Cipher provides AES-256-GCM encryption for stored 115 credentials (cookies / tokens).
// It is backward-compatible with legacy plaintext values stored before encryption was enabled.
type Cipher struct {
	key []byte
}

func NewCipher(passphrase string) *Cipher {
	sum := sha256.Sum256([]byte("skystrm-skyproxy-kdf:" + passphrase))
	return &Cipher{key: sum[:]}
}

func (c *Cipher) Encrypt(plain string) string {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return ""
	}
	if strings.HasPrefix(plain, encPrefix) {
		return plain
	}
	if c == nil || len(c.key) != 32 {
		return plain
	}
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return plain
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return plain
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return plain
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(sealed)
}

func (c *Cipher) Decrypt(stored string) (string, error) {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return "", nil
	}
	if !strings.HasPrefix(stored, encPrefix) {
		// Backward-compatible legacy plaintext
		return stored, nil
	}
	if c == nil || len(c.key) != 32 {
		return "", errors.New("cipher not initialized")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, encPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// DecryptOrRaw returns decrypted text if encrypted, or original string on legacy plaintext/error.
func (c *Cipher) DecryptOrRaw(stored string) string {
	if !strings.HasPrefix(stored, encPrefix) {
		return stored
	}
	if out, err := c.Decrypt(stored); err == nil {
		return out
	}
	return ""
}
