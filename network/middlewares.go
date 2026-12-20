package network

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type GeneralMiddleWare func(handler http.Handler) http.HandlerFunc

type loggingResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (lrw *loggingResponseWriter) WriteHeader(code int) {
	lrw.statusCode = code
	lrw.ResponseWriter.WriteHeader(code)
}

// Flush forwards flushing to the underlying ResponseWriter for SSE/streaming routes.
func (lrw *loggingResponseWriter) Flush() {
	if flusher, ok := lrw.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func extractClientIP(r *http.Request) string {
	if strings.EqualFold(os.Getenv("TRUST_PROXY"), "true") {
		if forwardedIP := r.Header.Get("X-Forwarded-For"); forwardedIP != "" {
			parts := strings.Split(forwardedIP, ",")
			if ip := strings.TrimSpace(parts[0]); ip != "" {
				return ip
			}
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

/*
makeWhitelist returns a middleware that allows only requests from IPs listed in
the comma-separated environment variable whitelistEnvKey.
If whitelistEnvKey is empty, it defaults to "IP_WHITELIST".
*/
func makeWhitelist(whitelistEnvKey string) GeneralMiddleWare {
	if whitelistEnvKey == "" {
		whitelistEnvKey = "IP_WHITELIST"
	}

	return func(handler http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			res := Responses{}
			clientIP := extractClientIP(r)

			rawWhitelist := os.Getenv(whitelistEnvKey)
			pass := false
			for _, v := range strings.Split(rawWhitelist, ",") {
				v = strings.TrimSpace(v)
				if v != "" && clientIP == v {
					pass = true
					break
				}
			}

			if !pass {
				res.RespondForbidden(w, r, "IP not allowed")
				return
			}

			handler.ServeHTTP(w, r)
		}
	}
}

/*
makeGeneral returns a middleware that validates the Secret-Key request header
against the environment variable secretEnvKey using constant-time comparison.
If secretEnvKey is empty, it defaults to "SECRET_KEY".
*/
func makeGeneral(secretEnvKey string) GeneralMiddleWare {
	if secretEnvKey == "" {
		secretEnvKey = "SECRET_KEY"
	}

	return func(handler http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			res := Responses{}
			secretKey := strings.TrimSpace(r.Header.Get("Secret-Key"))
			expected := os.Getenv(secretEnvKey)

			if secretKey == "" {
				res.RespondForbidden(w, r, "Secret-Key is required")
				return
			}

			if expected == "" || subtle.ConstantTimeCompare([]byte(secretKey), []byte(expected)) != 1 {
				res.RespondForbidden(w, r, "Invalid Secret-Key")
				return
			}

			handler.ServeHTTP(w, r)
		}
	}
}

func logging(handler http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		lrw := &loggingResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		log.Printf("[→] %s %s from %s", r.Method, r.RequestURI, r.RemoteAddr)
		handler.ServeHTTP(lrw, r)

		log.Printf("[✓] %s %s → %d (%s)", r.Method, r.RequestURI, lrw.statusCode, time.Since(start))
	}
}

func parseBearerClaim(w http.ResponseWriter, r *http.Request, envSecretKey string) (*Claim, bool) {
	res := Responses{}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader == "" {
		res.RespondUnauthorized(w, r)
		return nil, false
	}

	scheme, tokenStr, ok := strings.Cut(authHeader, " ")
	tokenStr = strings.TrimSpace(tokenStr)
	if !ok || !strings.EqualFold(scheme, "bearer") || tokenStr == "" {
		res.RespondUnauthorized(w, r)
		return nil, false
	}

	jwtSecret := os.Getenv(envSecretKey)
	if jwtSecret == "" {
		log.Printf("network: %s environment variable is not set", envSecretKey)
		res.RespondInternalServerError(w, r)
		return nil, false
	}

	c := &Claim{}
	token, err := jwt.ParseWithClaims(
		tokenStr,
		c,
		func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return []byte(jwtSecret), nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	)

	if err != nil || token == nil || !token.Valid {
		res.RespondUnauthorized(w, r)
		return nil, false
	}

	return c, true
}

func makeAuth(envSecretKey string) GeneralMiddleWare {
	return func(handler http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			res := Responses{}
			c, ok := parseBearerClaim(w, r, envSecretKey)
			if !ok {
				return
			}
			// Reject pending 2FA tokens on normal protected routes
			if c.Is2FA {
				res.RespondUnauthorized(w, r)
				return
			}

			ctx := context.WithValue(r.Context(), claimsContextKey, c)
			handler.ServeHTTP(w, r.WithContext(ctx))
		}
	}
}

func makeAuth2FA(envSecretKey string) GeneralMiddleWare {
	return func(handler http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			res := Responses{}
			c, ok := parseBearerClaim(w, r, envSecretKey)
			if !ok {
				return
			}
			// Only allow pending 2FA tokens on /verify-otp
			if !c.Is2FA {
				res.RespondUnauthorized(w, r)
				return
			}

			ctx := context.WithValue(r.Context(), claimsContextKey, c)
			handler.ServeHTTP(w, r.WithContext(ctx))
		}
	}
}

func ChainedMiddleware(h http.HandlerFunc, middlewares ...GeneralMiddleWare) http.HandlerFunc {
	wrap := h
	for i := len(middlewares) - 1; i >= 0; i-- {
		if middlewares[i] != nil {
			wrap = middlewares[i](wrap)
		}
	}
	return wrap
}
