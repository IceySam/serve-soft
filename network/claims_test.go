package network

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type testPayload struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"`
}

type validPayload struct {
	Scope string `json:"scope"`
}

func (p validPayload) Validate() error {
	if p.Scope == "" {
		return errors.New("missing scope")
	}
	return nil
}

type ptrValidPayload struct {
	Scope string `json:"scope"`
}

func (p *ptrValidPayload) Validate() error {
	if p == nil {
		return nil
	}
	if p.Scope == "" {
		return errors.New("missing scope")
	}
	return nil
}

func TestWithAndClaimsFromContext(t *testing.T) {
	if got, ok := ClaimsFromContext[testPayload](nil); ok || got != nil {
		t.Fatalf("nil request: got (%v, %v), want (nil, false)", got, ok)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if got, ok := ClaimsFromContext[testPayload](req); ok || got != nil {
		t.Fatalf("missing claims: got (%v, %v), want (nil, false)", got, ok)
	}

	claims := &AppClaims[testPayload]{
		Data: testPayload{UserID: "u-1", Role: "admin"},
	}
	req = req.WithContext(WithClaims(req.Context(), claims))

	got, ok := ClaimsFromContext[testPayload](req)
	if !ok || got != claims {
		t.Fatalf("attached claims: got (%v, %v), want (%v, true)", got, ok, claims)
	}

	if wrong, ok := ClaimsFromContext[validPayload](req); ok || wrong != nil {
		t.Fatalf("type mismatch: got (%v, %v), want (nil, false)", wrong, ok)
	}
}

func TestGenerateToken(t *testing.T) {
	const secret = "test-secret-key-at-least-32-bytes-long"

	for _, exp := range []int64{0, -1, -60} {
		claims, tok, err := GenerateToken(testPayload{UserID: "1"}, exp, secret)
		if err == nil || claims != nil || tok != "" {
			t.Fatalf("exp=%d: expected error, got claims=%v tok=%q err=%v", exp, claims, tok, err)
		}
	}

	claims, tok, err := GenerateToken(testPayload{UserID: "1"}, 60, "")
	if err == nil || claims != nil || tok != "" {
		t.Fatalf("empty secret: expected error, got claims=%v tok=%q err=%v", claims, tok, err)
	}

	tooLarge := int64(1) << 60
	claims, tok, err = GenerateToken(testPayload{UserID: "1"}, tooLarge, secret)
	if err == nil || claims != nil || tok != "" {
		t.Fatalf("overflow expireSeconds: expected error, got claims=%v tok=%q err=%v", claims, tok, err)
	}

	payload := testPayload{UserID: "u-42", Role: "member"}
	before := time.Now().Add(-time.Second)

	claims, tokenStr, err := GenerateToken(payload, 300, secret)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if claims == nil || strings.Count(tokenStr, ".") != 2 {
		t.Fatalf("unexpected token/claims: claims=%v tok=%q", claims, tokenStr)
	}

	parsed, err := ParseToken[testPayload](tokenStr, secret)
	if err != nil {
		t.Fatalf("ParseToken failed: %v", err)
	}
	if parsed.Data != payload {
		t.Fatalf("payload = %+v, want %+v", parsed.Data, payload)
	}
	if parsed.IssuedAt == nil || parsed.IssuedAt.Time.Before(before) {
		t.Fatalf("unexpected IssuedAt: %v", parsed.IssuedAt)
	}
	if parsed.ExpiresAt == nil || !parsed.ExpiresAt.Time.After(parsed.IssuedAt.Time) {
		t.Fatalf("unexpected ExpiresAt: %v", parsed.ExpiresAt)
	}
}

func TestParseToken(t *testing.T) {
	const secret = "test-secret-key-at-least-32-bytes-long"

	if _, err := ParseToken[testPayload]("a.b.c", ""); err == nil {
		t.Fatal("expected error for empty secret")
	}

	// Valid payload with PayloadValidator (value receiver)
	_, okTok, err := GenerateToken(validPayload{Scope: "read"}, 300, secret)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	parsedValid, err := ParseToken[validPayload](okTok, secret)
	if err != nil || parsedValid.Data.Scope != "read" {
		t.Fatalf("ParseToken validPayload = (%+v, %v)", parsedValid, err)
	}

	// Invalid payload fails PayloadValidator (value receiver)
	_, badTok, err := GenerateToken(validPayload{Scope: ""}, 300, secret)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if _, err := ParseToken[validPayload](badTok, secret); err == nil {
		t.Fatal("expected PayloadValidator error for empty scope")
	}

	// Invalid payload fails PayloadValidator (pointer receiver via &claims.Data)
	_, badPtrTok, err := GenerateToken(ptrValidPayload{Scope: ""}, 300, secret)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if _, err := ParseToken[ptrValidPayload](badPtrTok, secret); err == nil {
		t.Fatal("expected pointer PayloadValidator error for empty scope")
	}

	// Wrong secret rejected
	if _, err := ParseToken[testPayload](okTok, "wrong-secret-key-at-least-32-bytes-long"); err == nil {
		t.Fatal("expected error for wrong secret")
	}

	// Wrong HMAC algorithm (HS512) rejected
	hs512Tok, err := jwt.NewWithClaims(jwt.SigningMethodHS512, &AppClaims[testPayload]{
		Data: testPayload{UserID: "u-1", Role: "admin"},
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute)),
		},
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("failed to sign HS512 token: %v", err)
	}
	if _, err := ParseToken[testPayload](hs512Tok, secret); err == nil {
		t.Fatal("expected error for HS512 token")
	}

	// Expired token rejected
	expTok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &AppClaims[testPayload]{
		Data: testPayload{UserID: "u-1", Role: "admin"},
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		},
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("failed to sign expired token: %v", err)
	}
	parsedErrClaims := &AppClaims[testPayload]{}
	_, err = jwt.ParseWithClaims(expTok, parsedErrClaims, func(token *jwt.Token) (any, error) {
		return []byte(secret), nil
	})
	if !errors.Is(err, jwt.ErrTokenExpired) {
		t.Fatalf("expected %v, got %v", jwt.ErrTokenExpired, err)
	}
	if _, err := ParseToken[testPayload](expTok, secret); !errors.Is(err, jwt.ErrTokenExpired) {
		t.Fatalf("ParseToken expired: got %v, want %v", err, jwt.ErrTokenExpired)
	}
}

