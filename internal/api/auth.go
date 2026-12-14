package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type jwtClaims struct {
	Sub     string `json:"sub"`
	Role    string `json:"role,omitempty"`     // "admin" (default) | "viewer"
	EmbyUID string `json:"emby_uid,omitempty"` // populated for viewer portal tokens
	Exp     int64  `json:"exp"`
}

func signToken(secret, user string, ttl time.Duration) string {
	return signClaims(secret, jwtClaims{
		Sub:  user,
		Role: "admin",
		Exp:  time.Now().Add(ttl).Unix(),
	})
}

func signViewerToken(secret, username, embyUID string, ttl time.Duration) string {
	return signClaims(secret, jwtClaims{
		Sub:     username,
		Role:    "viewer",
		EmbyUID: embyUID,
		Exp:     time.Now().Add(ttl).Unix(),
	})
}

func signClaims(secret string, claims jwtClaims) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	sigInput := header + "." + payload
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(sigInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return sigInput + "." + sig
}

func verifyTokenClaims(secret, token string) (*jwtClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid token format")
	}
	sigInput := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(sigInput))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return nil, errors.New("invalid signature")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var c jwtClaims
	if err := json.Unmarshal(payloadBytes, &c); err != nil {
		return nil, err
	}
	if time.Now().Unix() > c.Exp {
		return nil, errors.New("token expired")
	}
	if c.Role == "" {
		c.Role = "admin"
	}
	return &c, nil
}

func verifyToken(secret, token string) (string, error) {
	c, err := verifyTokenClaims(secret, token)
	if err != nil {
		return "", err
	}
	if c.Role != "admin" {
		return "", errors.New("admin privilege required")
	}
	return c.Sub, nil
}
