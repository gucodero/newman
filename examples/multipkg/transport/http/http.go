// Package http exposes the service over HTTP. Its name clashes with net/http,
// which newman resolves by aliasing one of the imports in generated code.
package http

import (
	"fmt"
	nethttp "net/http"

	"github.com/gucodero/newman/examples/multipkg/config"
	"github.com/gucodero/newman/examples/multipkg/user"
)

// Handler serves the report endpoint.
type Handler struct {
	users *user.Repository
}

// NewHandlerSingleton provides the Handler singleton. It depends on the
// singleton repository only: per-request objects are not injected into
// singletons.
func NewHandlerSingleton(users *user.Repository) *Handler {
	return &Handler{users: users}
}

// ServeHTTP implements net/http.Handler.
func (h *Handler) ServeHTTP(w nethttp.ResponseWriter, r *nethttp.Request) {
	fmt.Fprintf(w, "users: %v", h.users.Names())
}

// NewServerSingleton provides a *net/http.Server: modules can be keyed by
// types from any package, including the standard library.
func NewServerSingleton(cfg *config.Config, h *Handler) *nethttp.Server {
	return &nethttp.Server{Addr: cfg.Addr, Handler: h}
}
