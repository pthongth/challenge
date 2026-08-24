package jwt

import (
	"errors"
	"strings"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
)

func TestNewProviderRejectsBadConfig(t *testing.T) {
	if _, err := NewProvider("", time.Minute); err == nil {
		t.Error("empty secret: want error, got nil")
	}
	if _, err := NewProvider("secret", 0); err == nil {
		t.Error("zero ttl: want error, got nil")
	}
}

func TestGenerateValidateRoundtrip(t *testing.T) {
	p, err := NewProvider("test-secret", time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	token, expiresAt, err := p.Generate("user-42", "u@example.com")
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if until := time.Until(expiresAt); until <= 50*time.Second || until > time.Minute {
		t.Errorf("expiry %v not within expected window", expiresAt)
	}

	claims, err := p.Validate(token)
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if claims.UserID != "user-42" || claims.Email != "u@example.com" {
		t.Errorf("claims = %+v, want user-42 / u@example.com", claims)
	}
}

func TestValidateRejectsBadTokens(t *testing.T) {
	p, _ := NewProvider("test-secret", time.Minute)
	otherSecret, _ := NewProvider("other-secret", time.Minute)

	goodToken, _, _ := p.Generate("user-1", "a@b.co")
	forged, _, _ := otherSecret.Generate("user-1", "a@b.co")

	expiredProvider, _ := NewProvider("test-secret", time.Millisecond)
	expired, _, _ := expiredProvider.Generate("user-1", "a@b.co")
	time.Sleep(5 * time.Millisecond)

	noneToken, _ := gojwt.NewWithClaims(gojwt.SigningMethodNone, gojwt.RegisteredClaims{
		Issuer:    "backend-challenge",
		Subject:   "user-1",
		ExpiresAt: gojwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(gojwt.UnsafeAllowNoneSignatureType)

	parts := strings.Split(goodToken, ".")
	tampered := parts[0] + "." + parts[1] + ".AAAA"

	for name, token := range map[string]string{
		"garbage":            "not-a-jwt",
		"empty":              "",
		"wrong secret":       forged,
		"expired":            expired,
		"alg none":           noneToken,
		"tampered signature": tampered,
		"missing final part": parts[0] + "." + parts[1],
	} {
		if _, err := p.Validate(token); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: error = %v, want ErrInvalidToken", name, err)
		}
	}

	if _, err := p.Validate(goodToken); err != nil {
		t.Errorf("good token rejected: %v", err)
	}
}
