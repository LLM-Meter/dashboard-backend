package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestTokenRoundTrip(t *testing.T) {
	ti := NewTokenIssuer("secret", time.Hour)
	token, expiresAt, err := ti.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(expiresAt); d < 59*time.Minute || d > time.Hour {
		t.Errorf("expiresAt %v is not ~1h away", expiresAt)
	}
	id, err := ti.Parse(token)
	if err != nil || id != 42 {
		t.Fatalf("Parse = %d, %v; want 42, nil", id, err)
	}
}

func TestTokenRejected(t *testing.T) {
	ti := NewTokenIssuer("secret", time.Hour)
	good, _, _ := ti.Issue(42)

	expired := NewTokenIssuer("secret", time.Hour)
	expired.now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
	expiredToken, _, _ := expired.Issue(42)

	otherSecret, _, _ := NewTokenIssuer("other", time.Hour).Issue(42)

	noneAlg, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{
		Issuer: issuer, Subject: "42", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)

	tests := map[string]string{
		"garbage":      "not-a-token",
		"expired":      expiredToken,
		"wrong secret": otherSecret,
		"alg none":     noneAlg,
		"tampered":     good[:len(good)-2] + "xx",
		"api key":      "llm_demo_key_0001",
	}
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := ti.Parse(token); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}
