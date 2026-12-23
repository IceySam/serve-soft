package network

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const claimsContextKey contextKey = "network_jwt_claims"

// PayloadValidator is optionally implemented by caller payloads passed to AppClaims[T].
type PayloadValidator interface {
	Validate() error
}

// NullablePayload is optionally implemented by pointer payloads so ParseToken
// can reject nil payloads without using reflection.
type NullablePayload interface {
	IsNil() bool
}

// AppClaims wraps any caller-defined payload alongside standard JWT RegisteredClaims.
type AppClaims[T any] struct {
	Data T `json:"data"`
	jwt.RegisteredClaims
}

// WithClaims returns a new context with the AppClaims attached.
func WithClaims[T any](ctx context.Context, c *AppClaims[T]) context.Context {
	return context.WithValue(ctx, claimsContextKey, c)
}

// ClaimsFromContext retrieves the JWT claims attached by auth middleware.
func ClaimsFromContext[T any](r *http.Request) (*AppClaims[T], bool) {
	if r == nil {
		return nil, false
	}
	c, ok := r.Context().Value(claimsContextKey).(*AppClaims[T])
	return c, ok
}

// GenerateToken signs any custom payload T as an HS256 JWT using the provided secret key.
func GenerateToken[T any](
	payload T,
	expireSeconds int64,
	secretKey string,
) (*AppClaims[T], string, error) {
	if expireSeconds <= 0 {
		return nil, "", errors.New("network: expireSeconds must be greater than 0")
	}
	if secretKey == "" {
		return nil, "", errors.New("network: secretKey is required")
	}
	if expireSeconds > math.MaxInt64/int64(time.Second) {
		return nil, "", errors.New("network: expireSeconds is too large")
	}

	now := time.Now()
	c := &AppClaims[T]{
		Data: payload,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Duration(expireSeconds) * time.Second)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
	tokenString, err := token.SignedString([]byte(secretKey))
	if err != nil {
		return nil, "", fmt.Errorf("network: failed to sign token: %w", err)
	}

	return c, tokenString, nil
}

// ParseToken verifies an HS256 JWT, parses AppClaims[T], rejects nil pointer
// payloads (when T implements NullablePayload), and runs PayloadValidator.
func ParseToken[T any](tokenString, secretKey string) (*AppClaims[T], error) {
	if secretKey == "" {
		return nil, errors.New("network: secretKey is required")
	}

	claims := &AppClaims[T]{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)

	token, err := parser.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		return []byte(secretKey), nil
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, jwt.ErrTokenInvalidClaims
	}

	if err := validatePayload(claims.Data); err != nil {
		return nil, err
	}

	return claims, nil
}

func validatePayload[T any](data T) error {
	if n, ok := any(data).(NullablePayload); ok && n.IsNil() {
		return errors.New("network: payload is nil")
	}

	if v, ok := any(data).(PayloadValidator); ok {
		return v.Validate()
	}

	if v, ok := any(&data).(PayloadValidator); ok {
		return v.Validate()
	}

	return nil
}
