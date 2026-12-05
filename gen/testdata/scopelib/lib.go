// Package scopelib has NewmanScope and no NewmanApplication, as the
// handlers of netman do: newman_gen.go goes next to NewmanScope, with
// newmanStart and newmanClose for the entry point.
package scopelib

import "context"

type Pool struct{}

// NewPoolSingleton is built by newmanStart.
//
//newman:eager
func NewPoolSingleton() *Pool { return &Pool{} }

func (*Pool) Close() error { return nil }

type Handler struct{ Pool *Pool }

func NewHandlerScoped(ctx context.Context, p *Pool) *Handler { return &Handler{Pool: p} }

func NewmanScope(ctx context.Context) {}
