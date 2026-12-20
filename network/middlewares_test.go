package network

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func okHandler(called *bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if called != nil {
			*called = true
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}
}

func TestWhitelist(t *testing.T) {
	tests := []struct {
		name       string
		whitelist  string
		trustProxy string
		remoteAddr string
		xff        string
		wantStatus int
		wantCalled bool
	}{
		{
			name:       "allowed direct RemoteAddr",
			whitelist:  "127.0.0.1, 10.0.0.2",
			trustProxy: "false",
			remoteAddr: "10.0.0.2:54321",
			wantStatus: http.StatusOK,
			wantCalled: true,
		},
		{
			name:       "blocked direct RemoteAddr",
			whitelist:  "127.0.0.1",
			trustProxy: "false",
			remoteAddr: "192.168.1.50:1234",
			wantStatus: http.StatusForbidden,
			wantCalled: false,
		},
		{
			name:       "ignores X-Forwarded-For when TRUST_PROXY is false",
			whitelist:  "10.0.0.1",
			trustProxy: "false",
			remoteAddr: "192.168.1.50:1234",
			xff:        "10.0.0.1, 192.168.1.50",
			wantStatus: http.StatusForbidden,
			wantCalled: false,
		},
		{
			name:       "trusts first IP in X-Forwarded-For when TRUST_PROXY is true",
			whitelist:  "203.0.113.10",
			trustProxy: "true",
			remoteAddr: "192.168.1.50:1234",
			xff:        "203.0.113.10, 10.0.0.1",
			wantStatus: http.StatusOK,
			wantCalled: true,
		},
		{
			name:       "empty whitelist blocks all",
			whitelist:  "",
			trustProxy: "false",
			remoteAddr: "127.0.0.1:8080",
			wantStatus: http.StatusForbidden,
			wantCalled: false,
		},
		{
			name:       "RemoteAddr without port",
			whitelist:  "127.0.0.1",
			trustProxy: "false",
			remoteAddr: "127.0.0.1",
			wantStatus: http.StatusOK,
			wantCalled: true,
		},
	}

	const envKey = "IP_WHITELIST"
	whitelistMW := makeWhitelist(envKey)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envKey, tc.whitelist)
			t.Setenv("TRUST_PROXY", tc.trustProxy)

			called := false
			h := whitelistMW(okHandler(&called))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if called != tc.wantCalled {
				t.Fatalf("handler called = %v, want %v", called, tc.wantCalled)
			}
		})
	}
}

func TestLogging(t *testing.T) {
	var buf bytes.Buffer
	origOutput := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOutput)

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		_, _ = w.Write([]byte("created"))
	})

	h := logging(inner)
	req := httptest.NewRequest(http.MethodPost, "/cars", nil)
	req.RemoteAddr = "127.0.0.1:9999"
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if !rec.Flushed {
		t.Fatal("expected Flush() to be forwarded to underlying ResponseWriter")
	}

	logged := buf.String()
	if !strings.Contains(logged, "POST /cars") || !strings.Contains(logged, "201") {
		t.Fatalf("log output %q missing expected method/path/status", logged)
	}
}

func TestGeneral(t *testing.T) {
	tests := []struct {
		name       string
		envSecret  string
		headerVal  string
		wantStatus int
		wantCalled bool
	}{
		{
			name:       "missing Secret-Key header",
			envSecret:  "my-secret",
			headerVal:  "",
			wantStatus: http.StatusForbidden,
			wantCalled: false,
		},
		{
			name:       "wrong Secret-Key header",
			envSecret:  "my-secret",
			headerVal:  "wrong-secret",
			wantStatus: http.StatusForbidden,
			wantCalled: false,
		},
		{
			name:       "empty SECRET_KEY env var",
			envSecret:  "",
			headerVal:  "any-key",
			wantStatus: http.StatusForbidden,
			wantCalled: false,
		},
		{
			name:       "valid Secret-Key header",
			envSecret:  "my-secret",
			headerVal:  "my-secret",
			wantStatus: http.StatusOK,
			wantCalled: true,
		},
	}

	const envKey = "SECRET_KEY"
	generalMW := makeGeneral(envKey)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envKey, tc.envSecret)

			called := false
			h := generalMW(okHandler(&called))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tc.headerVal != "" {
				req.Header.Set("Secret-Key", tc.headerVal)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if called != tc.wantCalled {
				t.Fatalf("handler called = %v, want %v", called, tc.wantCalled)
			}
		})
	}
}

func signTestToken(t *testing.T, secret string, method jwt.SigningMethod, claims *Claim) string {
	t.Helper()
	tok := jwt.NewWithClaims(method, claims)
	s, err := tok.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("failed to sign test token: %v", err)
	}
	return s
}

