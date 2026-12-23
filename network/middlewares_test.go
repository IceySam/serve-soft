package network

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type testClaim struct {
	UserID int64  `json:"user_id"`
	Role   string `json:"role"`
}

func (c testClaim) Validate() error {
	if c.UserID <= 0 {
		return errors.New("invalid user id")
	}
	return nil
}

type ptrAuthClaim struct {
	UserID int64  `json:"user_id"`
	Role   string `json:"role"`
}

func (c *ptrAuthClaim) IsNil() bool {
	return c == nil
}

func (c *ptrAuthClaim) Validate() error {
	if c == nil || c.UserID <= 0 {
		return errors.New("invalid user id")
	}
	return nil
}

func signPtrAuthClaimToken(t *testing.T, secret string, method jwt.SigningMethod, payload *ptrAuthClaim, exp *jwt.NumericDate) string {
	t.Helper()

	claims := &AppClaims[*ptrAuthClaim]{
		Data: payload,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: exp,
		},
	}

	tok, err := jwt.NewWithClaims(method, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("failed to sign token: %v", err)
	}
	return tok
}

func okHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func TestExtractClientIP(t *testing.T) {
	tests := []struct {
		name       string
		trustProxy string
		xff        string
		remoteAddr string
		want       string
	}{
		{
			name:       "ignores X-Forwarded-For when TRUST_PROXY is false",
			trustProxy: "false",
			xff:        "203.0.113.10, 10.0.0.1",
			remoteAddr: "192.0.2.1:12345",
			want:       "192.0.2.1",
		},
		{
			name:       "uses first X-Forwarded-For IP when TRUST_PROXY is true",
			trustProxy: "true",
			xff:        " 203.0.113.10 , 10.0.0.1",
			remoteAddr: "192.0.2.1:12345",
			want:       "203.0.113.10",
		},
		{
			name:       "falls back to RemoteAddr when X-Forwarded-For is empty",
			trustProxy: "true",
			xff:        "",
			remoteAddr: "192.0.2.1:12345",
			want:       "192.0.2.1",
		},
		{
			name:       "returns raw RemoteAddr when no port is present",
			trustProxy: "false",
			remoteAddr: "192.0.2.1",
			want:       "192.0.2.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TRUST_PROXY", tt.trustProxy)

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tt.remoteAddr
			if tt.xff != "" {
				req.Header.Set("X-Forwarded-For", tt.xff)
			}

			if got := extractClientIP(req); got != tt.want {
				t.Errorf("extractClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMakeWhitelist(t *testing.T) {
	t.Setenv("TRUST_PROXY", "false")

	tests := []struct {
		name       string
		whitelist  string
		remoteAddr string
		wantStatus int
	}{
		{
			name:       "allows whitelisted IP",
			whitelist:  "10.0.0.1, 192.0.2.1 , 172.16.0.5",
			remoteAddr: "192.0.2.1:54321",
			wantStatus: http.StatusOK,
		},
		{
			name:       "blocks non-whitelisted IP",
			whitelist:  "10.0.0.1, 172.16.0.5",
			remoteAddr: "192.0.2.1:54321",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "blocks when whitelist is empty",
			whitelist:  "",
			remoteAddr: "192.0.2.1:54321",
			wantStatus: http.StatusForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mw := makeWhitelist(tt.whitelist)
			h := mw(http.HandlerFunc(okHandler))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tt.remoteAddr
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

func TestMakeGeneral(t *testing.T) {
	const configuredSecret = "super-secret-key"

	tests := []struct {
		name       string
		headerVal  string
		wantStatus int
	}{
		{
			name:       "missing Secret-Key header",
			headerVal:  "",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "invalid Secret-Key header",
			headerVal:  "wrong-secret",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "valid Secret-Key header",
			headerVal:  configuredSecret,
			wantStatus: http.StatusOK,
		},
		{
			name:       "valid Secret-Key header with surrounding spaces",
			headerVal:  "  " + configuredSecret + "  ",
			wantStatus: http.StatusOK,
		},
	}

	mw := makeGeneral(configuredSecret)
	h := mw(http.HandlerFunc(okHandler))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.headerVal != "" {
				req.Header.Set("Secret-Key", tt.headerVal)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d (note: fix variable shadowing in makeGeneral if 'invalid Secret-Key header' returns 200)", rec.Code, tt.wantStatus)
			}
		})
	}
}

func TestLogging(t *testing.T) {
	var flushed bool
	base := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
			flushed = true
		}
	})

	req := httptest.NewRequest(http.MethodPost, "/items", nil)
	rec := httptest.NewRecorder()

	logging(base).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if !flushed {
		t.Error("expected loggingResponseWriter to forward Flush()")
	}
}

