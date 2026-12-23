package network

import (
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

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
func makeWhitelist(rawWhitelist string) GeneralMiddleWare {
	return func(handler http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			res := Responses{}
			clientIP := extractClientIP(r)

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

// makeGeneral returns a middleware that validates the Secret-Key request header
// against the provided secretKey using constant-time comparison.
func makeGeneral(secretKey string) GeneralMiddleWare {
	return func(handler http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			res := Responses{}
			headerKey := strings.TrimSpace(r.Header.Get("Secret-Key"))

			if headerKey == "" {
				res.RespondForbidden(w, r, "Secret-Key is required")
				return
			}

			if secretKey == "" || subtle.ConstantTimeCompare([]byte(headerKey), []byte(secretKey)) != 1 {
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

func parseBearerClaim[T any](w http.ResponseWriter, r *http.Request, secretKey string) (*AppClaims[T], bool) {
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

	if secretKey == "" {
		log.Print("network: secretKey is empty")
		res.RespondInternalServerError(w, r)
		return nil, false
	}

	c, err := ParseToken[T](tokenStr, secretKey)
	if err != nil {
		res.RespondUnauthorized(w, r)
		return nil, false
	}

	return c, true
}

func makeAuth[T any](secretKey string) GeneralMiddleWare {
	return func(handler http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			c, ok := parseBearerClaim[T](w, r, secretKey)
			if !ok {
				return
			}

			ctx := WithClaims(r.Context(), c)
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