func TestAuth(t *testing.T) {
	const testSecret = "super-secret-jwt-key"
	const envKey = "JWT_SECRET"

	validClaims := &Claim{
		UserId:     7,
		FirstName:  "Ada",
		OtherNames: "Lovelace",
		Role:       "admin",
		Is2FA:      false,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}

	pending2FAClaims := &Claim{
		UserId: 7,
		Role:   "admin",
		Is2FA:  true,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}

	expiredClaims := &Claim{
		UserId: 7,
		Role:   "admin",
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		},
	}

	emptyRoleClaims := &Claim{
		UserId: 7,
		Role:   "",
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}

	authMW := makeAuth(envKey)

	t.Run("missing JWT_SECRET returns 500", func(t *testing.T) {
		t.Setenv(envKey, "")
		called := false
		h := authMW(okHandler(&called))

		req := httptest.NewRequest(http.MethodGet, "/me", nil)
		req.Header.Set("Authorization", "Bearer some.token.here")
		rec := httptest.NewRecorder()

		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if called {
			t.Fatal("handler should not be called")
		}
	})

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
		wantCalled bool
	}{
		{
			name:       "missing Authorization header",
			authHeader: "",
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "malformed scheme",
			authHeader: "Basic abc123",
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "empty bearer token",
			authHeader: "Bearer   ",
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "wrong signing algorithm (HS384)",
			authHeader: "Bearer " + signTestToken(t, testSecret, jwt.SigningMethodHS384, validClaims),
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "wrong secret",
			authHeader: "Bearer " + signTestToken(t, "wrong-secret", jwt.SigningMethodHS256, validClaims),
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "expired token",
			authHeader: "Bearer " + signTestToken(t, testSecret, jwt.SigningMethodHS256, expiredClaims),
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "invalid claim (empty role)",
			authHeader: "Bearer " + signTestToken(t, testSecret, jwt.SigningMethodHS256, emptyRoleClaims),
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "pending 2FA token rejected",
			authHeader: "Bearer " + signTestToken(t, testSecret, jwt.SigningMethodHS256, pending2FAClaims),
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "valid token attaches claims to context",
			authHeader: "Bearer " + signTestToken(t, testSecret, jwt.SigningMethodHS256, validClaims),
			wantStatus: http.StatusOK,
			wantCalled: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envKey, testSecret)

			called := false
			var gotClaim *Claim
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				c, ok := ClaimsFromContext(r)
				if !ok {
					t.Fatal("expected claims in request context")
				}
				gotClaim = c
				w.WriteHeader(http.StatusOK)
			})

			h := authMW(inner)
			req := httptest.NewRequest(http.MethodGet, "/me", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if called != tc.wantCalled {
				t.Fatalf("handler called = %v, want %v", called, tc.wantCalled)
			}
			if tc.wantCalled {
				if gotClaim.UserId != validClaims.UserId || gotClaim.Role != validClaims.Role {
					t.Fatalf("unexpected claims: %+v", gotClaim)
				}
			} else {
				var body jsonRes
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("expected valid JSON error body, got %q: %v", rec.Body.String(), err)
				}
				if body.Success {
					t.Fatalf("expected success=false for %d", tc.wantStatus)
				}
			}
		})
	}
}

func TestAuth2FA(t *testing.T) {
	const testSecret = "super-secret-2fa-key"
	const envKey = "JWT_2FA_SECRET"

	pendingClaims := &Claim{
		UserId: 7,
		Role:   "admin",
		Is2FA:  true,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute)),
		},
	}

	fullAuthClaims := &Claim{
		UserId: 7,
		Role:   "admin",
		Is2FA:  false,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}

	auth2FAMW := makeAuth2FA(envKey)

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
		wantCalled bool
	}{
		{
			name:       "missing Authorization header",
			authHeader: "",
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "normal auth token rejected on 2FA route",
			authHeader: "Bearer " + signTestToken(t, testSecret, jwt.SigningMethodHS256, fullAuthClaims),
			wantStatus: http.StatusUnauthorized,
			wantCalled: false,
		},
		{
			name:       "valid pending 2FA token allowed",
			authHeader: "Bearer " + signTestToken(t, testSecret, jwt.SigningMethodHS256, pendingClaims),
			wantStatus: http.StatusOK,
			wantCalled: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envKey, testSecret)

			called := false
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				c, ok := ClaimsFromContext(r)
				if !ok || !c.Is2FA {
					t.Fatal("expected pending 2FA claims in request context")
				}
				w.WriteHeader(http.StatusOK)
			})

			h := auth2FAMW(inner)
			req := httptest.NewRequest(http.MethodPost, "/verify-otp", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if called != tc.wantCalled {
				t.Fatalf("handler called = %v, want %v", called, tc.wantCalled)
			}
		})
	}
}

func TestChainedMiddlewareOrderAndNilSkip(t *testing.T) {
	var order []string

	makeMW := func(name string) GeneralMiddleWare {
		return func(next http.Handler) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name+":before")
				next.ServeHTTP(w, r)
				order = append(order, name+":after")
			}
		}
	}

	final := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
		w.WriteHeader(http.StatusOK)
	})

	wrapped := ChainedMiddleware(final, makeMW("first"), nil, makeMW("second"))
	req := httptest.NewRequest(http.MethodGet, "/chain", nil)
	rec := httptest.NewRecorder()

	wrapped.ServeHTTP(rec, req)

	want := []string{"first:before", "second:before", "handler", "second:after", "first:after"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("execution order = %v, want %v", order, want)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}