func TestParseToken_PointerPayload(t *testing.T) {
	const secret = "test-secret-key-at-least-32-bytes-long"

	sign := func(payload *ptrValidPayload) string {
		t.Helper()
		claims := &AppClaims[*ptrValidPayload]{
			Data: payload,
			RegisteredClaims: jwt.RegisteredClaims{
				IssuedAt:  jwt.NewNumericDate(time.Now()),
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute)),
			},
		}
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
		if err != nil {
			t.Fatalf("failed to sign token: %v", err)
		}
		return tok
	}

	t.Run("nil pointer payload passes Validate", func(t *testing.T) {
		tok := sign(nil)
		parsed, err := ParseToken[*ptrValidPayload](tok, secret)
		if err != nil {
			t.Fatalf("unexpected error for nil pointer payload: %v", err)
		}
		if parsed.Data != nil {
			t.Fatalf("expected nil Data, got %+v", parsed.Data)
		}
	})

	t.Run("non-nil pointer with empty scope fails Validate", func(t *testing.T) {
		tok := sign(&ptrValidPayload{Scope: ""})
		if _, err := ParseToken[*ptrValidPayload](tok, secret); err == nil {
			t.Fatal("expected validation error for empty scope, got nil")
		}
	})

	t.Run("non-nil pointer with valid scope succeeds", func(t *testing.T) {
		tok := sign(&ptrValidPayload{Scope: "write"})
		parsed, err := ParseToken[*ptrValidPayload](tok, secret)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if parsed.Data == nil || parsed.Data.Scope != "write" {
			t.Fatalf("unexpected Data: %+v", parsed.Data)
		}
	})
}