func TestMakeAuth(t *testing.T) {
	const secret = "session-secret"
	const otherSecret = "2fa-secret"
	exp := jwt.NewNumericDate(time.Now().Add(5 * time.Minute))
	expiredExp := jwt.NewNumericDate(time.Now().Add(-5 * time.Minute))

	validToken := signPtrAuthClaimToken(t, secret, jwt.SigningMethodHS256, &ptrAuthClaim{UserID: 42, Role: "admin"}, exp)
	otherSecretToken := signPtrAuthClaimToken(t, otherSecret, jwt.SigningMethodHS256, &ptrAuthClaim{UserID: 42, Role: "admin"}, exp)
	invalidPayloadToken := signPtrAuthClaimToken(t, secret, jwt.SigningMethodHS256, &ptrAuthClaim{UserID: 0, Role: "admin"}, exp)
	nilPayloadToken := signPtrAuthClaimToken(t, secret, jwt.SigningMethodHS256, nil, exp)
	noExpToken := signPtrAuthClaimToken(t, secret, jwt.SigningMethodHS256, &ptrAuthClaim{UserID: 42, Role: "admin"}, nil)
	expiredToken := signPtrAuthClaimToken(t, secret, jwt.SigningMethodHS256, &ptrAuthClaim{UserID: 42, Role: "admin"}, expiredExp)
	hs512Token := signPtrAuthClaimToken(t, secret, jwt.SigningMethodHS512, &ptrAuthClaim{UserID: 42, Role: "admin"}, exp)

	if _, err := ParseToken[*ptrAuthClaim](invalidPayloadToken, secret); err == nil {
		t.Fatal("expected ParseToken to reject invalid pointer payload")
	}
	if _, err := ParseToken[*ptrAuthClaim](nilPayloadToken, secret); err == nil {
		t.Fatal("expected ParseToken to reject nil pointer payload")
	}
	if _, err := ParseToken[*ptrAuthClaim](noExpToken, secret); err == nil {
		t.Fatal("expected ParseToken to reject token without ExpiresAt")
	}
	if _, err := ParseToken[*ptrAuthClaim](expiredToken, secret); err == nil {
		t.Fatal("expected ParseToken to reject expired HS256 token")
	}

	tests := []struct {
		name       string
		secretKey  string
		authHeader string
		wantStatus int
		wantUserID int64
	}{
		{
			name:       "valid bearer token attaches claims",
			secretKey:  secret,
			authHeader: "Bearer " + validToken,
			wantStatus: http.StatusOK,
			wantUserID: 42,
		},
		{
			name:       "case-insensitive bearer scheme",
			secretKey:  secret,
			authHeader: "bearer " + validToken,
			wantStatus: http.StatusOK,
			wantUserID: 42,
		},
		{
			name:       "missing Authorization header",
			secretKey:  secret,
			authHeader: "",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "malformed Authorization header",
			secretKey:  secret,
			authHeader: "Basic " + validToken,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "empty secret key returns 500",
			secretKey:  "",
			authHeader: "Bearer " + validToken,
			wantStatus: http.StatusInternalServerError,
		},
		{
			name:       "token signed with different secret fails",
			secretKey:  secret,
			authHeader: "Bearer " + otherSecretToken,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "token failing pointer Validate() returns 401",
			secretKey:  secret,
			authHeader: "Bearer " + invalidPayloadToken,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "nil pointer payload returns 401",
			secretKey:  secret,
			authHeader: "Bearer " + nilPayloadToken,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "token without ExpiresAt returns 401",
			secretKey:  secret,
			authHeader: "Bearer " + noExpToken,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "wrong HMAC algorithm (HS512) rejected",
			secretKey:  secret,
			authHeader: "Bearer " + hs512Token,
			wantStatus: http.StatusUnauthorized,
		},
    {
			name:       "expired HS256 token returns 401",
			secretKey:  secret,
			authHeader: "Bearer " + expiredToken,
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotUserID int64
			mw := makeAuth[*ptrAuthClaim](tt.secretKey)
			h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				claims, ok := ClaimsFromContext[*ptrAuthClaim](r)
				if !ok || claims == nil || claims.Data == nil {
					t.Error("expected non-nil claims and payload in context")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				gotUserID = claims.Data.UserID
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantStatus == http.StatusOK && gotUserID != tt.wantUserID {
				t.Errorf("claims.Data.UserID = %d, want %d", gotUserID, tt.wantUserID)
			}
		})
	}
}

func TestChainedMiddleware(t *testing.T) {
	var order []string

	makeStep := func(name string) GeneralMiddleWare {
		return func(next http.Handler) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name+":before")
				next.ServeHTTP(w, r)
				order = append(order, name+":after")
			}
		}
	}

	final := func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
		w.WriteHeader(http.StatusOK)
	}

	chained := ChainedMiddleware(final, makeStep("first"), nil, makeStep("second"))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	chained.ServeHTTP(rec, req)

	want := []string{"first:before", "second:before", "handler", "second:after", "first:after"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("order[%d] = %q, want %q", i, order[i], want[i])
		}
	}
}
