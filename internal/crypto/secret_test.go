package crypto

import (
	"strings"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	c := NewCipher("test-secret-key-2026")
	orig := "UID=123456_A1_1700000; CID=abcdef; SEID=998877;"
	enc := c.Encrypt(orig)
	if !strings.HasPrefix(enc, encPrefix) {
		t.Fatalf("expected encrypted prefix, got %q", enc)
	}
	if enc == orig {
		t.Fatalf("ciphertext matched plaintext")
	}
	dec, err := c.Decrypt(enc)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	if dec != orig {
		t.Fatalf("expected %q, got %q", orig, dec)
	}
	// Legacy plaintext passthrough
	legacy, err := c.Decrypt("UID=plain; CID=1; SEID=2;")
	if err != nil || legacy != "UID=plain; CID=1; SEID=2;" {
		t.Fatalf("legacy plaintext failed: %q err=%v", legacy, err)
	}
	// Idempotent encrypt
	if enc2 := c.Encrypt(enc); enc2 != enc {
		t.Fatalf("expected idempotent encrypt")
	}
}
