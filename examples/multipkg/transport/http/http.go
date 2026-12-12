// Package http exposes the service over HTTP. Its name clashes with net/http,
// which newman resolves by aliasing one of the imports in generated code.
package http

import (
	"fmt"
	nethttp "net/http"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/examples/multipkg/config"
	"github.com/keltam-labs/newman/examples/multipkg/service"
	"github.com/keltam-labs/newman/examples/multipkg/user"
)

// Handler serves the report endpoint.
type Handler struct {
	users     *user.Repository
	newReport newman.Provider[*service.Report]
}

// NewHandlerSingleton provides the Handler singleton. Report is a factory:
// receiving a *service.Report would keep one for the handler's whole life, so
// it receives a newman.Provider and builds a new report on every request.
func NewHandlerSingleton(users *user.Repository, newReport newman.Provider[*service.Report]) *Handler {
	return &Handler{users: users, newReport: newReport}
}

// ServeHTTP implements net/http.Handler.
func (h *Handler) ServeHTTP(w nethttp.ResponseWriter, r *nethttp.Request) {
	report, err := h.newReport()
	if err != nil {
		nethttp.Error(w, err.Error(), nethttp.StatusInternalServerError)
		return
	}
	fmt.Fprintf(w, "users: %v (logger #%d)", h.users.Names(), report.Log.ID())
}

// NewServerSingleton provides a *net/http.Server: modules can be keyed by
// types from any package, including the standard library.
func NewServerSingleton(cfg *config.Config, h *Handler) *nethttp.Server {
	return &nethttp.Server{Addr: cfg.Addr, Handler: h}
}
