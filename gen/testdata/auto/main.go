// Package main has modules whose lifetime newman infers (lifetime: auto):
// singletons, unless they depend on something that needs a scope.
package main

import (
	"context"

	"github.com/keltam-labs/newman"
)

// ConfigService depends on nothing: a singleton.
type ConfigService struct{}

// HTTPClient depends on a singleton: a singleton, by the rule New*Client.
type HTTPClient struct{ cfg *ConfigService }

func NewHTTPClient(cfg *ConfigService) *HTTPClient { return &HTTPClient{cfg: cfg} }

// UsersService depends on singletons: a singleton.
type UsersService struct {
	cfg    *ConfigService
	client *HTTPClient
}

// RequestService depends on a value of NewmanScope: scoped. As scoped, it is
// closed with the error of its scope.
type RequestService struct{ ctx context.Context }

func (*RequestService) Close(error) error { return nil }

// Handler is bound to UsersController, which is scoped: so is Handler.
type Handler interface{ Handle() }

// UsersController depends on a scoped module: scoped.
//
//newman:bind Handler
type UsersController struct {
	users *UsersService
	req   *RequestService
}

func (*UsersController) Handle() {}

// ReportController depends on a scoped module through a provider: scoped too.
type ReportController struct {
	reqs newman.Provider[*RequestService]
}

// Counter is a factory that depends on an auto module that is scoped: it
// needs a scope as well.
type Counter struct{ h Handler }

func NewCounterFactory(h Handler) *Counter { return &Counter{h: h} }

func NewmanScope(ctx context.Context) {}

func NewmanApplication(users *UsersService) {}

func main() {
	_ = runApp(NewmanApplication)
	s := newmanBeginScope(context.Background())
	_, _ = s.counterFactory()
	_, _ = s.reportController()
	_ = s.End(nil)
}
