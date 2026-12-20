package network

import (
	"net/http"
)

type NetHandler struct {
	Mux         *http.ServeMux
	Middlewares []GeneralMiddleWare
}

/*
NetworkConfig holds the environment variable names used by the default middlewares.
Empty fields fall back to their respective defaults:
  - AuthEnvKey:      "JWT_SECRET"
  - Auth2FAEnvKey:   falls back to AuthEnvKey
  - SecretEnvKey:    "SECRET_KEY"
  - WhitelistEnvKey: "IP_WHITELIST"
*/
type NetworkConfig struct {
	AuthEnvKey      string
	Auth2FAEnvKey   string
	SecretEnvKey    string
	WhitelistEnvKey string
}

/*
NewNetwork creates a NetHandler with the provided mux and default middlewares.
Empty fields in cfg fall back to their default environment variable names.
Any variadic middlewares passed replace the default slice.
*/
func NewNetwork(mux *http.ServeMux, cfg NetworkConfig, middlewares ...GeneralMiddleWare) *NetHandler {
	if cfg.AuthEnvKey == "" {
		cfg.AuthEnvKey = "JWT_SECRET"
	}
	if cfg.Auth2FAEnvKey == "" {
		cfg.Auth2FAEnvKey = cfg.AuthEnvKey
	}
	if cfg.SecretEnvKey == "" {
		cfg.SecretEnvKey = "SECRET_KEY"
	}
	if cfg.WhitelistEnvKey == "" {
		cfg.WhitelistEnvKey = "IP_WHITELIST"
	}

	mid := []GeneralMiddleWare{
		makeAuth(cfg.AuthEnvKey),
		makeAuth2FA(cfg.Auth2FAEnvKey),
		makeGeneral(cfg.SecretEnvKey),
		makeWhitelist(cfg.WhitelistEnvKey),
		logging,
	}
	if len(middlewares) > 0 {
		mid = middlewares
	}

	return &NetHandler{Mux: mux, Middlewares: mid}
}
