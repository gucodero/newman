package app

import (
	"errors"

	"github.com/keltam-labs/newman"
)

// Entry points for bench/compare, a separate module that measures the same
// graph wired by other dependency injection libraries. runApp, newmanContainer
// and newmanModules are unexported, so it reaches them through these.

// RunApp calls the generated runApp.
func RunApp(app func(*Handler) error) error { return runApp(app) }

// GetServer returns the server singleton, whose Handle builds a handler per
// request through a newman.Provider.
func GetServer() (*Server, error) { return newmanInstance.serverSingleton() }

// Container returns the generated container.
func Container() *newman.Container { return newmanContainer() }

// ColdStart does what the first runApp of a process does: it builds the
// handler with every singleton it needs. To measure it again and again it
// first resets the process-wide modules (newmanInstance) to their zero value,
// so it must not run while anything else uses them.
func ColdStart() (*Handler, error) {
	resetModules()
	return newmanInstance.handlerFactory()
}

// resetModules forgets every built singleton and the container, as in a new
// process. Benchmarks only.
func resetModules() { newmanInstance = newmanModules{} }

// Check reports whether h was wired completely: every dependency, direct or
// not, is set.
func Check(h *Handler) error {
	switch {
	case h == nil:
		return errors.New("nil handler")
	case h.users == nil || h.orders == nil || h.log == nil:
		return errors.New("handler: missing dependency")
	case h.users.repo == nil || h.users.log == nil || h.users.req == nil:
		return errors.New("user service: missing dependency")
	case h.users.repo.db == nil || h.users.repo.cache == nil:
		return errors.New("user repository: missing dependency")
	case h.orders.repo == nil || h.orders.repo.db == nil || h.orders.users == nil || h.orders.req == nil:
		return errors.New("order service: missing dependency")
	}
	return nil
}

// SharesSingletons reports whether two handlers use the same singletons, as
// two requests of the same process must.
func SharesSingletons(a, b *Handler) bool {
	return a.users.repo == b.users.repo && a.orders.repo == b.orders.repo && a.log == b.log
}

// SameRequest reports whether two handlers are the same request: a container
// that cached the request-scoped services would return the same ones.
func SameRequest(a, b *Handler) bool { return a == b || a.users == b.users }
