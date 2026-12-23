package network

import (
	"errors"
	"net/http"
)

type NetHandler struct {
	Mux         *http.ServeMux
	Middlewares map[string]GeneralMiddleWare
}

// NetworkConfig holds the secret keys and whitelist configuration used by default middlewares.
type NetworkConfig struct {
	JwtSecret    string
	Jwt2FASecret string
	AppSecret    string
	Whitelist    string
}

// NewNetwork creates a NetHandler with the provided mux and custom middlewares.
func NewNetwork(mux *http.ServeMux, middlewares map[string]GeneralMiddleWare) *NetHandler {
	return &NetHandler{
		Mux:         mux,
		Middlewares: middlewares,
	}
}

// NewDefault creates a NetHandler wired with the default JWT, 2FA, app secret,
// whitelist, and logging middlewares for the given claim payload type T.
func NewDefault[T any](mux *http.ServeMux, cfg NetworkConfig) (*NetHandler, error) {
	if mux == nil {
		return nil, errors.New("network: mux is required")
	}
	if cfg.JwtSecret == "" {
		return nil, errors.New("network: JwtSecret is required")
	}
	if cfg.Jwt2FASecret == "" {
		return nil, errors.New("network: Jwt2FASecret is required")
	}
	if cfg.JwtSecret == cfg.Jwt2FASecret {
		return nil, errors.New("network: JwtSecret and Jwt2FASecret must be different")
	}

	mid := map[string]GeneralMiddleWare{
		"auth":      makeAuth[T](cfg.JwtSecret),
		"auth2FA":   makeAuth[T](cfg.Jwt2FASecret),
		"general":   makeGeneral(cfg.AppSecret),
		"whitelist": makeWhitelist(cfg.Whitelist),
		"logging":   logging,
	}

	return &NetHandler{
		Mux:         mux,
		Middlewares: mid,
	}, nil
}
