package bot

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestWeComCryptoRoundTrip(t *testing.T) {
	rawKey := []byte("0123456789abcdef0123456789abcdef") // 32 bytes
	encKey := strings.TrimRight(base64.StdEncoding.EncodeToString(rawKey), "=")

	c, err := NewWeComCrypto("testtoken", encKey, "ww1234567890")
	if err != nil {
		t.Fatal(err)
	}
	msg := `<xml><Content><![CDATA[/status]]></Content></xml>`
	cipherB64, err := c.Encrypt([]byte(msg))
	if err != nil {
		t.Fatal(err)
	}
	sig := c.Signature("1700000000", "nonce123", cipherB64)
	if len(sig) != 40 {
		t.Fatalf("expected 40-char sha1 hex, got %d", len(sig))
	}
	plain, err := c.Decrypt(cipherB64)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != msg {
		t.Fatalf("round-trip mismatch: got %q, want %q", string(plain), msg)
	}
}
