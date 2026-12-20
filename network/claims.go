package network

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Claim struct {
	UserId     int64  `json:"id,omitempty"`
	FirstName  string `json:"fname,omitempty"`
	OtherNames string `json:"onames,omitempty"`
	Role       string `json:"role,omitempty"`
	Is2FA      bool   `json:"is_2fa,omitempty"`
	jwt.RegisteredClaims
}

type contextKey string

const claimsContextKey contextKey = "network_jwt_claims"

// ClaimsFromContext retrieves the validated JWT claims attached by auth middleware.
func ClaimsFromContext(r *http.Request) (*Claim, bool) {
	c, ok := r.Context().Value(claimsContextKey).(*Claim)
	return c, ok
}

// Validate runs custom validation automatically during jwt.ParseWithClaims (jwt/v5).
func (t *Claim) Validate() error {
	if t.Role == "" && !t.Is2FA {
		return errors.New("invalid role")
	}
	return nil
}

func GenerateClaim(
	id int64,
	firstName string,
	otherNames string,
	role string,
	expireSeconds int64,
	envSecretKey string,
) (*Claim, string, error) {
	if role == "" {
		return nil, "", errors.New("network: role is required")
	}
	if expireSeconds <= 0 {
		return nil, "", errors.New("network: expireSeconds must be greater than 0")
	}

	jwtSecret := os.Getenv(envSecretKey)
	if jwtSecret == "" {
		return nil, "", fmt.Errorf("network: %s environment variable is not set", envSecretKey)
	}

	now := time.Now()
	exp := now.Add(time.Duration(expireSeconds) * time.Second)

	c := &Claim{
		UserId:     id,
		FirstName:  firstName,
		OtherNames: otherNames,
		Role:       role,
		Is2FA:      false,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
	tokenString, err := token.SignedString([]byte(jwtSecret))
	if err != nil {
		return nil, "", fmt.Errorf("network: failed to sign token: %w", err)
	}

	return c, tokenString, nil
}

// GeneratePending2FAClaim generates a short-lived token (pending 2FA verification) after successful email/password validation.
func GeneratePending2FAClaim(
	id int64,
	role string,
	expireSeconds int64,
	envSecretKey string,
) (*Claim, string, error) {
	if expireSeconds <= 0 {
		return nil, "", errors.New("network: expireSeconds must be greater than 0")
	}

	jwtSecret := os.Getenv(envSecretKey)
	if jwtSecret == "" {
		return nil, "", fmt.Errorf("network: %s environment variable is not set", envSecretKey)
	}

	now := time.Now()
	exp := now.Add(time.Duration(expireSeconds) * time.Second)

	c := &Claim{
		UserId: id,
		Role:   role,
		Is2FA:  true,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
	tokenString, err := token.SignedString([]byte(jwtSecret))
	if err != nil {
		return nil, "", fmt.Errorf("network: failed to sign pending token: %w", err)
	}

	return c, tokenString, nil
}
