package p115

import (
	"testing"
)

func TestParseCookieCredentialAndRange(t *testing.T) {
	cr, err := ParseCookieCredential("UID=12345_A1_17000; CID=abc123; SEID=xyz789; KID=kid001;")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cr.UID != "12345_A1_17000" || cr.CID != "abc123" || cr.SEID != "xyz789" || cr.KID != "kid001" {
		t.Fatalf("unexpected cred: %+v", cr)
	}

	if _, err := ParseCookieCredential("UID=only"); err == nil {
		t.Fatalf("expected error for incomplete cookie")
	}

	s, e, err := ParseSignRange("1024-132095")
	if err != nil || s != 1024 || e != 132095 {
		t.Fatalf("unexpected range: %d-%d err=%v", s, e, err)
	}
	if _, _, err := ParseSignRange("bad"); err == nil {
		t.Fatalf("expected error for invalid sign range")
	}
}

func TestErrorClassification(t *testing.T) {
	if !IsRateLimitError(errStr("115 rate limited (status 429)")) {
		t.Fatalf("expected rate limit true")
	}
	if !IsAuthError(errStr("Cookie 无效或已失效")) {
		t.Fatalf("expected auth error true")
	}
}

type errStr string

func (e errStr) Error() string { return string(e) }
